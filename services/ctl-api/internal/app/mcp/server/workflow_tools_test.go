package server

import (
	"context"
	"net/http/httptest"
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
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

func (s *MCPTestSuite) TestNativeWorkflowTools() {
	t := s.T()
	ctx, acct := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	a := s.deps.Seeder.CreateApp(ctx, t)
	s.deps.Seeder.CreateAppConfig(ctx, t, a.ID)
	install := s.deps.Seeder.CreateInstall(ctx, t, a)
	sibling := s.deps.Seeder.CreateInstall(ctx, t, a)
	workflow := s.deps.Seeder.CreateWorkflow(ctx, t, install.ID, app.WorkflowTypeManualDeploy)
	hidden := s.deps.Seeder.CreateWorkflow(ctx, t, sibling.ID, app.WorkflowTypeManualDeploy)
	step := s.deps.Seeder.CreateWorkflowStep(ctx, t, workflow.ID, testseed.WithStepStatus(app.NewCompositeStatus(ctx, app.AwaitingApproval)),
		func(step *app.WorkflowStep) { step.ExecutionType = app.WorkflowStepExecutionTypeApproval })
	approval := s.deps.Seeder.CreateWorkflowStepApproval(ctx, t, step.ID, app.TerraformPlanApprovalType, "")
	hiddenStep := s.deps.Seeder.CreateWorkflowStep(ctx, t, hidden.ID)
	hiddenApproval := s.deps.Seeder.CreateWorkflowStepApproval(ctx, t, hiddenStep.ID, app.TerraformPlanApprovalType, "")
	grant := func(ops ...permissions.OperationID) {
		refs := make([]permissions.PermissionRef, len(ops))
		for i, op := range ops {
			refs[i] = op.Ref()
		}
		role := app.RoleDefinition{OrgID: org.ID, Title: "Acme workflow operator", Permissions: refs, Scopes: []permissions.ResourceKind{permissions.KindInstall}}
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(&role).Error)
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount,
			PrincipalID: acct.ID, RoleID: role.ID, ScopeKind: permissions.KindInstall, ScopeID: install.ID, Source: app.BindingSourceCustomer}).Error)
	}
	grant(permissions.WorkflowInspect)
	token := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
	require.NoError(t, s.deps.DB.Model(token).Updates(map[string]any{"token_type": app.TokenTypeOAuth, "role": string(app.RoleTypeOrgAdmin)}).Error)
	metrics, err := controlmetrics.NewHTTPMetrics(noop.NewMeterProvider())
	require.NoError(t, err)
	server := New(Params{LC: fxtest.NewLifecycle(t), DB: s.deps.DB, AcctClient: s.deps.Account, AuthzClient: s.deps.Authz,
		L: zap.NewNop(), Cfg: s.deps.Cfg, MW: s.deps.MW, HTTPMetrics: metrics, Services: []api.Service{s.deps.Installs}})
	ts := httptest.NewServer(server.httpServer.Handler)
	defer ts.Close()
	session := identitySession(t, ts.URL, token.Token, org.ID)
	call := func(tool string, args map[string]any, denied bool) string {
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
		require.NoError(t, err)
		require.Len(t, result.Content, 1)
		body := result.Content[0].(*mcp.TextContent).Text
		require.Equal(t, denied, result.IsError, body)
		return body
	}
	for name, tc := range map[string]struct {
		tool               string
		args               map[string]any
		denied             bool
		contains, excludes string
	}{
		"workflow":                    {"get_workflow", map[string]any{"workflow_id": workflow.ID}, false, workflow.ID, hidden.ID},
		"watch":                       {"watch_workflow", map[string]any{"workflow_id": workflow.ID}, false, workflow.ID, hidden.ID},
		"step":                        {"get_workflow_step", map[string]any{"step_id": step.ID}, false, step.ID, hiddenStep.ID},
		"sibling":                     {"get_workflow", map[string]any{"workflow_id": hidden.ID}, true, "", ""},
		"sibling step":                {"get_workflow_step", map[string]any{"step_id": hiddenStep.ID}, true, "", ""},
		"sibling plan":                {"get_approval_plan_diff", map[string]any{"approval_id": hiddenApproval.ID}, true, "", ""},
		"list":                        {"list_workflows", map[string]any{"install_id": install.ID}, false, workflow.ID, hidden.ID},
		"pending page":                {"get_pending_approvals", map[string]any{"limit": 1}, false, approval.ID, hiddenApproval.ID},
		"pending next page":           {"get_pending_approvals", map[string]any{"limit": 1, "offset": 1}, false, "", approval.ID},
		"approve needs execution":     {"approve_step", map[string]any{"approval_id": approval.ID}, true, "", ""},
		"reject needs execution":      {"reject_step", map[string]any{"approval_id": approval.ID}, true, "", ""},
		"approve all needs execution": {"approve_all", map[string]any{"workflow_id": workflow.ID}, true, "", ""},
		"retry needs execution":       {"retry_step", map[string]any{"workflow_id": workflow.ID, "step_id": step.ID}, true, "", ""},
		"skip needs execution":        {"skip_step", map[string]any{"workflow_id": workflow.ID, "step_id": step.ID}, true, "", ""},
		"mismatched step":             {"retry_step", map[string]any{"workflow_id": workflow.ID, "step_id": hiddenStep.ID}, true, "", ""},
	} {
		s.Run(name, func() {
			body := call(tc.tool, tc.args, tc.denied)
			if tc.contains != "" {
				require.Contains(s.T(), body, tc.contains)
			}
			if tc.excludes != "" {
				require.NotContains(s.T(), body, tc.excludes)
			}
		})
	}
	var responses int64
	require.NoError(t, s.deps.DB.Model(&app.WorkflowStepApprovalResponse{}).Where(app.WorkflowStepApprovalResponse{InstallWorkflowStepApprovalID: approval.ID}).Count(&responses).Error)
	require.Zero(t, responses)
	grant(permissions.InstallExecute)
	call("approve_all", map[string]any{"workflow_id": workflow.ID}, false)
	var after app.Workflow
	require.NoError(t, s.deps.DB.First(&after, "id = ?", workflow.ID).Error)
	require.Equal(t, app.InstallApprovalOptionApproveAll, after.ApprovalOption)
	call("cancel_workflow", map[string]any{"workflow_id": workflow.ID}, false)
	require.NoError(t, s.deps.DB.First(&after, "id = ?", workflow.ID).Error)
	require.Equal(t, app.StatusCancelled, after.Status.Status)
	call("cancel_workflow", map[string]any{"workflow_id": hidden.ID}, true)
}
