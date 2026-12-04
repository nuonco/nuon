package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	runbookshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runbooks/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

func (s *InstallsServiceTestSuite) TestNativeWorkflowAdmission() {
	t := s.T()
	install := s.createTestInstallWithActiveRunner()
	sibling := s.createTestInstall()
	_, principal := s.deps.Seeder.EnsureAccount(s.ctx, t)
	token := s.deps.Seeder.CreateToken(s.ctx, t, principal, time.Now().Add(time.Hour))
	grant := func(kind permissions.ResourceKind, id string, ops ...permissions.OperationID) *app.RoleBinding {
		refs := make([]permissions.PermissionRef, len(ops))
		for i, op := range ops {
			refs[i] = op.Ref()
		}
		role := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme operator", Permissions: refs, Scopes: []permissions.ResourceKind{kind}}
		require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(&role).Error)
		binding := &app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: principal.ID,
			RoleID: role.ID, ScopeKind: kind, ScopeID: id, Source: app.BindingSourceCustomer}
		require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(binding).Error)
		return binding
	}
	grant(permissions.KindInstall, install.ID, permissions.WorkflowInspect)
	svc := s.installsService
	router := tests.NewTestRouter(tests.RouterOptions{L: svc.l, DB: svc.db, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(svc.l).Handler(),
		authmw.New(authmw.Params{L: svc.l, DB: svc.db, MW: svc.mw, AcctClient: account.New(account.Params{DB: svc.db})}).Handler(),
		orgmw.New(orgmw.Params{L: svc.l, DB: svc.db, AuthzClient: authz.New(authz.Params{DB: svc.db})}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	require.NoError(t, svc.RegisterPublicRoutes(router))
	request := func(method, path string, body any) *httptest.ResponseRecorder {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+token.Token)
		r.Header.Set("X-Nuon-Org-ID", s.testOrg.ID)
		r.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, r)
		return rr
	}
	wf := s.deps.Seeder.CreateWorkflow(s.ctx, t, install.ID, app.WorkflowTypeManualDeploy)
	hidden := s.deps.Seeder.CreateWorkflow(s.ctx, t, sibling.ID, app.WorkflowTypeManualDeploy)
	step := s.deps.Seeder.CreateWorkflowStep(s.ctx, t, wf.ID,
		testseed.WithStepStatus(app.NewCompositeStatus(s.ctx, app.AwaitingApproval)),
		func(step *app.WorkflowStep) { step.ExecutionType = app.WorkflowStepExecutionTypeApproval })
	approval := s.deps.Seeder.CreateWorkflowStepApproval(s.ctx, t, step.ID, app.TerraformPlanApprovalType, "plan")
	base := "/v1/workflows/" + wf.ID
	responsePath := fmt.Sprintf("%s/steps/%s/approvals/%s/response", base, step.ID, approval.ID)
	for name, tc := range map[string]struct {
		method, path string
		body         any
	}{
		"approval option":   {"PATCH", base, map[string]string{"approval_option": "approve-all"}},
		"deprecated option": {"PATCH", "/v1/install-workflows/" + wf.ID, map[string]string{"approval_option": "approve-all"}},
		"approve":           {"POST", responsePath, map[string]string{"response_type": "approve"}},
		"retry":             {"POST", base + "/steps/" + step.ID + "/retry", nil},
		"skip":              {"POST", base + "/steps/" + step.ID + "/skip", nil},
		"deprecated retry":  {"POST", "/v1/installs/" + install.ID + "/retry-workflow", RetryWorkflowRequest{WorkflowID: wf.ID, StepID: step.ID, Operation: RetryOperationRetryStep}},
	} {
		s.Run(name, func() {
			rr := request(tc.method, tc.path, tc.body)
			require.Equal(s.T(), 404, rr.Code, rr.Body.String())
		})
	}
	var stored app.Workflow
	require.NoError(t, svc.db.First(&stored, "id = ?", wf.ID).Error)
	require.Equal(t, app.InstallApprovalOptionPrompt, stored.ApprovalOption)
	var responses int64
	require.NoError(t, svc.db.Model(&app.WorkflowStepApprovalResponse{}).Where(app.WorkflowStepApprovalResponse{InstallWorkflowStepApprovalID: approval.ID}).Count(&responses).Error)
	require.Zero(t, responses)
	for _, path := range []string{base, base + "/steps", "/v1/install-workflows/" + wf.ID, "/v1/installs/" + install.Name + "/workflows"} {
		rr := request("GET", path, nil)
		require.Equal(t, 200, rr.Code, rr.Body.String())
		require.Contains(t, rr.Body.String(), wf.ID)
	}
	rr := request("GET", "/v1/workflows/"+hidden.ID, nil)
	require.Equal(t, 404, rr.Code, rr.Body.String())
	rr = request("GET", "/v1/installs/"+sibling.ID+"/workflows", nil)
	require.Equal(t, 404, rr.Code, rr.Body.String())
	for _, page := range []struct {
		offset   int
		contains bool
	}{{0, true}, {1, false}} {
		rr = request("GET", fmt.Sprintf("/v1/workflows?limit=1&offset=%d", page.offset), nil)
		require.Equal(t, 200, rr.Code, rr.Body.String())
		var rows []app.Workflow
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &rows))
		if page.contains {
			require.Len(t, rows, 1)
			require.Equal(t, wf.ID, rows[0].ID)
		} else {
			require.Empty(t, rows)
		}
	}
	hiddenStep := s.deps.Seeder.CreateWorkflowStep(s.ctx, t, hidden.ID, testseed.WithStepStatus(app.NewCompositeStatus(s.ctx, app.AwaitingApproval)))
	hiddenApproval := s.deps.Seeder.CreateWorkflowStepApproval(s.ctx, t, hiddenStep.ID, app.TerraformPlanApprovalType, "hidden")
	rr = request("GET", "/v1/workflows/pending-approvals?limit=1", nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.Contains(t, rr.Body.String(), approval.ID)
	require.NotContains(t, rr.Body.String(), hiddenApproval.ID)
	rr = request("GET", "/v1/workflows/pending-approvals?limit=1&offset=1", nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	var pending []app.WorkflowStepApproval
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &pending))
	require.Empty(t, pending)
	queue := s.createQueue(install.ID)
	s.createQueueSignal(queue.ID, hidden.ID, app.StatusQueued, time.Now().Add(-time.Hour))
	s.createQueueSignal(queue.ID, wf.ID, app.StatusQueued, time.Now())
	rr = request("GET", base+"/queue-position", nil)
	require.Equal(t, 200, rr.Code, rr.Body.String())
	var position WorkflowQueuePositionResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &position))
	require.Equal(t, 1, position.Position)
	require.Equal(t, 1, position.QueueDepth)
	require.Empty(t, position.SignalsAhead)
	rr = request("POST", responsePath, map[string]string{"response_type": "retry"})
	require.Equal(t, 404, rr.Code, rr.Body.String())
	require.NoError(t, svc.db.Model(&app.WorkflowStepApprovalResponse{}).Where(app.WorkflowStepApprovalResponse{InstallWorkflowStepApprovalID: approval.ID}).Count(&responses).Error)
	require.Zero(t, responses)
	executionBinding := grant(permissions.KindInstall, install.ID, permissions.InstallExecute)
	rr = request("POST", responsePath, map[string]string{"response_type": "retry"})
	require.Equal(t, 201, rr.Code, rr.Body.String())
	var retryResponse app.WorkflowStepApprovalResponse
	require.NoError(t, svc.db.Where(app.WorkflowStepApprovalResponse{InstallWorkflowStepApprovalID: approval.ID}).Take(&retryResponse).Error)
	require.Equal(t, app.WorkflowStepApprovalResponseTypeRetryPlan, retryResponse.Type)
	rr = request("PATCH", base, map[string]string{"approval_option": "approve-all"})
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.NoError(t, svc.db.First(&stored, "id = ?", wf.ID).Error)
	require.Equal(t, app.InstallApprovalOptionApproveAll, stored.ApprovalOption)
	require.NoError(t, svc.db.Model(&app.WorkflowStepApprovalResponse{}).Where(app.WorkflowStepApprovalResponse{InstallWorkflowStepApprovalID: approval.ID}).Count(&responses).Error)
	require.EqualValues(t, 1, responses)
	require.NoError(t, svc.db.WithContext(s.ctx).Delete(executionBinding).Error)
	rr = request("PATCH", base, map[string]string{"approval_option": "prompt"})
	require.Equal(t, 404, rr.Code, rr.Body.String())

	// Execution authority can cancel workflows before executable targets exist.
	executionBinding = grant(permissions.KindInstall, install.ID, permissions.InstallExecute)
	for _, status := range []app.Status{app.StatusPending, app.StatusInProgress} {
		cancelable := s.deps.Seeder.CreateWorkflow(s.ctx, t, install.ID, app.WorkflowTypeManualDeploy, testseed.WithWorkflowStatus(app.NewCompositeStatus(s.ctx, status)))
		rr = request("POST", "/v1/workflows/"+cancelable.ID+"/cancel", nil)
		require.Equal(t, 202, rr.Code, rr.Body.String())
		var after app.Workflow
		require.NoError(t, svc.db.First(&after, "id = ?", cancelable.ID).Error)
		require.Equal(t, app.StatusCancelled, after.Status.Status)
	}
	rr = request("POST", "/v1/workflows/cancel", CancelWorkflowsRequest{WorkflowIDs: []string{wf.ID, hidden.ID}})
	require.Equal(t, 200, rr.Code, rr.Body.String())
	var batch CancelWorkflowsResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &batch))
	require.Equal(t, []string{wf.ID}, batch.Cancelled)
	require.Len(t, batch.Errors, 1)
	require.Equal(t, hidden.ID, batch.Errors[0].WorkflowID)
	var hiddenAfter app.Workflow
	require.NoError(t, svc.db.First(&hiddenAfter, "id = ?", hidden.ID).Error)
	require.Equal(t, app.StatusPending, hiddenAfter.Status.Status)
	require.NoError(t, svc.db.WithContext(s.ctx).Delete(executionBinding).Error)

	inputConfig, err := svc.helpers.GetPinnedAppInputConfig(s.ctx, install.AppID, install.AppConfigID)
	require.NoError(t, err)
	s.deps.Seeder.CreateInstallInputs(s.ctx, t, install.ID, inputConfig.ID, map[string]*string{"region": generics.ToPtr("us-west-2")})
	var componentConfig app.ComponentConfigConnection
	require.NoError(t, svc.db.Preload("Component").Where(app.ComponentConfigConnection{AppConfigID: install.AppConfigID}).First(&componentConfig).Error)
	require.NoError(t, svc.db.Model(&app.ComponentConfigConnection{}).Where(app.ComponentConfigConnection{ID: componentConfig.ID}).Update("toggleable", true).Error)
	require.NotEmpty(t, inputConfig.AppInputs)
	require.NoError(t, svc.db.WithContext(s.ctx).Create(&app.AppInput{
		AppInputConfigID: inputConfig.ID, AppInputGroupID: inputConfig.AppInputs[0].AppInputGroupID,
		Name: config.EnabledOverrideInputName(componentConfig.Component.Name), DisplayName: "Component enabled",
		Type: app.AppInputTypeBool, Source: app.AppInputSourceVendor, Default: "true",
	}).Error)
	for name, tc := range map[string]struct {
		typ app.WorkflowType
		op  permissions.OperationID
	}{
		"provision":         {app.WorkflowTypeProvision, permissions.InstallExecute},
		"deprovision":       {app.WorkflowTypeDeprovision, permissions.InstallExecute},
		"sandbox teardown":  {app.WorkflowTypeDeprovisionSandbox, permissions.InstallExecute},
		"input update":      {app.WorkflowTypeInputUpdate, permissions.InstallConfigure},
		"component enable":  {app.WorkflowTypeComponentEnabled, permissions.InstallConfigure},
		"component disable": {app.WorkflowTypeComponentDisabled, permissions.InstallConfigure},
		"config update":     {app.WorkflowTypeAppBranchConfigUpdate, permissions.InstallConfigure},
		"secrets":           {app.WorkflowTypeSyncSecrets, permissions.InstallConfigure},
	} {
		s.Run(name, func() {
			var workflowID string
			switch tc.typ {
			case app.WorkflowTypeComponentEnabled, app.WorkflowTypeComponentDisabled:
				created := s.makeRequest("POST", fmt.Sprintf("/v1/installs/%s/components/%s/toggle", install.ID, componentConfig.ComponentID),
					ToggleInstallComponentRequest{Enabled: generics.ToPtr(tc.typ == app.WorkflowTypeComponentEnabled)})
				require.Equal(s.T(), 201, created.Code, created.Body.String())
				var response app.WorkflowResponse
				require.NoError(s.T(), json.Unmarshal(created.Body.Bytes(), &response))
				workflowID = response.WorkflowID
			case app.WorkflowTypeInputUpdate:
				created := s.makeRequest("PATCH", "/v1/installs/"+install.ID+"/inputs", UpdateInstallInputsRequest{Inputs: map[string]*string{"region": generics.ToPtr("us-east-1")}})
				require.Equal(s.T(), 200, created.Code, created.Body.String())
				var response app.InstallInputs
				require.NoError(s.T(), json.Unmarshal(created.Body.Bytes(), &response))
				require.NotNil(s.T(), response.WorkflowID)
				workflowID = *response.WorkflowID
			default:
				workflowID = s.deps.Seeder.CreateWorkflow(s.ctx, s.T(), install.ID, tc.typ).ID
			}
			path := "/v1/workflows/" + workflowID
			rr := request("PATCH", path, map[string]string{"approval_option": "approve-all"})
			require.Equal(s.T(), 404, rr.Code, rr.Body.String())
			execution := grant(permissions.KindInstall, install.ID, permissions.InstallExecute)
			if tc.op == permissions.InstallConfigure {
				rr = request("PATCH", path, map[string]string{"approval_option": "approve-all"})
				require.Equal(s.T(), 404, rr.Code, rr.Body.String())
				wrongScope := grant(permissions.KindInstall, sibling.ID, permissions.InstallConfigure)
				rr = request("PATCH", path, map[string]string{"approval_option": "approve-all"})
				require.Equal(s.T(), 404, rr.Code, rr.Body.String())
				require.NoError(s.T(), svc.db.WithContext(s.ctx).Delete(wrongScope).Error)
			}
			binding := grant(permissions.KindInstall, install.ID, tc.op)
			rr = request("PATCH", path, map[string]string{"approval_option": "approve-all"})
			require.Equal(s.T(), 200, rr.Code, rr.Body.String())
			require.NoError(s.T(), svc.db.WithContext(s.ctx).Delete(execution).Error)
			if tc.op == permissions.InstallConfigure {
				rr = request("PATCH", path, map[string]string{"approval_option": "prompt"})
				require.Equal(s.T(), 404, rr.Code, rr.Body.String())
			}
			require.NoError(s.T(), svc.db.WithContext(s.ctx).Delete(binding).Error)
		})
	}
	action := s.deps.Seeder.CreateActionWorkflow(s.ctx, t, s.testApp.ID)
	installedAction := app.InstallActionWorkflow{InstallID: install.ID, ActionWorkflowID: action.ID}
	require.NoError(t, svc.db.WithContext(s.ctx).Create(&installedAction).Error)
	configured := s.deps.Seeder.CreateWorkflow(s.ctx, t, install.ID, app.WorkflowTypeActionWorkflowRun,
		func(w *app.Workflow) { w.Metadata = pgtype.Hstore{"install_action_workflow_id": &installedAction.ID} })
	adhoc := s.deps.Seeder.CreateWorkflow(s.ctx, t, install.ID, app.WorkflowTypeActionWorkflowRun)
	adhocRun := app.InstallActionWorkflowRun{InstallID: install.ID, InstallWorkflowID: &adhoc.ID,
		TriggerType: app.ActionWorkflowTriggerTypeAdHoc, TriggeredByType: "account", TriggeredByID: principal.ID}
	require.NoError(t, svc.db.WithContext(s.ctx).Create(&adhocRun).Error)
	meta := pgtype.Hstore{"adhoc_action": generics.ToPtr("true"), "trigger_type": generics.ToPtr("adhoc"), "adhoc_action_run_id": &adhocRun.ID}
	require.NoError(t, svc.db.Model(adhoc).Update("metadata", meta).Error)
	for name, tc := range map[string]struct {
		workflow *app.Workflow
		op       permissions.OperationID
	}{"configured action": {configured, permissions.InstallExecute}, "ad-hoc action": {adhoc, permissions.ActionAdhocExecute}} {
		s.Run(name, func() {
			path := "/v1/workflows/" + tc.workflow.ID
			rr := request("PATCH", path, map[string]string{"approval_option": "approve-all"})
			require.Equal(s.T(), 404, rr.Code, rr.Body.String())
			execution := grant(permissions.KindInstall, install.ID, permissions.InstallExecute)
			if tc.op == permissions.ActionAdhocExecute {
				rr = request("PATCH", path, map[string]string{"approval_option": "approve-all"})
				require.Equal(s.T(), 404, rr.Code, rr.Body.String())
			}
			binding := grant(permissions.KindInstall, install.ID, tc.op)
			rr = request("PATCH", path, map[string]string{"approval_option": "approve-all"})
			require.Equal(s.T(), 200, rr.Code, rr.Body.String())
			require.NoError(s.T(), svc.db.WithContext(s.ctx).Delete(execution).Error)
			require.NoError(s.T(), svc.db.WithContext(s.ctx).Delete(binding).Error)
		})
	}
	runbook := app.Runbook{AppID: s.testApp.ID, Name: "acme-maintenance"}
	require.NoError(t, svc.db.WithContext(s.ctx).Create(&runbook).Error)
	config := app.RunbookConfig{AppID: s.testApp.ID, AppConfigID: s.testAppConfig.ID, RunbookID: runbook.ID}
	require.NoError(t, svc.db.WithContext(s.ctx).Create(&config).Error)
	trigger := app.Trigger{Name: "acme-ready", IngressKeyHash: s.testOrg.ID, AuthType: app.TriggerAuthTypeNone, Envelope: app.EventEnvelopeTypeNone, Status: app.TriggerStatusActive}
	require.NoError(t, svc.db.WithContext(s.ctx).Create(&trigger).Error)
	wait := app.RunbookStepConfig{RunbookConfigID: config.ID, Name: "wait", Type: app.RunbookStepTypeWaitForEvent, TriggerID: trigger.ID, EventTypes: []string{"acme.ready"}}
	require.NoError(t, svc.db.WithContext(s.ctx).Create(&wait).Error)
	installedRunbook := app.InstallRunbook{InstallID: install.ID, RunbookID: runbook.ID}
	require.NoError(t, svc.db.WithContext(s.ctx).Create(&installedRunbook).Error)
	started, err := s.deps.Runbooks.TriggerRunbookRun(s.ctx, runbookshelpers.TriggerRunbookRunRequest{
		Install: install, InstallRunbookID: installedRunbook.ID, RunbookConfigID: config.ID,
		TriggeredByID: s.testAcc.ID, StepSelections: []app.RunbookStepSelection{{StepID: wait.ID, Enabled: false}},
	})
	require.NoError(t, err)
	runbookWorkflow, run := started.Workflow, started.Run
	meta = runbookWorkflow.Metadata
	grant(permissions.KindInstall, install.ID, permissions.InstallExecute)
	rr = request("PATCH", "/v1/workflows/"+runbookWorkflow.ID, map[string]string{"approval_option": "approve-all"})
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.NoError(t, svc.db.Model(run).Update("step_selections", []app.RunbookStepSelection{}).Error)
	rr = request("PATCH", "/v1/workflows/"+runbookWorkflow.ID, map[string]string{"approval_option": "prompt"})
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.NoError(t, svc.db.WithContext(s.ctx).Delete(&trigger).Error)
	rr = request("PATCH", "/v1/workflows/"+runbookWorkflow.ID, map[string]string{"approval_option": "prompt"})
	require.Equal(t, 200, rr.Code, rr.Body.String())
	meta["install_id"] = &sibling.ID
	require.NoError(t, svc.db.Model(runbookWorkflow).Update("metadata", meta).Error)
	rr = request("PATCH", "/v1/workflows/"+runbookWorkflow.ID, map[string]string{"approval_option": "approve-all"})
	require.Equal(t, 404, rr.Code, rr.Body.String())
	for _, typ := range []app.WorkflowType{"unrecognized", app.WorkflowTypeActionWorkflowRun, app.WorkflowTypeRunbookRun} {
		unknown := s.deps.Seeder.CreateWorkflow(s.ctx, t, install.ID, typ)
		rr = request("PATCH", "/v1/workflows/"+unknown.ID, map[string]string{"approval_option": "approve-all"})
		require.Equal(t, 404, rr.Code, rr.Body.String())
	}
	appWorkflow := s.deps.Seeder.CreateWorkflow(s.ctx, t, s.testApp.ID, app.WorkflowTypeAppConfigBuild, testseed.WithWorkflowOwnerType("apps"))
	grant(permissions.KindOrg, s.testOrg.ID, permissions.InstallExecute)
	rr = request("PATCH", "/v1/workflows/"+appWorkflow.ID, map[string]string{"approval_option": "approve-all"})
	require.Equal(t, 404, rr.Code, rr.Body.String())
	grant(permissions.KindApp, s.testApp.ID, permissions.AppAutomationManage)
	rr = request("PATCH", "/v1/workflows/"+appWorkflow.ID, map[string]string{"approval_option": "approve-all"})
	require.Equal(t, 200, rr.Code, rr.Body.String())
	ownerless := s.deps.Seeder.CreateWorkflow(s.ctx, t, "", app.WorkflowTypeManualDeploy)
	rr = request("PATCH", "/v1/workflows/"+ownerless.ID, map[string]string{"approval_option": "approve-all"})
	require.Equal(t, 404, rr.Code, rr.Body.String())
	rr = request("POST", "/v1/workflows/"+ownerless.ID+"/cancel", nil)
	require.Equal(t, 202, rr.Code, rr.Body.String())
}
