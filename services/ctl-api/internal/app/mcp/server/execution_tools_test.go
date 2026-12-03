package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/metric/noop"
	tclient "go.temporal.io/sdk/client"
	"go.temporal.io/sdk/mocks"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/generics"
	temporalclient "github.com/nuonco/nuon/pkg/temporal/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installactions "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/actions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	controlmetrics "github.com/nuonco/nuon/services/ctl-api/internal/pkg/metrics"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
	signaldb "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/taskqueue"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *MCPTestSuite) TestNativeConfiguredExecution() {
	t := s.T()
	ctx, acct := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	a := s.deps.Seeder.CreateApp(ctx, t)
	config := s.deps.Seeder.CreateAppConfig(ctx, t, a.ID)
	install := s.deps.Seeder.CreateInstall(ctx, t, a)
	sibling := s.deps.Seeder.CreateInstall(ctx, t, a)
	require.NoError(t, s.deps.DB.Model(&app.Install{}).Where(app.Install{ID: install.ID}).Update("name", "acme-visible").Error)
	require.NoError(t, s.deps.DB.Model(&app.Install{}).Where(app.Install{ID: sibling.ID}).Update("name", install.ID).Error)
	group := app.RunnerGroup{OwnerID: install.ID, OwnerType: "installs", Type: app.RunnerGroupTypeInstall, Platform: app.AppRunnerTypeAWS}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&group).Error)
	runner := app.Runner{RunnerGroupID: group.ID, Name: "acme-runner", Status: app.RunnerStatusActive}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&runner).Error)
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.RunnerProcess{RunnerID: runner.ID, Type: app.RunnerProcessTypeInstall,
		CompositeStatus: app.CompositeStatus{Status: app.Status(app.RunnerProcessStatusActive)}}).Error)
	specs, ok := queuenames.Specs(queuenames.OwnerInstalls)
	require.True(t, ok)
	for _, spec := range specs {
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.Queue{
			OrgID: &org.ID, OwnerID: install.ID, OwnerType: queuenames.OwnerInstalls,
			Name: spec.Name, MaxInFlight: spec.MaxInFlight, MaxDepth: spec.MaxDepth,
			Workflow: signaldb.WorkflowRef{Namespace: "installs", IDTemplate: "queue-%s", TaskQueue: taskqueue.For("installs", spec.Name)},
		}).Error)
	}
	var actionConfig app.ActionWorkflowConfig
	require.NoError(t, s.deps.DB.Where(app.ActionWorkflowConfig{AppConfigID: config.ID}).First(&actionConfig).Error)
	installedAction := app.InstallActionWorkflow{InstallID: install.ID, ActionWorkflowID: actionConfig.ActionWorkflowID}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&installedAction).Error)
	runbook := app.Runbook{AppID: a.ID, Name: "acme-maintenance"}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&runbook).Error)
	runbookConfig := app.RunbookConfig{AppID: a.ID, AppConfigID: config.ID, RunbookID: runbook.ID}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&runbookConfig).Error)
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.RunbookStepConfig{RunbookConfigID: runbookConfig.ID,
		Name: "configured-action", Type: app.RunbookStepTypeAction, ActionWorkflowID: generics.NewNullString(actionConfig.ActionWorkflowID)}).Error)
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.InstallRunbook{InstallID: install.ID, RunbookID: runbook.ID}).Error)
	grant := func(kind permissions.ResourceKind, id string, operations ...permissions.OperationID) *app.RoleBinding {
		role := app.RoleDefinition{OrgID: org.ID, Title: "Acme capability", Scopes: []permissions.ResourceKind{kind}}
		for _, op := range operations {
			role.Permissions = append(role.Permissions, op.Ref())
		}
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(&role).Error)
		binding := &app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: acct.ID,
			RoleID: role.ID, ScopeKind: kind, ScopeID: id, Source: app.BindingSourceCustomer}
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(binding).Error)
		return binding
	}
	reader := grant(permissions.KindInstall, install.ID, permissions.InstallActionInspect, permissions.InstallRunbookInspect)
	router := tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, TestOrg: org, TestAcc: acct, NativeAuth: true})
	for _, svc := range []api.Service{s.deps.Actions, s.deps.Runbooks, s.deps.Notebooks} {
		require.NoError(t, svc.RegisterPublicRoutes(router))
	}
	request := func(method, path string, body any, status int) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(t, status, rr.Code, rr.Body.String())
		return rr
	}
	token := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
	require.NoError(t, s.deps.DB.Model(token).Updates(app.Token{TokenType: app.TokenTypeOAuth, Role: string(app.RoleTypeOrgAdmin)}).Error)
	metrics, err := controlmetrics.NewHTTPMetrics(noop.NewMeterProvider())
	require.NoError(t, err)
	server := New(Params{LC: fxtest.NewLifecycle(t), DB: s.deps.DB, AcctClient: s.deps.Account, AuthzClient: s.deps.Authz,
		L: zap.NewNop(), Cfg: s.deps.Cfg, MW: s.deps.MW, HTTPMetrics: metrics, Services: []api.Service{s.deps.Actions, s.deps.Runbooks}})
	ts := httptest.NewServer(server.httpServer.Handler)
	defer ts.Close()
	session := identitySession(t, ts.URL, token.Token, org.ID)
	denied := func(session *mcp.ClientSession, tool string, args map[string]any) {
		t.Helper()
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
		require.NoError(t, err)
		require.True(t, result.IsError, "%+v", result.Content)
	}
	actionArgs := map[string]any{"install": "acme-visible", "action_id": actionConfig.ActionWorkflowID}
	runbookArgs := map[string]any{"install": install.ID, "runbook": runbook.ID}
	identityCall(t, session, "get_action", actionArgs)
	identityCall(t, session, "get_runbook", runbookArgs)
	// A runbook whose name equals another runbook's ID must not shadow that ID.
	decoy := app.Runbook{AppID: a.ID, Name: runbook.ID}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&decoy).Error)
	lowID := "rbk000" + decoy.ID[6:]
	require.Less(t, lowID, runbook.ID)
	require.NoError(t, s.deps.DB.Model(&app.Runbook{}).Where(app.Runbook{ID: decoy.ID}).Update("id", lowID).Error)
	require.Equal(t, runbook.ID, identityCall(t, session, "get_runbook", runbookArgs)["id"])
	for name, tc := range map[string]struct {
		tool string
		args map[string]any
	}{
		"action execution":       {"run_action", actionArgs},
		"runbook execution":      {"run_runbook", runbookArgs},
		"definition is separate": {"get_runbook", map[string]any{"runbook_id": runbook.ID}},
		"sibling":                {"list_install_actions", map[string]any{"install": sibling.ID}},
	} {
		s.Run(name, func() { denied(session, tc.tool, tc.args) })
	}
	base := "/v1/installs/" + install.ID
	request("GET", base+"/actions/"+actionConfig.ActionWorkflowID, nil, 200)
	request("GET", base+"/action-workflows/"+actionConfig.ActionWorkflowID, nil, 200)
	request("GET", "/v1/apps/"+a.ID+"/actions/"+actionConfig.ActionWorkflowID, nil, 404)
	actionBody := map[string]any{"action_workflow_config_id": actionConfig.ID, "request_id": "acme-action-request"}
	runbookBody := map[string]any{"request_id": "acme-runbook-request"}
	request("POST", base+"/actions/runs", actionBody, 404)
	request("POST", base+"/runbooks/"+runbook.ID+"/runs", runbookBody, 404)
	executor := grant(permissions.KindInstall, install.ID, permissions.InstallExecute)
	otherApp := s.deps.Seeder.CreateApp(ctx, t)
	otherConfig := s.deps.Seeder.CreateAppConfig(ctx, t, otherApp.ID)
	var otherAction app.ActionWorkflowConfig
	require.NoError(t, s.deps.DB.Where(app.ActionWorkflowConfig{AppConfigID: otherConfig.ID}).First(&otherAction).Error)
	denied(session, "run_action", map[string]any{"install": install.ID, "action_id": otherAction.ActionWorkflowID, "action_workflow_config_id": otherAction.ID})
	request("POST", base+"/actions/runs", map[string]string{"action_workflow_config_id": otherAction.ID}, 400)
	denied(session, "run_runbook", map[string]any{"install": sibling.ID, "runbook": runbook.ID})
	var workflows int64
	require.NoError(t, s.deps.DB.Model(&app.Workflow{}).Where(app.Workflow{OwnerID: install.ID}).Count(&workflows).Error)
	require.Zero(t, workflows)
	for _, tool := range []string{"run_action", "run_runbook"} {
		args := actionArgs
		if tool == "run_runbook" {
			args = runbookArgs
		}
		out := identityCall(t, session, tool, args)
		var workflow app.Workflow
		require.NoError(t, s.deps.DB.Where(app.Workflow{ID: out["workflow_id"].(string)}).First(&workflow).Error)
		require.Equal(t, install.ID, workflow.OwnerID)
	}
	first := request("POST", base+"/actions/runs", actionBody, 201)
	var actionResponse app.WorkflowResponse
	require.NoError(t, json.Unmarshal(first.Body.Bytes(), &actionResponse))
	replayed := request("POST", base+"/action-workflows/runs", actionBody, 201)
	var replayResponse app.WorkflowResponse
	require.NoError(t, json.Unmarshal(replayed.Body.Bytes(), &replayResponse))
	require.Equal(t, actionResponse.WorkflowID, replayResponse.WorkflowID)
	first = request("POST", base+"/runbooks/"+runbook.ID+"/runs", runbookBody, 201)
	var run app.InstallRunbookRun
	require.NoError(t, json.Unmarshal(first.Body.Bytes(), &run))
	replayed = request("POST", base+"/runbooks/"+runbook.ID+"/runs", runbookBody, 201)
	var replayRun app.InstallRunbookRun
	require.NoError(t, json.Unmarshal(replayed.Body.Bytes(), &replayRun))
	require.Equal(t, run.ID, replayRun.ID)
	require.Equal(t, install.ID, run.InstallID)
	request("GET", base+"/runbook-runs/"+run.ID, nil, 200)
	require.NoError(t, s.deps.DB.Model(&app.InstallRunbookRun{}).Where(app.InstallRunbookRun{ID: run.ID}).Update("install_id", sibling.ID).Error)
	request("GET", base+"/runbook-runs/"+run.ID, nil, 404)
	foreignRun := app.InstallActionWorkflowRun{InstallID: sibling.ID, InstallActionWorkflowID: generics.NewNullString(installedAction.ID), ActionWorkflowConfigID: generics.NewNullString(actionConfig.ID)}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&foreignRun).Error)
	request("GET", base+"/actions/runs/"+foreignRun.ID, nil, 404)
	request("GET", base+"/action-workflows/runs/"+foreignRun.ID, nil, 404)
	request("POST", base+"/actions/adhoc-run", map[string]string{"command": "echo acme"}, 404)
	request("POST", base+"/notebooks", map[string]string{"name": "acme"}, 404)
	readOnly := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
	require.NoError(t, s.deps.DB.Model(readOnly).Updates(app.Token{TokenType: app.TokenTypeOAuth, Role: string(app.RoleTypeOrgReadOnly)}).Error)
	readSession := identitySession(t, ts.URL, readOnly.Token, org.ID)
	identityCall(t, readSession, "get_runbook", runbookArgs)
	denied(readSession, "run_runbook", runbookArgs)
	denied(readSession, "run_action", actionArgs)
	require.NoError(t, s.deps.DB.Delete(executor).Error)
	denied(session, "run_action", actionArgs)
	request("POST", base+"/actions/runs", actionBody, 404)
	request("POST", base+"/runbooks/"+runbook.ID+"/runs", runbookBody, 404)
	grant(permissions.KindApp, a.ID, permissions.RunbookInspect, permissions.ActionInspect)
	identityCall(t, session, "get_runbook", map[string]any{"runbook_id": runbook.ID})
	request("GET", "/v1/apps/"+a.ID+"/actions/"+actionConfig.ActionWorkflowID, nil, 200)
	require.NoError(t, s.deps.DB.Delete(reader).Error)
	denied(session, "get_action", actionArgs)
	denied(session, "get_runbook", runbookArgs)
	org.Features[string(app.OrgFeatureNotebooks)] = true
	require.NoError(t, s.deps.DB.Model(org).Update("features", org.Features).Error)
	require.NoError(t, s.deps.Authz.EnsureStandardRoles(ctx, org.ID))
	editor, err := s.deps.Authz.StandardRole(ctx, org.ID, roles.InstallEditor)
	require.NoError(t, err)
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount,
		PrincipalID: acct.ID, RoleID: editor.ID, ScopeKind: permissions.KindInstall, ScopeID: install.ID, Source: app.BindingSourceCustomer}).Error)
	request("POST", base+"/notebooks", map[string]string{"name": "acme"}, 404)
	grant(permissions.KindInstall, install.ID, permissions.NotebookCreate, permissions.NotebookUpdate, permissions.NotebookInspect)
	s.deps.TC.(*temporalclient.MockClient).EXPECT().ExecuteWorkflowInNamespace(gomock.Any(), "installs", gomock.Any(), "Queue", gomock.Any()).Return(nil, errors.New("test Temporal unavailable"))
	rr := request("POST", base+"/notebooks", map[string]string{"name": "acme"}, 201)
	var notebook app.Notebook
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &notebook))
	require.Equal(t, install.ID, notebook.InstallID)
	nbPath := base + "/notebooks/" + notebook.ID
	rr = request("POST", nbPath+"/cells", map[string]string{"name": "acme-cell", "command": "echo acme"}, 201)
	var cell app.NotebookCell
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &cell))
	request("POST", nbPath+"/cells/"+cell.ID+"/runs", nil, 404)
	var stored app.NotebookCell
	require.NoError(t, s.deps.DB.Where(app.NotebookCell{ID: cell.ID}).First(&stored).Error)
	require.Equal(t, "echo acme", stored.Command)
	grant(permissions.KindInstall, install.ID, permissions.NotebookExecute)
	client := s.deps.TC.(*temporalclient.MockClient)
	client.EXPECT().NewWithStartWorkflowOperation(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
	client.EXPECT().UpdateWithStartWorkflowInNamespace(gomock.Any(), "installs", gomock.Any()).DoAndReturn(
		func(_ context.Context, _ string, opts tclient.UpdateWithStartWorkflowOptions) (tclient.WorkflowUpdateHandle, error) {
			input := opts.UpdateOptions.Args[0].(installactions.RunCellUpdate)
			cellRun := app.NotebookCellRun{NotebookID: notebook.ID, CellID: input.CellID, InstallID: input.InstallID,
				OrgID: input.OrgID, TriggeredByID: input.TriggeredByID, IdempotencyKey: input.IdempotencyKey}
			require.NoError(t, s.deps.DB.WithContext(ctx).Create(&cellRun).Error)
			handle := mocks.NewWorkflowUpdateHandle(t)
			handle.On("Get", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
				*args[1].(*installactions.RunCellUpdateResult) = installactions.RunCellUpdateResult{NotebookCellRunID: cellRun.ID}
			}).Return(nil)
			return handle, nil
		})
	rr = request("POST", nbPath+"/cells/"+cell.ID+"/runs", map[string]string{"idempotency_key": "acme-cell-run"}, 202)
	var cellRun app.NotebookCellRun
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &cellRun))
	require.Equal(t, install.ID, cellRun.InstallID)
	require.Equal(t, cell.ID, cellRun.CellID)
	require.Equal(t, acct.ID, cellRun.TriggeredByID)
	require.NoError(t, s.deps.DB.Model(&notebook).Update("install_id", sibling.ID).Error)
	request("GET", nbPath, nil, 404)
	require.NoError(t, s.deps.DB.Model(&app.InstallRunbookRun{}).Where(app.InstallRunbookRun{ID: run.ID}).Update("install_id", install.ID).Error)
	require.NoError(t, s.deps.DB.Model(&app.InstallActionWorkflowRun{}).Where(app.InstallActionWorkflowRun{ID: foreignRun.ID}).Update("install_id", install.ID).Error)
	require.NoError(t, s.deps.DB.Delete(install).Error)
	paths := []string{base + "/actions/runs", base + "/actions/runs/" + foreignRun.ID, base + "/action-workflows/runs/" + foreignRun.ID,
		base + "/runbook-runs", base + "/runbook-runs/" + run.ID}
	for _, path := range paths {
		request("GET", path, nil, 404)
	}
	grant(permissions.KindOrg, org.ID, permissions.InstallActionInspect, permissions.InstallRunbookInspect)
	for _, path := range paths {
		request("GET", path, nil, 200)
	}
	request("POST", base+"/actions/runs", actionBody, 404)
}
