package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	controlmetrics "github.com/nuonco/nuon/services/ctl-api/internal/pkg/metrics"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *MCPTestSuite) TestNativeResourceConsumers() {
	t := s.T()
	ctx, acct := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	a := s.deps.Seeder.CreateApp(ctx, t)
	config := s.deps.Seeder.CreateAppConfig(ctx, t, a.ID)
	install := s.deps.Seeder.CreateInstall(ctx, t, a)
	sibling := s.deps.Seeder.CreateInstall(ctx, t, a)
	var cc app.ComponentConfigConnection
	require.NoError(t, s.deps.DB.Where(app.ComponentConfigConnection{AppConfigID: config.ID}).First(&cc).Error)
	build := s.deps.Seeder.CreateComponentBuild(ctx, t, cc.ID)
	ic := s.deps.Seeder.CreateInstallComponent(ctx, t, install.ID, cc.ComponentID)
	siblingIC := s.deps.Seeder.CreateInstallComponent(ctx, t, sibling.ID, cc.ComponentID)
	deploy := s.deps.Seeder.CreateInstallDeploy(ctx, t, ic.ID, build.ID)
	siblingDeploy := s.deps.Seeder.CreateInstallDeploy(ctx, t, siblingIC.ID, build.ID)
	job := s.deps.Seeder.CreateRunnerJob(ctx, t, deploy.ID, "install_deploys")
	siblingJob := s.deps.Seeder.CreateRunnerJob(ctx, t, siblingDeploy.ID, "install_deploys")
	buildJob := s.deps.Seeder.CreateRunnerJob(ctx, t, build.ID, "component_builds")
	foreignCtx, foreignOrg := s.deps.Seeder.EnsureOrg(ctx, t)
	foreignJob := s.deps.Seeder.CreateRunnerJob(foreignCtx, t, foreignOrg.ID, "orgs")
	require.NoError(t, s.deps.DB.Model(foreignJob).Update("log_stream_id", *job.LogStreamID).Error)
	for i, j := range []*app.RunnerJob{job, siblingJob, buildJob, foreignJob} {
		require.NoError(t, s.deps.CHDB.WithContext(ctx).Create(&app.OtelLogRecord{OrgID: j.OrgID,
			LogStreamID: *j.LogStreamID, Timestamp: time.Now().Add(time.Duration(-i-1) * time.Minute),
			Body: j.ID, SeverityText: "INFO"}).Error)
		require.NoError(t, s.deps.CHDB.WithContext(ctx).Create(&app.OtelTraceIngestion{RunnerID: j.RunnerID,
			RunnerJobID: j.ID, SpanID: j.ID, TraceID: j.ID, Timestamp: time.Now().Add(-time.Minute), SpanName: j.ID}).Error)
	}
	group := app.RunnerGroup{OwnerID: install.ID, OwnerType: "installs", Type: app.RunnerGroupTypeInstall, Platform: app.AppRunnerTypeAWS}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&group).Error)
	runner := app.Runner{RunnerGroupID: group.ID, Name: "acme-runner", Status: app.RunnerStatusActive}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&runner).Error)
	for _, j := range []*app.RunnerJob{job, siblingJob} {
		require.NoError(t, s.deps.DB.Model(j).Update("runner_id", runner.ID).Error)
	}
	mngLog := app.LogStream{OwnerID: runner.ID, OwnerType: "runner_operations"}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&mngLog).Error)
	installProcess := app.RunnerProcess{RunnerID: runner.ID, Type: app.RunnerProcessTypeInstall}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&installProcess).Error)
	runnerLog := app.LogStream{OwnerID: runner.ID, OwnerType: "runners"}
	processLog := app.LogStream{OwnerID: installProcess.ID, OwnerType: "runner_processes"}
	for _, stream := range []*app.LogStream{&runnerLog, &processLog} {
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(stream).Error)
	}
	process := app.RunnerProcess{RunnerID: buildJob.RunnerID, Type: app.RunnerProcessTypeInstall}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&process).Error)
	workspace := app.TerraformWorkspace{OwnerID: ic.ID, OwnerType: "install_components"}
	siblingWorkspace := app.TerraformWorkspace{OwnerID: sibling.ID, OwnerType: "installs"}
	for _, ws := range []*app.TerraformWorkspace{&workspace, &siblingWorkspace} {
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(ws).Error)
	}
	state := app.TerraformWorkspaceStateJSON{WorkspaceID: workspace.ID, Contents: []byte(`{"acme":"visible"}`)}
	siblingState := app.TerraformWorkspaceStateJSON{WorkspaceID: siblingWorkspace.ID, Contents: []byte(`{"acme":"hidden"}`)}
	for _, st := range []*app.TerraformWorkspaceStateJSON{&state, &siblingState} {
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(st).Error)
	}
	queue := app.Queue{OrgID: &org.ID, OwnerID: install.ID, OwnerType: "installs", Name: "acme-signals", MaxInFlight: 1, MaxDepth: 10}
	siblingQueue := app.Queue{OrgID: &org.ID, OwnerID: sibling.ID, OwnerType: "installs", Name: "acme-signals", MaxInFlight: 1, MaxDepth: 10}
	for _, q := range []*app.Queue{&queue, &siblingQueue} {
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(q).Error)
	}
	signal := app.QueueSignal{QueueID: queue.ID, OrgID: &org.ID}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&signal).Error)
	siblingSignal := app.QueueSignal{QueueID: siblingQueue.ID, OrgID: &org.ID}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&siblingSignal).Error)
	report := app.PolicyReport{AppID: a.ID, InstallID: &install.ID, OwnerID: deploy.ID, OwnerType: app.PolicyReportOwnerTypeInstallDeploy, EvaluatedAt: time.Now()}
	// Display metadata must not give a sibling deploy the visible install's authority.
	siblingReport := app.PolicyReport{AppID: a.ID, InstallID: &install.ID, OwnerID: siblingDeploy.ID, OwnerType: app.PolicyReportOwnerTypeInstallDeploy, EvaluatedAt: time.Now()}
	for _, r := range []*app.PolicyReport{&report, &siblingReport} {
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(r).Error)
	}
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
	reader := grant(permissions.KindInstall, install.ID, permissions.RunnerJobInspect, permissions.RunnerInspect,
		permissions.LogStreamRead, permissions.TerraformRead, permissions.QueueInspect, permissions.PolicyReportInspect, permissions.WorkflowInspect)
	router := tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, TestOrg: org, TestAcc: acct, NativeAuth: true})
	for _, svc := range []api.Service{s.deps.Runners, s.deps.Queues, s.deps.Reports, s.deps.Bundles} {
		require.NoError(t, svc.RegisterPublicRoutes(router))
	}
	request := func(method, path string, body any, status int) *httptest.ResponseRecorder {
		t := s.T()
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
	for name, tc := range map[string]struct {
		path string
		ids  []string
	}{
		"jobs":       {"/v1/runners/" + runner.ID + "/jobs?limit=1", []string{job.ID}},
		"queues":     {"/v1/queues?limit=1", []string{queue.ID}},
		"reports":    {"/v1/policy-reports?limit=1", []string{report.ID}},
		"workspaces": {"/v1/terraform-workspaces", []string{workspace.ID, install.InstallSandbox.TerraformWorkspace.ID}},
	} {
		s.Run(name, func() {
			t := s.T()
			rr := request("GET", tc.path, nil, 200)
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &rows))
			var ids []string
			for _, row := range rows {
				ids = append(ids, row["id"].(string))
			}
			require.ElementsMatch(t, tc.ids, ids)
			if name == "jobs" || name == "reports" {
				require.Equal(t, "false", rr.Header().Get("X-Nuon-Page-Next"))
			}
		})
	}
	for _, path := range []string{"/v1/runner-jobs/" + job.ID, "/v1/log-streams/" + mngLog.ID,
		"/v1/log-streams/" + runnerLog.ID, "/v1/log-streams/" + processLog.ID,
		"/v1/runners/" + runner.ID, "/v1/queues/" + queue.ID, "/v1/queues/" + queue.ID + "/signals/" + signal.ID,
		"/v1/policy-reports/" + report.ID, "/v1/policy-reports/" + report.ID + "/export"} {
		request("GET", path, nil, 200)
	}
	for _, path := range []string{"/v1/runner-jobs/" + siblingJob.ID, "/v1/runner-jobs/" + foreignJob.ID,
		"/v1/log-streams/" + *siblingJob.LogStreamID, "/v1/terraform-workspaces/" + siblingWorkspace.ID,
		"/v1/runners/" + runner.ID + "/processes/" + process.ID, "/v1/queues/" + siblingQueue.ID,
		"/v1/queues/" + queue.ID + "/signals/" + siblingSignal.ID, "/v1/policy-reports/" + siblingReport.ID,
		"/v1/apps/" + a.ID + "/policy-analytics/summary"} {
		request("GET", path, nil, 404)
	}
	request("GET", "/v1/queues/"+queue.ID+"/signals/"+signal.ID+"/graph", nil, 403)
	rr := request("GET", "/v1/log-streams/"+*job.LogStreamID+"/spans", nil, 200)
	var spans []map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &spans))
	require.Len(t, spans, 1)
	require.Equal(t, job.ID, spans[0]["runner_job_id"])
	for _, prefix := range []string{"/v1/terraform-workspaces/", "/v1/runners/terraform-workspace/"} {
		rr = request("GET", prefix+workspace.ID+"/state-json/"+state.ID+"/raw", nil, 200)
		require.JSONEq(t, string(state.Contents), rr.Body.String())
		request("GET", prefix+workspace.ID+"/state-json/"+siblingState.ID+"/raw", nil, 404)
	}
	request("POST", "/v1/terraform-backend?workspace_id="+workspace.ID, map[string]any{"version": 4}, 404)
	request("POST", "/v1/terraform-workspaces", map[string]string{"owner_id": install.ID, "owner_type": "installs"}, 404)
	creator := grant(permissions.KindInstall, install.ID, permissions.TerraformCreate)
	request("POST", "/v1/terraform-workspaces", map[string]string{"owner_id": install.ID, "owner_type": "installs"}, 201)
	request("POST", "/v1/terraform-workspaces", map[string]string{"owner_id": sibling.ID, "owner_type": "installs"}, 404)
	require.NoError(t, s.deps.DB.Delete(creator).Error)
	token := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
	require.NoError(t, s.deps.DB.Model(token).Updates(app.Token{TokenType: app.TokenTypeOAuth, Role: string(app.RoleTypeOrgAdmin)}).Error)
	metrics, err := controlmetrics.NewHTTPMetrics(noop.NewMeterProvider())
	require.NoError(t, err)
	server := New(Params{LC: fxtest.NewLifecycle(t), DB: s.deps.DB, AcctClient: s.deps.Account, AuthzClient: s.deps.Authz,
		L: zap.NewNop(), Cfg: s.deps.Cfg, MW: s.deps.MW, HTTPMetrics: metrics, Services: []api.Service{s.deps.Runners}})
	ts := httptest.NewServer(server.httpServer.Handler)
	defer ts.Close()
	session := identitySession(t, ts.URL, token.Token, org.ID)
	denied := func(tool string, args map[string]any) {
		t.Helper()
		out, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
		require.NoError(t, err)
		require.True(t, out.IsError, "%+v", out.Content)
	}
	out := identityCall(t, session, "get_deploy_logs", map[string]any{"deploy_id": deploy.ID})
	require.Equal(t, float64(1), out["returned_records"])
	require.Equal(t, job.ID, out["logs"].([]any)[0].(map[string]any)["body"])
	denied("get_deploy_logs", map[string]any{"deploy_id": siblingDeploy.ID})
	denied("get_build_logs", map[string]any{"build_id": build.ID})
	workflow := s.deps.Seeder.CreateWorkflow(ctx, t, install.ID, app.WorkflowTypeDeployComponents)
	step := s.deps.Seeder.CreateWorkflowStep(ctx, t, workflow.ID)
	out = identityCall(t, session, "get_workflow_step_logs", map[string]any{"step_id": step.ID})
	require.Equal(t, "This step has no log stream yet.", out["message"])
	require.NoError(t, s.deps.DB.Model(step).Updates(app.WorkflowStep{StepTargetID: deploy.ID, StepTargetType: string(app.WorkflowStepTargetTypeInstallDeploys)}).Error)
	out = identityCall(t, session, "get_workflow_step_logs", map[string]any{"step_id": step.ID})
	require.Equal(t, *job.LogStreamID, out["log_stream_id"])
	require.NoError(t, s.deps.DB.Delete(reader).Error)
	denied("get_deploy_logs", map[string]any{"deploy_id": deploy.ID})
	request("GET", "/v1/runner-jobs/"+job.ID, nil, 404)
	jobReader := grant(permissions.KindRunnerJob, job.ID, permissions.RunnerJobInspect, permissions.LogStreamRead)
	identityCall(t, session, "get_deploy_logs", map[string]any{"deploy_id": deploy.ID})
	request("GET", "/v1/runner-jobs/"+job.ID, nil, 200)
	denied("get_workflow_step_logs", map[string]any{"step_id": step.ID})
	require.NoError(t, s.deps.DB.Delete(jobReader).Error)
	grant(permissions.KindLogStream, *buildJob.LogStreamID, permissions.LogStreamRead)
	identityCall(t, session, "get_build_logs", map[string]any{"build_id": build.ID})
	historyReader := grant(permissions.KindInstall, install.ID, permissions.LogStreamRead,
		permissions.RunnerInspect, permissions.RunnerJobInspect, permissions.PolicyReportInspect, permissions.TerraformRead, permissions.TerraformCreate)
	request("GET", "/v1/log-streams/"+*job.LogStreamID, nil, 200)
	for _, ancestor := range []any{deploy, ic, &group} {
		require.NoError(t, s.deps.DB.Delete(ancestor).Error)
		for _, path := range []string{"/v1/runner-jobs/" + job.ID, "/v1/log-streams/" + *job.LogStreamID,
			"/v1/log-streams/" + runnerLog.ID, "/v1/log-streams/" + processLog.ID,
			"/v1/log-streams/" + mngLog.ID, "/v1/terraform-workspaces/" + workspace.ID, "/v1/policy-reports/" + report.ID} {
			request("GET", path, nil, 200)
		}
		for _, tc := range map[string]struct{ path, id string }{
			"jobs":    {"/v1/runners/" + runner.ID + "/jobs?limit=1", job.ID},
			"reports": {"/v1/policy-reports?limit=1", report.ID},
		} {
			rr := request("GET", tc.path, nil, 200)
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &rows))
			require.Len(t, rows, 1)
			require.Equal(t, tc.id, rows[0]["id"])
			require.Equal(t, "false", rr.Header().Get("X-Nuon-Page-Next"))
		}
	}
	request("POST", "/v1/terraform-workspaces", map[string]string{"owner_id": ic.ID, "owner_type": "install_components"}, 404)
	request("POST", "/v1/terraform-workspaces", map[string]string{"owner_id": install.ID, "owner_type": "unknown"}, 404)
	// Retained ancestry still has to agree on the tenant at every edge.
	require.NoError(t, s.deps.DB.Unscoped().Model(ic).Update("org_id", foreignOrg.ID).Error)
	request("GET", "/v1/log-streams/"+*job.LogStreamID, nil, 404)
	request("GET", "/v1/policy-reports/"+report.ID, nil, 404)
	require.NoError(t, s.deps.DB.Unscoped().Model(ic).Update("org_id", org.ID).Error)
	request("GET", "/v1/log-streams/"+*job.LogStreamID, nil, 200)
	require.NoError(t, s.deps.DB.Delete(historyReader).Error)
	request("GET", "/v1/log-streams/"+*job.LogStreamID, nil, 404)
	grant(permissions.KindInstall, install.ID, permissions.LogStreamRead)
	request("GET", "/v1/log-streams/"+*job.LogStreamID, nil, 200)
	require.NoError(t, s.deps.DB.Unscoped().Delete(deploy).Error)
	request("GET", "/v1/log-streams/"+*job.LogStreamID, nil, 404)
	grant(permissions.KindOrg, org.ID, permissions.LogStreamRead, permissions.QueueGraphRead)
	request("GET", "/v1/log-streams/"+*job.LogStreamID, nil, 200)
	stream := app.LogStream{ID: *job.LogStreamID}
	require.NoError(t, s.deps.DB.Delete(&stream).Error)
	request("GET", "/v1/log-streams/"+*job.LogStreamID, nil, 404)
	request("GET", "/v1/queues/"+queue.ID+"/signals/"+signal.ID+"/graph", nil, 200)
	grant(permissions.KindApp, a.ID, permissions.PolicyAnalyticsRead, permissions.AppBundleRead)
	otherApp := s.deps.Seeder.CreateApp(ctx, t)
	for _, event := range []app.PolicyReportEvent{
		{OrgID: org.ID, AppID: a.ID, ReportID: report.ID, PolicyID: "acme", Outcome: "deny", EvaluatedAt: time.Now().Add(-time.Minute)},
		{OrgID: org.ID, AppID: otherApp.ID, ReportID: siblingReport.ID, PolicyID: "acme", Outcome: "pass", EvaluatedAt: time.Now().Add(-time.Minute)},
		{OrgID: foreignOrg.ID, AppID: a.ID, ReportID: siblingReport.ID, PolicyID: "acme", Outcome: "pass", EvaluatedAt: time.Now().Add(-time.Minute)},
	} {
		require.NoError(t, s.deps.CHDB.Create(&event).Error)
	}
	rr = request("GET", "/v1/apps/"+a.Name+"/policy-analytics/summary", nil, 200)
	var summary map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &summary))
	require.Equal(t, float64(1), summary["total_evaluations"])
	require.Equal(t, float64(1), summary["total_denies"])
	org.Features[string(app.OrgFeatureAppBundleExport)] = true
	require.NoError(t, s.deps.DB.Model(org).Update("features", org.Features).Error)
	now := time.Now()
	digest := "sha256:" + strings.Repeat("a", 64)
	bundle := app.AppBundle{AppID: a.ID, AppConfigID: config.ID, TargetPlatform: "linux/amd64", SchemaVersion: 1,
		Status: app.AppBundleStatusActive, ManifestDigest: digest, OCIRootDigest: digest, OCIIndexDigest: digest,
		TransportChecksum: digest, StorageProvider: "aws_s3", StorageBucket: "acme-bundles", StorageRegion: "us-east-1",
		StorageRef: "acme/archive", StorageVersion: "acme-version", VerifiedAt: &now}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&bundle).Error)
	bundlePath := "/v1/apps/" + a.Name + "/bundles/" + bundle.ID
	request("GET", bundlePath, nil, 200)
	request("POST", bundlePath+"/download-grants", nil, 404)
	grant(permissions.KindApp, a.ID, permissions.AppBundleDownload)
	rr = request("POST", bundlePath+"/download-grants", nil, 200)
	require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
	require.Contains(t, rr.Body.String(), "versionId=acme-version")
	grant(permissions.KindApp, otherApp.ID, permissions.AppBundleRead, permissions.AppBundleDownload)
	request("POST", "/v1/apps/"+otherApp.ID+"/bundles/"+bundle.ID+"/download-grants", nil, 404)

	branch := app.AppBranch{AppID: a.ID, Name: "acme-branch"}
	notebook := app.Notebook{InstallID: install.ID, Name: "acme-notebook"}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&branch).Error)
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&notebook).Error)
	for ownerType, tc := range map[string]struct {
		id    string
		owner any
	}{
		"components":   {cc.ComponentID, &app.Component{ID: cc.ComponentID}},
		"app_branches": {branch.ID, &branch},
		"notebooks":    {notebook.ID, &notebook},
	} {
		q := app.Queue{OrgID: &org.ID, OwnerType: ownerType, OwnerID: tc.id, Name: "acme-history", MaxInFlight: 1, MaxDepth: 10}
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(&q).Error)
		request("GET", "/v1/queues/"+q.ID, nil, 404)
		binding := grant(permissions.KindApp, a.ID, permissions.QueueInspect)
		request("GET", "/v1/queues/"+q.ID, nil, 200)
		require.NoError(t, s.deps.DB.Delete(tc.owner).Error)
		request("GET", "/v1/queues/"+q.ID, nil, 200)
		rr := request("GET", "/v1/queues?owner_id="+tc.id+"&owner_type="+ownerType, nil, 200)
		var rows []app.Queue
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &rows))
		var ids []string
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		require.Contains(t, ids, q.ID)
		require.NoError(t, s.deps.DB.Delete(binding).Error)
	}
}
