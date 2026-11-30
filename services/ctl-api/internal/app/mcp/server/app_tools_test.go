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
)

func (s *MCPTestSuite) TestNativeAppAndComponentTools() {
	t := s.T()
	ctx, acct := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	a := s.deps.Seeder.CreateApp(ctx, t)
	sibling := s.deps.Seeder.CreateApp(ctx, t)
	if sibling.ID > a.ID {
		a, sibling = sibling, a
	}
	require.NoError(t, s.deps.DB.Model(sibling).Update("name", a.ID).Error)
	config := s.deps.Seeder.CreateBareAppConfig(ctx, t, a.ID)
	cmp := s.deps.Seeder.CreateComponent(ctx, t, a.ID, app.ComponentTypeHelmChart)
	siblingCmp := s.deps.Seeder.CreateComponent(ctx, t, sibling.ID, app.ComponentTypeHelmChart)
	// Same-named and ID-named components in the sibling app sort before cmp, so an
	// org-wide lookup by lowest ID would pick them instead of the visible one.
	lowID := func(c *app.Component, prefix string) string {
		id := prefix + c.ID[len(prefix):]
		require.Less(t, id, cmp.ID)
		require.NoError(t, s.deps.DB.Model(&app.Component{}).Where(app.Component{ID: c.ID}).Update("id", id).Error)
		return id
	}
	require.NoError(t, s.deps.DB.Model(siblingCmp).Update("name", cmp.Name).Error)
	siblingCmp.ID = lowID(siblingCmp, "cmp000")
	shadowCmp := s.deps.Seeder.CreateComponent(ctx, t, sibling.ID, app.ComponentTypeHelmChart)
	require.NoError(t, s.deps.DB.Model(shadowCmp).Update("name", cmp.ID).Error)
	lowID(shadowCmp, "cmp001")
	connection := s.deps.Seeder.CreateHelmComponentConfigConnection(ctx, t, cmp.ID, config.ID)
	build := s.deps.Seeder.CreateComponentBuild(ctx, t, connection.ID)
	hiddenBuild := s.deps.Seeder.CreateComponentBuild(ctx, t, connection.ID)
	for _, grant := range []struct {
		kind permissions.ResourceKind
		id   string
		op   permissions.OperationID
	}{
		{permissions.KindApp, a.ID, permissions.AppInspect},
		{permissions.KindComponent, cmp.ID, permissions.ComponentInspect},
		{permissions.KindComponentBuild, build.ID, permissions.ComponentBuildInspect},
		{permissions.KindApp, sibling.ID, permissions.AppConfigRead},
	} {
		role := app.RoleDefinition{OrgID: org.ID, Title: "Acme reader", Permissions: []permissions.PermissionRef{grant.op.Ref()}, Scopes: []permissions.ResourceKind{grant.kind}}
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(&role).Error)
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount,
			PrincipalID: acct.ID, RoleID: role.ID, ScopeKind: grant.kind, ScopeID: grant.id, Source: app.BindingSourceCustomer}).Error)
	}
	token := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
	require.NoError(t, s.deps.DB.Model(token).Updates(map[string]any{"token_type": app.TokenTypeOAuth, "role": string(app.RoleTypeOrgAdmin)}).Error)
	metrics, err := controlmetrics.NewHTTPMetrics(noop.NewMeterProvider())
	require.NoError(t, err)
	server := New(Params{LC: fxtest.NewLifecycle(t), DB: s.deps.DB, AcctClient: s.deps.Account, AuthzClient: s.deps.Authz,
		L: zap.NewNop(), Cfg: s.deps.Cfg, MW: s.deps.MW, HTTPMetrics: metrics, Services: []api.Service{s.deps.Apps, s.deps.Components}})
	ts := httptest.NewServer(server.httpServer.Handler)
	defer ts.Close()
	session := identitySession(t, ts.URL, token.Token, org.ID)
	for name, tc := range map[string]struct {
		tool               string
		args               map[string]any
		denied             bool
		contains, excludes string
	}{
		"app alias":                {"get_app", map[string]any{"app": a.Name}, false, a.ID, sibling.ID},
		"sibling app":              {"get_app", map[string]any{"app": sibling.ID}, true, "", ""},
		"app page":                 {"list_apps", map[string]any{"limit": 1}, false, a.ID, sibling.ID},
		"app next page":            {"list_apps", map[string]any{"limit": 1, "offset": 1}, false, "", a.ID},
		"component alias":          {"get_component", map[string]any{"component": cmp.Name}, false, cmp.ID, siblingCmp.ID},
		"component ID over name":   {"get_component", map[string]any{"component": cmp.ID}, false, cmp.ID, siblingCmp.ID},
		"sibling component":        {"get_component", map[string]any{"component": siblingCmp.ID}, true, "", ""},
		"components":               {"list_components", map[string]any{}, false, cmp.ID, siblingCmp.ID},
		"build":                    {"get_build", map[string]any{"build_id": build.ID}, false, build.ID, hiddenBuild.ID},
		"hidden build":             {"get_build", map[string]any{"build_id": hiddenBuild.ID}, true, "", ""},
		"build list":               {"list_builds", map[string]any{"component_id": cmp.ID}, false, build.ID, hiddenBuild.ID},
		"hidden component builds":  {"list_builds", map[string]any{"component_id": siblingCmp.ID}, true, "", ""},
		"preview needs automation": {"preview_app_branch", map[string]any{"app": a.ID, "branch": "release", "git_ref": "main", "mode": "build-only"}, true, "", ""},
	} {
		s.Run(name, func() {
			result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: tc.args})
			require.NoError(s.T(), err)
			require.Len(s.T(), result.Content, 1)
			body := result.Content[0].(*mcp.TextContent).Text
			require.Equal(s.T(), tc.denied, result.IsError, body)
			if tc.contains != "" {
				require.Contains(s.T(), body, tc.contains)
			}
			if tc.excludes != "" {
				require.NotContains(s.T(), body, tc.excludes)
			}
		})
	}
	role := app.RoleDefinition{OrgID: org.ID, Title: "Acme reader", Permissions: []permissions.PermissionRef{permissions.ComponentInspect.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindComponent}}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&role).Error)
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount,
		PrincipalID: acct.ID, RoleID: role.ID, ScopeKind: permissions.KindComponent, ScopeID: siblingCmp.ID, Source: app.BindingSourceCustomer}).Error)
	ambiguous, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_component", Arguments: map[string]any{"component": cmp.Name}})
	require.NoError(t, err)
	require.True(t, ambiguous.IsError)
	require.Contains(t, ambiguous.Content[0].(*mcp.TextContent).Text, "different apps")
	require.NoError(t, s.deps.DB.WithContext(ctx).Delete(a).Error)
	for _, tool := range []string{"list_apps", "list_components", "list_builds"} {
		args := map[string]any{}
		if tool == "list_builds" {
			args["component_id"] = cmp.ID
		}
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
		require.NoError(t, err)
		require.Len(t, result.Content, 1)
		body := result.Content[0].(*mcp.TextContent).Text
		// Builds of a component whose app is gone are not found, as on HTTP.
		require.Equal(t, tool == "list_builds", result.IsError, body)
		require.NotContains(t, body, cmp.ID)
		require.NotContains(t, body, build.ID)
	}
	var count int64
	require.NoError(t, s.deps.DB.Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalID: acct.ID}).Count(&count).Error)
	require.EqualValues(t, 5, count)
}
