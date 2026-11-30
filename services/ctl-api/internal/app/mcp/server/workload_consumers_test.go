package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog/plogotlp"
	"go.uber.org/zap"
	relapi "helm.sh/helm/v4/pkg/release"
	rspb "helm.sh/helm/v4/pkg/release/v1"

	"github.com/nuonco/nuon/pkg/generics"
	nuondriver "github.com/nuonco/nuon/pkg/helm/driver"
	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/runnerguard"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *MCPTestSuite) TestNativeRunnerProtocol() {
	for name, scenario := range map[string]struct {
		installOwned        bool
		missingRunnerStatus int
	}{
		"org runner":     {false, 403},
		"install runner": {true, 404},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, admin := s.deps.Seeder.EnsureAccount(context.Background(), t)
			ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
			require.NoError(t, s.deps.Authz.EnsureStandardRoles(ctx, org.ID))
			adminRole, err := s.deps.Authz.StandardRole(ctx, org.ID, roles.OrgAdmin)
			require.NoError(t, err)
			require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID,
				PrincipalType: app.BindingPrincipalAccount, PrincipalID: admin.ID, RoleID: adminRole.ID,
				ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}).Error)
			adminToken := s.deps.Seeder.CreateToken(ctx, t, admin, time.Now().Add(time.Hour)).Token
			group := app.RunnerGroup{OwnerType: "orgs", OwnerID: org.ID, Type: app.RunnerGroupTypeOrg, Platform: app.AppRunnerTypeAWS}
			if scenario.installOwned {
				a := s.deps.Seeder.CreateApp(ctx, t)
				s.deps.Seeder.CreateAppConfig(ctx, t, a.ID)
				install := s.deps.Seeder.CreateInstall(ctx, t, a)
				group.OwnerType, group.OwnerID, group.Type = "installs", install.ID, app.RunnerGroupTypeInstall
			}
			require.NoError(t, s.deps.DB.WithContext(ctx).Create(&group).Error)
			settings := app.RunnerGroupSettings{RunnerGroupID: group.ID, ContainerImageURL: "example.com/runner", ContainerImageTag: "test", SandboxMode: true}
			require.NoError(t, s.deps.DB.WithContext(ctx).Create(&settings).Error)
			runner := app.Runner{RunnerGroupID: group.ID, Name: "acme-build", Status: app.RunnerStatusActive}
			sibling := app.Runner{RunnerGroupID: group.ID, Name: "acme-sibling", Status: app.RunnerStatusActive}
			for _, r := range []*app.Runner{&runner, &sibling} {
				require.NoError(t, s.deps.DB.WithContext(ctx).Create(r).Error)
			}
			root, err := s.deps.Account.EnsureRunner(ctx, runner.ID)
			require.NoError(t, err)
			otherRoot, err := s.deps.Account.EnsureRunner(ctx, sibling.ID)
			require.NoError(t, err)
			rootToken := s.deps.Seeder.CreateToken(ctx, t, root, time.Now().Add(time.Hour)).Token
			otherToken := s.deps.Seeder.CreateToken(ctx, t, otherRoot, time.Now().Add(time.Hour)).Token
			job := s.deps.Seeder.CreateRunnerJob(ctx, t, org.ID, "orgs")
			otherJob := s.deps.Seeder.CreateRunnerJob(ctx, t, org.ID, "orgs")
			for _, j := range []*app.RunnerJob{job, otherJob} {
				require.NoError(t, s.deps.DB.Model(j).Updates(app.RunnerJob{RunnerID: runner.ID, Status: app.RunnerJobStatusAvailable, MaxExecutions: 3}).Error)
				_, err := s.deps.Account.EnsureRunnerJob(ctx, j.ID)
				require.NoError(t, err)
			}
			const secret = "acme-execution-credential"
			const rawPlan = `{"git_source":{"url":"https://acme:acme-execution-credential@example.com/repo"}}`
			var composite plantypes.CompositePlan
			require.NoError(t, json.Unmarshal([]byte(`{"build_plan":`+rawPlan+`}`), &composite))
			require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.RunnerJobPlan{
				RunnerJobID: job.ID, PlanJSON: rawPlan, CompositePlan: composite,
			}).Error)
			guard := runnerguard.New(runnerguard.Params{DB: s.deps.DB})
			router := tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, AdditionalMiddlewares: []gin.HandlerFunc{
				global.New(zap.NewNop()).Handler(),
				authmw.New(authmw.Params{L: zap.NewNop(), DB: s.deps.DB, AcctClient: s.deps.Account, MW: s.deps.MW}).Handler(),
				orgmw.New(orgmw.Params{DB: s.deps.DB, AuthzClient: s.deps.Authz}).Handler(),
				apisurface.New(apisurface.Params{}).Handler(permissions.APIRunner),
				guard.JobHandler(), guard.InstallHandler(),
			}})
			require.NoError(t, s.deps.Runners.RegisterRunnerRoutes(router))
			require.NoError(t, s.deps.Orgs.RegisterRunnerRoutes(router))
			request := func(t *testing.T, token, method, path string, body []byte, status int) *httptest.ResponseRecorder {
				t.Helper()
				req := httptest.NewRequest(method, path, bytes.NewReader(body))
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set("X-Nuon-Org-ID", org.ID)
				req.Header.Set("Content-Type", "application/json")
				rr := httptest.NewRecorder()
				router.ServeHTTP(rr, req)
				require.Equal(t, status, rr.Code, "%s %s: %s", method, path, rr.Body.String())
				return rr
			}
			var currentOrg app.Org
			require.NoError(t, json.Unmarshal(request(t, adminToken, "GET", "/v1/orgs/current", nil, 200).Body.Bytes(), &currentOrg))
			require.Equal(t, org.ID, currentOrg.ID)
			prefix := "/v1/runners/" + runner.ID
			planPaths := []string{prefix + "/jobs/" + job.ID + "/plan", "/v1/runner-jobs/" + job.ID + "/plan", "/v1/runner-jobs/" + job.ID + "/composite-plan"}
			for _, path := range planPaths {
				require.Contains(t, request(t, rootToken, "GET", path, nil, 200).Body.String(), secret)
				require.NotContains(t, request(t, adminToken, "GET", path, nil, 404).Body.String(), secret)
				request(t, otherToken, "GET", path, nil, 404)
			}
			for name, tc := range map[string]struct {
				token, method, path string
				status              int
			}{
				"root queue":              {rootToken, "GET", prefix + "/jobs", 200},
				"root assigned job":       {rootToken, "GET", prefix + "/jobs/" + job.ID, 200},
				"root deprecated job":     {rootToken, "GET", "/v1/runner-jobs/" + job.ID, 200},
				"other runner queue":      {otherToken, "GET", prefix + "/jobs", 404},
				"other runner job":        {otherToken, "GET", "/v1/runner-jobs/" + job.ID, 404},
				"management cannot poll":  {adminToken, "GET", prefix + "/jobs", 404},
				"management cannot claim": {adminToken, "POST", prefix + "/jobs/" + job.ID + "/token", 404},
				"root cannot report":      {rootToken, "PATCH", prefix + "/jobs/" + job.ID, 403},
			} {
				t.Run(name, func(t *testing.T) { request(t, tc.token, tc.method, tc.path, nil, tc.status) })
			}
			rr := request(t, rootToken, "GET", prefix+"/jobs?limit=1", nil, 200)
			var jobs []app.RunnerJob
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &jobs))
			require.Len(t, jobs, 1)
			require.Equal(t, runner.ID, jobs[0].RunnerID)
			rr = request(t, rootToken, "POST", prefix+"/jobs/"+job.ID+"/token", nil, 200)
			var claim struct {
				Token string `json:"token"`
			}
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &claim))
			require.NotEmpty(t, claim.Token)
			for _, path := range planPaths {
				require.Contains(t, request(t, claim.Token, "GET", path, nil, 200).Body.String(), secret)
			}
			runnerRouter := router
			router = tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, AdditionalMiddlewares: []gin.HandlerFunc{
				global.New(zap.NewNop()).Handler(),
				authmw.New(authmw.Params{L: zap.NewNop(), DB: s.deps.DB, AcctClient: s.deps.Account, MW: s.deps.MW}).Handler(),
				orgmw.New(orgmw.Params{DB: s.deps.DB, AuthzClient: s.deps.Authz}).Handler(),
				apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
			}})
			require.NoError(t, s.deps.Runners.RegisterPublicRoutes(router))
			for _, token := range []string{claim.Token, adminToken} {
				for _, path := range planPaths[1:] {
					body := request(t, token, "GET", path, nil, 200).Body.String()
					require.Contains(t, body, "https://example.com/repo")
					require.NotContains(t, body, secret)
				}
			}
			// Runner-scoped job inspection follows assignment on protocol routes.
			for _, path := range planPaths[1:] {
				request(t, rootToken, "GET", path, nil, 404)
				request(t, otherToken, "GET", path, nil, 404)
			}
			router = runnerRouter
			request(t, rootToken, "POST", prefix+"/jobs/"+job.ID+"/token", nil, 409)
			request(t, claim.Token, "GET", prefix+"/settings", nil, 200)
			request(t, claim.Token, "GET", prefix+"/jobs", nil, 404)
			request(t, claim.Token, "POST", prefix+"/jobs/"+otherJob.ID+"/token", nil, 403)
			request(t, claim.Token, "GET", "/v1/runner-jobs/"+otherJob.ID, nil, 404)
			rr = request(t, claim.Token, "POST", "/v1/runner-jobs/"+job.ID+"/executions", []byte(`{}`), 201)
			var execution app.RunnerJobExecution
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &execution))
			require.Equal(t, job.ID, execution.RunnerJobID)
			var persisted app.RunnerJob
			require.NoError(t, s.deps.DB.First(&persisted, app.RunnerJob{ID: job.ID}).Error)
			require.Equal(t, app.RunnerJobStatusInProgress, persisted.Status)
			request(t, claim.Token, "PATCH", "/v1/runner-jobs/"+job.ID+"/executions/"+execution.ID,
				[]byte(`{"status":"in-progress","status_description":"acme running"}`), 200)
			otherExecution := app.RunnerJobExecution{RunnerJobID: otherJob.ID, Status: app.RunnerJobExecutionStatusPending}
			require.NoError(t, s.deps.DB.WithContext(ctx).Create(&otherExecution).Error)
			request(t, claim.Token, "PATCH", "/v1/runner-jobs/"+job.ID+"/executions/"+otherExecution.ID, []byte(`{"status":"failed"}`), 404)
			require.NoError(t, s.deps.DB.First(&otherExecution, app.RunnerJobExecution{ID: otherExecution.ID}).Error)
			require.Equal(t, app.RunnerJobExecutionStatusPending, otherExecution.Status)
			process := app.RunnerProcess{RunnerID: runner.ID, Type: app.RunnerProcessTypeBuild}
			otherProcess := app.RunnerProcess{RunnerID: sibling.ID, Type: app.RunnerProcessTypeBuild}
			for _, p := range []*app.RunnerProcess{&process, &otherProcess} {
				require.NoError(t, s.deps.DB.WithContext(ctx).Create(p).Error)
			}
			request(t, rootToken, "PATCH", prefix+"/processes/"+process.ID, []byte(`{"status":"running","status_description":"acme ready"}`), 200)
			request(t, rootToken, "PATCH", prefix+"/processes/"+otherProcess.ID, []byte(`{"status":"running"}`), 404)
			request(t, adminToken, "GET", prefix+"/processes/"+otherProcess.ID, nil, 404)
			request(t, claim.Token, "PATCH", prefix+"/processes/"+process.ID, []byte(`{"status":"running"}`), 404)
			stream := app.LogStream{OwnerID: runner.ID, OwnerType: "runner_operations"}
			processStream := app.LogStream{OwnerID: process.ID, OwnerType: "runner_processes"}
			for _, stream := range []*app.LogStream{&stream, &processStream} {
				require.NoError(t, s.deps.DB.WithContext(ctx).Create(stream).Error)
				export := plogotlp.NewExportRequest()
				record := export.Logs().ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
				record.SetTimestamp(pcommon.NewTimestampFromTime(time.Now()))
				record.Body().SetStr("acme protocol log")
				payload, err := export.MarshalProto()
				require.NoError(t, err)
				request(t, rootToken, "POST", "/v1/log-streams/"+stream.ID+"/logs", payload, 201)
				request(t, otherToken, "POST", "/v1/log-streams/"+stream.ID+"/logs", payload, 404)
				var logs []app.OtelLogRecord
				require.NoError(t, s.deps.CHDB.Where(app.OtelLogRecord{LogStreamID: stream.ID}).Find(&logs).Error)
				require.Len(t, logs, 1)
				require.Equal(t, "acme protocol log", logs[0].Body)
				require.Equal(t, org.ID, logs[0].OrgID)
			}
			request(t, rootToken, "POST", "/v1/log-streams/"+*job.LogStreamID+"/logs", nil, 201)
			logToken, err := s.deps.Account.IssueLogStreamToken(ctx, org.ID, stream.ID, time.Hour)
			require.NoError(t, err)
			request(t, logToken.Token, "POST", "/v1/log-streams/"+stream.ID+"/logs", nil, 201)
			request(t, logToken.Token, "POST", "/v1/log-streams/"+processStream.ID+"/logs", nil, 404)
			request(t, logToken.Token, "GET", prefix+"/settings", nil, 404)
			require.NoError(t, s.deps.DB.Model(job).Update("runner_id", sibling.ID).Error)
			request(t, claim.Token, "GET", prefix+"/settings", nil, 404)
			request(t, claim.Token, "GET", "/v1/runners/"+sibling.ID+"/settings", nil, 200)
			request(t, rootToken, "GET", "/v1/runner-jobs/"+job.ID, nil, 404)
			request(t, otherToken, "GET", "/v1/runner-jobs/"+job.ID, nil, 200)
			require.NoError(t, s.deps.DB.Where(app.RoleBinding{PrincipalID: root.ID}).Delete(&app.RoleBinding{}).Error)
			request(t, rootToken, "GET", prefix+"/jobs", nil, 403)
			require.NoError(t, s.deps.DB.Delete(&sibling).Error)
			request(t, claim.Token, "GET", "/v1/runner-jobs/"+job.ID, nil, scenario.missingRunnerStatus)
			router = tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, AdditionalMiddlewares: []gin.HandlerFunc{
				global.New(zap.NewNop()).Handler(),
				authmw.New(authmw.Params{L: zap.NewNop(), DB: s.deps.DB, AcctClient: s.deps.Account, MW: s.deps.MW}).Handler(),
				orgmw.New(orgmw.Params{DB: s.deps.DB, AuthzClient: s.deps.Authz}).Handler(),
				apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
			}})
			require.NoError(t, s.deps.Runners.RegisterPublicRoutes(router))
			for _, path := range planPaths[1:] {
				body := request(t, adminToken, "GET", path, nil, 200).Body.String()
				require.Contains(t, body, "https://example.com/repo")
				require.NotContains(t, body, secret)
			}
		})
	}
}

