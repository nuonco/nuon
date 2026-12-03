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
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	controlmetrics "github.com/nuonco/nuon/services/ctl-api/internal/pkg/metrics"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
	signaldb "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/taskqueue"
)

func (s *MCPTestSuite) TestNativeInstallTools() {
	t := s.T()
	ctx, acct := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	a := s.deps.Seeder.CreateApp(ctx, t)
	config := s.deps.Seeder.CreateAppConfig(ctx, t, a.ID)
	install := s.deps.Seeder.CreateInstall(ctx, t, a)
	hidden := s.deps.Seeder.CreateInstall(ctx, t, a)
	component := config.ComponentConfigConnections[0]
	build := s.deps.Seeder.CreateComponentBuild(ctx, t, component.ID)
	installed := s.deps.Seeder.CreateInstallComponent(ctx, t, install.ID, component.ComponentID)
	hiddenComponent := s.deps.Seeder.CreateInstallComponent(ctx, t, hidden.ID, component.ComponentID)
	deploy := s.deps.Seeder.CreateInstallDeploy(ctx, t, installed.ID, build.ID)
	hiddenDeploy := s.deps.Seeder.CreateInstallDeploy(ctx, t, hiddenComponent.ID, build.ID)
	require.NoError(t, s.deps.DB.Model(&app.Install{}).Where(app.Install{ID: install.ID}).Update("name", "z-visible").Error)
	require.NoError(t, s.deps.DB.Model(&app.Install{}).Where(app.Install{ID: hidden.ID}).Update("name", install.ID).Error)
	var inputConfig app.AppInputConfig
	require.NoError(t, s.deps.DB.Where(app.AppInputConfig{AppConfigID: install.AppConfigID}).First(&inputConfig).Error)
	region := "us-west-2"
	s.deps.Seeder.CreateInstallInputs(ctx, t, install.ID, inputConfig.ID, map[string]*string{"region": &region})
	specs, ok := queuenames.Specs(queuenames.OwnerInstalls)
	require.True(t, ok)
	for _, spec := range specs {
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.Queue{
			OrgID: &org.ID, OwnerID: install.ID, OwnerType: queuenames.OwnerInstalls,
			Name: spec.Name, MaxInFlight: spec.MaxInFlight, MaxDepth: spec.MaxDepth,
			Workflow: signaldb.WorkflowRef{Namespace: "installs", IDTemplate: "queue-%s", TaskQueue: taskqueue.For("installs", spec.Name)},
		}).Error)
	}
	bind := func(roleID string) *app.RoleBinding {
		binding := &app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: acct.ID,
			RoleID: roleID, ScopeKind: permissions.KindInstall, ScopeID: install.ID, Source: app.BindingSourceCustomer}
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(binding).Error)
		return binding
	}
	grant := func(operation permissions.OperationID) *app.RoleBinding {
		role := app.RoleDefinition{OrgID: org.ID, Title: "Acme install operator", Permissions: []permissions.PermissionRef{operation.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindInstall}}
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(&role).Error)
		return bind(role.ID)
	}
	require.NoError(t, s.deps.Authz.EnsureStandardRoles(ctx, org.ID))
	readerRole, err := s.deps.Authz.StandardRole(ctx, org.ID, roles.InstallReader)
	require.NoError(t, err)
	reader := bind(readerRole.ID)
	token := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
	require.NoError(t, s.deps.DB.Model(token).Updates(app.Token{TokenType: app.TokenTypeOAuth, Role: string(app.RoleTypeOrgAdmin)}).Error)
	metrics, err := controlmetrics.NewHTTPMetrics(noop.NewMeterProvider())
	require.NoError(t, err)
	server := New(Params{LC: fxtest.NewLifecycle(t), DB: s.deps.DB, AcctClient: s.deps.Account, AuthzClient: s.deps.Authz,
		L: zap.NewNop(), Cfg: s.deps.Cfg, MW: s.deps.MW, HTTPMetrics: metrics, Services: []api.Service{s.deps.Installs}})
	ts := httptest.NewServer(server.httpServer.Handler)
	defer ts.Close()
	session := identitySession(t, ts.URL, token.Token, org.ID)
	denied := func(session *mcp.ClientSession, tool string, args map[string]any) {
		t.Helper()
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
		require.NoError(t, err)
		require.True(t, result.IsError, "%+v", result.Content)
	}
	for name, ref := range map[string]string{"ID wins over another install's name": install.ID, "unique alias": "z-visible"} {
		s.Run(name, func() {
			out := identityCall(s.T(), session, "get_install", map[string]any{"install": ref})
			require.Equal(s.T(), install.ID, out["id"])
		})
	}
	denied(session, "get_deploy", map[string]any{"deploy_id": hiddenDeploy.ID})
	deployment := identityCall(t, session, "get_deploy", map[string]any{"deploy_id": deploy.ID})
	require.Equal(t, deploy.ID, deployment["id"])
	page := identityCall(t, session, "list_installs", map[string]any{"limit": 1})
	require.False(t, page["has_more"].(bool))
	items := page["installs"].([]any)
	require.Len(t, items, 1)
	require.Equal(t, install.ID, items[0].(map[string]any)["id"])
	page = identityCall(t, session, "list_installs", map[string]any{"limit": 1, "offset": 1})
	require.Empty(t, page["installs"])
	for name, tc := range map[string]struct {
		tool string
		args map[string]any
	}{
		"sibling":   {"get_install", map[string]any{"install": hidden.ID}},
		"configure": {"update_install_inputs", map[string]any{"install": install.ID, "inputs": map[string]string{"region": "us-east-1"}, "inputs_only": true}},
		"execute":   {"reprovision_install", map[string]any{"install": install.ID, "plan_only": true}},
	} {
		s.Run(name, func() { denied(session, tc.tool, tc.args) })
	}
	otherApp := s.deps.Seeder.CreateApp(ctx, t)
	s.deps.Seeder.CreateAppConfig(ctx, t, otherApp.ID)
	duplicate := s.deps.Seeder.CreateInstall(ctx, t, otherApp)
	require.NoError(t, s.deps.DB.Model(&app.Install{}).Where(app.Install{ID: duplicate.ID}).Update("name", "z-visible").Error)
	denied(session, "get_install", map[string]any{"install": "z-visible"})
	require.NoError(t, s.deps.DB.Delete(duplicate).Error)
	identityCall(t, session, "get_install", map[string]any{"install": "z-visible"})

	configure := grant(permissions.InstallConfigure)
	inputs := map[string]any{"install": "z-visible", "inputs": map[string]string{"region": "us-east-1"}, "inputs_only": true}
	out := identityCall(t, session, "update_install_inputs", inputs)
	var stored app.InstallInputs
	require.NoError(t, s.deps.DB.Where(app.InstallInputs{ID: out["inputs_id"].(string)}).First(&stored).Error)
	require.Equal(t, install.ID, stored.InstallID)
	require.Equal(t, "us-east-1", *stored.Values["region"])
	executeArgs := map[string]any{"install": "z-visible", "plan_only": true}
	denied(session, "reprovision_install", executeArgs)
	require.NoError(t, s.deps.DB.Delete(configure).Error)
	grant(permissions.InstallExecute)
	denied(session, "update_install_inputs", inputs)
	out = identityCall(t, session, "reprovision_install", executeArgs)
	var workflow app.Workflow
	require.NoError(t, s.deps.DB.Where(app.Workflow{ID: out["workflow_id"].(string)}).First(&workflow).Error)
	require.Equal(t, install.ID, workflow.OwnerID)
	require.Equal(t, app.WorkflowTypeReprovision, workflow.Type)
	require.True(t, workflow.PlanOnly)
	readOnly := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
	require.NoError(t, s.deps.DB.Model(readOnly).Updates(app.Token{TokenType: app.TokenTypeOAuth, Role: string(app.RoleTypeOrgReadOnly)}).Error)
	readSession := identitySession(t, ts.URL, readOnly.Token, org.ID)
	identityCall(t, readSession, "get_install", map[string]any{"install": install.ID})
	denied(readSession, "reprovision_install", executeArgs)
	require.NoError(t, s.deps.DB.Delete(reader).Error)
	denied(session, "get_install", map[string]any{"install": install.ID})
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount,
		PrincipalID: acct.ID, RoleID: readerRole.ID, ScopeKind: permissions.KindApp, ScopeID: a.ID, Source: app.BindingSourceCustomer}).Error)
	require.NoError(t, s.deps.DB.Delete(install).Error)
	denied(session, "get_deploy", map[string]any{"deploy_id": deploy.ID})
	orgReader, err := s.deps.Authz.StandardRole(ctx, org.ID, roles.OrgReader)
	require.NoError(t, err)
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount,
		PrincipalID: acct.ID, RoleID: orgReader.ID, ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}).Error)
	identityCall(t, session, "get_deploy", map[string]any{"deploy_id": deploy.ID})
	require.NoError(t, s.deps.DB.Delete(installed).Error)
	identityCall(t, session, "get_deploy", map[string]any{"deploy_id": deploy.ID})
}