func (s *MCPTestSuite) TestNativeInstallWorkloadConsumers() {
	t := s.T()
	ctx, _ := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	require.NoError(t, s.deps.Authz.EnsureStandardRoles(ctx, org.ID))
	a := s.deps.Seeder.CreateApp(ctx, t)
	config := s.deps.Seeder.CreateAppConfig(ctx, t, a.ID)
	install := s.deps.Seeder.CreateInstall(ctx, t, a)
	sibling := s.deps.Seeder.CreateInstall(ctx, t, a)
	otherApp := s.deps.Seeder.CreateApp(ctx, t)
	otherConfig := s.deps.Seeder.CreateAppConfig(ctx, t, otherApp.ID)
	group := app.RunnerGroup{OwnerType: "installs", OwnerID: install.ID, Type: app.RunnerGroupTypeInstall, Platform: app.AppRunnerTypeAWS}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&group).Error)
	runner := app.Runner{RunnerGroupID: group.ID, Name: "acme-install", Status: app.RunnerStatusActive}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&runner).Error)
	root, err := s.deps.Account.EnsureRunner(ctx, runner.ID)
	require.NoError(t, err)
	job := s.deps.Seeder.CreateRunnerJob(ctx, t, install.ID, "installs")
	require.NoError(t, s.deps.DB.Model(job).Update("runner_id", runner.ID).Error)
	jobAccount, err := s.deps.Account.EnsureRunnerJob(ctx, job.ID)
	require.NoError(t, err)
	stack, err := s.deps.Account.EnsureStack(ctx, install.InstallStack.ID)
	require.NoError(t, err)
	collector, err := s.deps.Account.EnsureTelemetryCollector(ctx, org.ID, install.ID)
	require.NoError(t, err)
	tokens := make(map[string]string)
	for name, id := range map[string]string{"runner": root.ID, "job": jobAccount.AccountID, "stack": stack.AccountID, "collector": collector.AccountID} {
		acct, err := s.deps.Account.FetchNativeAccount(ctx, id)
		require.NoError(t, err)
		tokens[name] = s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour)).Token
	}
	guard := runnerguard.New(runnerguard.Params{DB: s.deps.DB})
	router := tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(zap.NewNop()).Handler(),
		authmw.New(authmw.Params{L: zap.NewNop(), DB: s.deps.DB, AcctClient: s.deps.Account, AccountsHelpers: s.deps.AccountsHelpers, MW: s.deps.MW}).Handler(),
		orgmw.NewRunner(orgmw.Params{DB: s.deps.DB, AuthzClient: s.deps.Authz}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APIRunner),
		guard.JobHandler(), guard.InstallHandler(),
	}})
	for _, service := range []api.Service{s.deps.Runners, s.deps.Apps, s.deps.Actions, s.deps.Installs, s.deps.Stacks} {
		require.NoError(t, service.RegisterRunnerRoutes(router))
	}
	request := func(t *testing.T, principal, method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+tokens[principal])
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(t, status, rr.Code, "%s %s as %s: %s", method, path, principal, rr.Body.String())
		return rr
	}
	workspace := app.TerraformWorkspace{OwnerID: install.ID, OwnerType: "installs"}
	otherWorkspace := app.TerraformWorkspace{OwnerID: sibling.ID, OwnerType: "installs"}
	for _, ws := range []*app.TerraformWorkspace{&workspace, &otherWorkspace} {
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(ws).Error)
	}
	component := s.deps.Seeder.CreateComponent(ctx, t, a.ID, app.ComponentTypeHelmChart)
	ic := s.deps.Seeder.CreateInstallComponent(ctx, t, install.ID, component.ID)
	chart := app.HelmChart{OwnerID: ic.ID, OwnerType: "install_components"}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&chart).Error)
	otherIC := s.deps.Seeder.CreateInstallComponent(ctx, t, sibling.ID, component.ID)
	otherChart := app.HelmChart{OwnerID: otherIC.ID, OwnerType: "install_components"}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&otherChart).Error)
	action := s.deps.Seeder.CreateActionWorkflow(ctx, t, a.ID)
	actionConfig := s.deps.Seeder.CreateActionWorkflowConfig(ctx, t, a.ID, config.ID, action.ID)
	run := app.InstallActionWorkflowRun{InstallID: install.ID, ActionWorkflowConfigID: generics.NewNullString(actionConfig.ID)}
	otherRun := app.InstallActionWorkflowRun{InstallID: install.ID, ActionWorkflowConfigID: generics.NewNullString(actionConfig.ID)}
	for _, r := range []*app.InstallActionWorkflowRun{&run, &otherRun} {
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(r).Error)
	}
	step := app.InstallActionWorkflowRunStep{InstallActionWorkflowRunID: run.ID, Status: app.InstallActionWorkflowRunStepStatusPending, ExecutionDuration: time.Second}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&step).Error)
	for name, tc := range map[string]struct {
		principal, method, path, body string
		status                        int
	}{
		"job app config":                {"job", "GET", "/v1/apps/" + a.ID + "/config/" + config.ID, "", 200},
		"runner app config":             {"runner", "GET", "/v1/apps/" + a.ID + "/config/" + config.ID, "", 200},
		"wrong config parent":           {"job", "GET", "/v1/apps/" + a.ID + "/config/" + otherConfig.ID, "", 404},
		"different app":                 {"job", "GET", "/v1/apps/" + otherApp.ID + "/config/" + otherConfig.ID, "", 404},
		"job action config":             {"job", "GET", "/v1/action-workflows/configs/" + actionConfig.ID, "", 200},
		"job latest action config":      {"job", "GET", "/v1/action-workflows/" + action.ID + "/latest-config", "", 200},
		"job workspace":                 {"job", "GET", "/v1/terraform-workspaces/" + workspace.ID, "", 200},
		"runner workspace":              {"runner", "GET", "/v1/terraform-workspaces/" + workspace.ID, "", 200},
		"sibling workspace":             {"job", "GET", "/v1/terraform-workspaces/" + otherWorkspace.ID, "", 404},
		"job helm":                      {"job", "GET", "/v1/helm-releases/" + chart.ID + "/releases/acme", "", 200},
		"collector cannot read state":   {"collector", "GET", "/v1/terraform-workspaces/" + workspace.ID, "", 404},
		"collector settings":            {"collector", "GET", "/v1/installs/" + install.ID + "/telemetry/collector-settings", "", 200},
		"collector sibling":             {"collector", "GET", "/v1/installs/" + sibling.ID + "/telemetry/collector-settings", "", 404},
		"stack config":                  {"stack", "GET", "/v1/stacks/" + install.ID + "/config", "", 200},
		"stack sibling":                 {"stack", "GET", "/v1/stacks/" + sibling.ID + "/config", "", 404},
		"collector cannot report stack": {"collector", "POST", "/v1/stacks/" + install.ID + "/phone-home", `{"request_type":"Delete"}`, 404},
		"stack delete report":           {"stack", "POST", "/v1/stacks/" + install.ID + "/phone-home", `{"request_type":"Delete"}`, 201},
		"wrong action run":              {"job", "PUT", "/v1/installs/" + install.ID + "/action-workflow-runs/" + otherRun.ID + "/steps/" + step.ID, `{"status":"error"}`, 404},
	} {
		t.Run(name, func(t *testing.T) { request(t, tc.principal, tc.method, tc.path, tc.body, tc.status) })
	}
	var storedStep app.InstallActionWorkflowRunStep
	require.NoError(t, s.deps.DB.First(&storedStep, app.InstallActionWorkflowRunStep{ID: step.ID}).Error)
	require.Equal(t, app.InstallActionWorkflowRunStepStatusPending, storedStep.Status)
	request(t, "job", "PUT", "/v1/installs/"+install.ID+"/action-workflow-runs/"+action.ID+"/steps/"+step.ID, `{"status":"in-progress","execution_duration":99}`, 200)
	require.NoError(t, s.deps.DB.First(&storedStep, app.InstallActionWorkflowRunStep{ID: step.ID}).Error)
	require.Equal(t, app.InstallActionWorkflowRunStepStatusInProgress, storedStep.Status)
	request(t, "job", "PUT", "/v1/installs/"+install.ID+"/action-workflow-runs/"+run.ID+"/steps/"+step.ID, `{"status":"finished","execution_duration":123}`, 200)
	require.NoError(t, s.deps.DB.First(&storedStep, app.InstallActionWorkflowRunStep{ID: step.ID}).Error)
	require.Equal(t, app.InstallActionWorkflowRunStepStatusFinished, storedStep.Status)
	require.Equal(t, time.Duration(123), storedStep.ExecutionDuration)
	rr := request(t, "job", "GET", "/v1/terraform-workspaces?limit=100", "", 200)
	var workspaces []app.TerraformWorkspace
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &workspaces))
	ids := make([]string, 0, len(workspaces))
	for _, ws := range workspaces {
		ids = append(ids, ws.ID)
	}
	require.ElementsMatch(t, []string{workspace.ID, install.InstallSandbox.TerraformWorkspace.ID}, ids)
	request(t, "job", "POST", "/v1/terraform-backend?workspace_id="+workspace.ID, `{"version":4,"serial":7,"lineage":"acme"}`, 200)
	rr = request(t, "job", "GET", "/v1/terraform-backend?workspace_id="+workspace.ID, "", 200)
	require.JSONEq(t, `{"version":4,"serial":7,"lineage":"acme"}`, rr.Body.String())
	request(t, "job", "GET", "/v1/terraform-workspaces/"+workspace.ID+"?org_id=org_not_member", "", 403)
	runnerRouter := router
	router = tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(zap.NewNop()).Handler(),
		authmw.New(authmw.Params{L: zap.NewNop(), DB: s.deps.DB, AcctClient: s.deps.Account, MW: s.deps.MW}).Handler(),
		orgmw.New(orgmw.Params{DB: s.deps.DB, AuthzClient: s.deps.Authz}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	for _, service := range []api.Service{s.deps.Runners, s.deps.Apps, s.deps.Actions} {
		require.NoError(t, service.RegisterPublicRoutes(router))
	}
	for _, principal := range []string{"runner", "job"} {
		for name, tc := range map[string]struct {
			method, path, body string
			status             int
		}{
			"same state read":       {"GET", "/v1/terraform-backend?workspace_id=" + workspace.ID, "", 200},
			"same state write":      {"POST", "/v1/terraform-backend?workspace_id=" + workspace.ID, `{"version":4,"serial":8,"lineage":"acme"}`, 200},
			"sibling state write":   {"POST", "/v1/terraform-backend?workspace_id=" + otherWorkspace.ID, `{"version":4,"serial":99}`, 404},
			"different app rule":    {"GET", "/v1/apps/" + a.ID + "/config/" + config.ID, "", 404},
			"different action rule": {"GET", "/v1/action-workflows/configs/" + actionConfig.ID, "", 404},
		} {
			t.Run(principal+" public "+name, func(t *testing.T) {
				separator := "?"
				if strings.Contains(tc.path, "?") {
					separator = "&"
				}
				request(t, principal, tc.method, tc.path+separator+"org_id="+org.ID, tc.body, tc.status)
			})
		}
	}
	router = runnerRouter
	rr = request(t, "job", "GET", "/v1/terraform-backend?workspace_id="+workspace.ID, "", 200)
	require.JSONEq(t, `{"version":4,"serial":8,"lineage":"acme"}`, rr.Body.String())
	var siblingStates int64
	require.NoError(t, s.deps.DB.Model(&app.TerraformWorkspaceState{}).Where(app.TerraformWorkspaceState{TerraformWorkspaceID: otherWorkspace.ID}).Count(&siblingStates).Error)
	require.Zero(t, siblingStates)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	driver, err := nuondriver.NewNuonDriver(server.URL+"/v1/helm-releases/"+chart.ID, tokens["job"])
	require.NoError(t, err)
	release := &rspb.Release{Name: "acme", Namespace: "acme", Version: 1, Info: &rspb.Info{Status: "deployed"}}
	siblingDriver, err := nuondriver.NewNuonDriver(server.URL+"/v1/helm-releases/"+otherChart.ID, tokens["job"])
	require.NoError(t, err)
	require.ErrorContains(t, siblingDriver.Create("release.v1", release), "404")
	var siblingReleases int64
	require.NoError(t, s.deps.DB.Model(&app.HelmRelease{}).Where(app.HelmRelease{HelmChartID: otherChart.ID}).Count(&siblingReleases).Error)
	require.Zero(t, siblingReleases)
	require.NoError(t, driver.Create("release.v1", release))
	stored, err := driver.Get("release.v1")
	require.NoError(t, err)
	require.Equal(t, release, stored)
	release.Info.Status = "superseded"
	require.NoError(t, driver.Update("release.v1", release))
	listed, err := driver.List(func(relapi.Releaser) bool { return true })
	require.NoError(t, err)
	require.Equal(t, []relapi.Releaser{release}, listed)
	queried, err := driver.Query(map[string]string{"status": "superseded"})
	require.NoError(t, err)
	require.Equal(t, []relapi.Releaser{release}, queried)
	deleted, err := driver.Delete("release.v1")
	require.NoError(t, err)
	require.Equal(t, release, deleted)
	var releases int64
	require.NoError(t, s.deps.DB.Model(&app.HelmRelease{}).Where(app.HelmRelease{HelmChartID: chart.ID}).Count(&releases).Error)
	require.Zero(t, releases)
	for _, id := range []string{jobAccount.AccountID, stack.AccountID, collector.AccountID} {
		require.NoError(t, s.deps.DB.Where(app.RoleBinding{PrincipalID: id}).Delete(&app.RoleBinding{}).Error)
	}
	_, err = driver.List(func(relapi.Releaser) bool { return true })
	require.ErrorContains(t, err, "403")
	request(t, "job", "GET", "/v1/terraform-workspaces/"+workspace.ID, "", 403)
	request(t, "stack", "POST", "/v1/stacks/"+install.ID+"/phone-home", `{"request_type":"Delete"}`, 403)
	request(t, "collector", "GET", "/v1/installs/"+install.ID+"/telemetry/collector-settings", "", 403)
}
