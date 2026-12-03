package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	nuonctlservice "github.com/nuonco/nuon/services/ctl-api/internal/app/nuonctl-mcp/service"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	controlmetrics "github.com/nuonco/nuon/services/ctl-api/internal/pkg/metrics"
)

type identityBearerTransport struct{ token, org string }

func (tr identityBearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+tr.token)
	req.Header.Set("X-Nuon-Org-ID", tr.org)
	return http.DefaultTransport.RoundTrip(req)
}

func identitySession(t *testing.T, endpoint, token, org string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "acme-test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: endpoint, HTTPClient: &http.Client{Transport: identityBearerTransport{token, org}},
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { session.Close() })
	return session
}

func identityCall(t *testing.T, session *mcp.ClientSession, tool string, args map[string]any) map[string]any {
	t.Helper()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	require.NoError(t, err)
	require.False(t, result.IsError, "%+v", result.Content)
	require.Len(t, result.Content, 1)
	text, ok := result.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	var out map[string]any
	require.NoError(t, json.Unmarshal([]byte(text.Text), &out))
	return out
}

func (s *MCPTestSuite) TestNativeIdentityTools() {
	for name, employee := range map[string]bool{"public": false, "employee": true} {
		s.Run(name, func() {
			t := s.T()
			ctx, acct := s.deps.Seeder.EnsureAccount(context.Background(), t)
			require.NoError(t, s.deps.DB.Model(acct).Updates(app.Account{Email: acct.ID + "@nuon.co", AccountType: app.AccountTypeAuth}).Error)
			ctx, first := s.deps.Seeder.EnsureOrg(ctx, t)
			secondCtx, second := s.deps.Seeder.EnsureOrg(ctx, t)
			_, legacy := s.deps.Seeder.EnsureOrg(ctx, t)
			firstName, secondName := "Zeta-"+acct.ID, "Alpha-"+acct.ID
			require.NoError(t, s.deps.DB.Model(first).Update("name", firstName).Error)
			require.NoError(t, s.deps.DB.Model(second).Update("name", secondName).Error)
			require.NoError(t, s.deps.DB.Model(legacy).Update("name", "Beta-"+acct.ID).Error)
			var bindings []app.RoleBinding
			var resources []*app.App
			for i, org := range []*app.Org{first, second} {
				seedCtx := ctx
				if i == 1 {
					seedCtx = secondCtx
				}
				resource := s.deps.Seeder.CreateApp(seedCtx, t)
				resources = append(resources, resource)
				require.NoError(t, s.deps.Authz.EnsureStandardRoles(seedCtx, org.ID))
				role, err := s.deps.Authz.StandardRole(seedCtx, org.ID, roles.AppReader)
				require.NoError(t, err)
				binding := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: acct.ID,
					RoleID: role.ID, ScopeKind: permissions.KindApp, ScopeID: resource.ID, Source: app.BindingSourceCustomer}
				require.NoError(t, s.deps.DB.WithContext(seedCtx).Create(&binding).Error)
				bindings = append(bindings, binding)
			}
			legacyRole := app.Role{OrgID: generics.NewNullString(legacy.ID), RoleType: app.RoleTypeOrgAdmin}
			require.NoError(t, s.deps.DB.WithContext(ctx).Create(&legacyRole).Error)
			require.NoError(t, s.deps.DB.WithContext(ctx).Create(&app.AccountRole{OrgID: generics.NewNullString(legacy.ID), AccountID: acct.ID, RoleID: legacyRole.ID}).Error)
			token := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
			require.NoError(t, s.deps.DB.Model(token).Updates(app.Token{TokenType: app.TokenTypeOAuth, Role: string(app.RoleTypeOrgReadOnly)}).Error)
			metrics, err := controlmetrics.NewHTTPMetrics(noop.NewMeterProvider())
			require.NoError(t, err)
			lc := fxtest.NewLifecycle(t)
			var server *Server
			if employee {
				server = NewNuonctl(NuonctlParams{LC: lc, DB: s.deps.DB, AcctClient: s.deps.Account, AuthzClient: s.deps.Authz,
					L: zap.NewNop(), Cfg: s.deps.Cfg, MW: s.deps.MW, HTTPMetrics: metrics, Services: []api.MCPService{nuonctlservice.New()}})
			} else {
				server = New(Params{LC: lc, DB: s.deps.DB, AcctClient: s.deps.Account, AuthzClient: s.deps.Authz,
					L: zap.NewNop(), Cfg: s.deps.Cfg, MW: s.deps.MW, HTTPMetrics: metrics, Services: []api.Service{s.deps.Orgs}})
			}
			ts := httptest.NewServer(server.httpServer.Handler)
			t.Cleanup(ts.Close)
			session := identitySession(t, ts.URL, token.Token, first.ID)
			tools, err := session.ListTools(t.Context(), nil)
			require.NoError(t, err)
			var names []string
			for _, tool := range tools.Tools {
				names = append(names, tool.Name)
			}
			if employee {
				require.ElementsMatch(t, []string{"whoami", "list_skills", "load_skill"}, names)
			} else {
				require.ElementsMatch(t, []string{"whoami", "list_orgs", "list_skills", "load_skill"}, names)
			}
			who := identityCall(t, session, "whoami", nil)
			require.Equal(t, acct.ID, who["account"].(map[string]any)["id"])
			require.Equal(t, map[string]any{"id": first.ID, "name": firstName}, who["current_org"])
			if employee {
				require.ElementsMatch(t, []any{map[string]any{"id": first.ID, "name": firstName}, map[string]any{"id": second.ID, "name": secondName}}, who["orgs"])
			} else {
				require.Equal(t, float64(2), who["org_count"])
				for label, tc := range map[string]struct {
					args map[string]any
					ids  []string
					more bool
					next int
				}{
					"first page":                 {map[string]any{"limit": 1}, []string{second.ID}, true, 1},
					"second page":                {map[string]any{"limit": 1, "offset": 1}, []string{first.ID}, false, 0},
					"filtered page":              {map[string]any{"limit": 1, "query": " zEt "}, []string{first.ID}, false, 0},
					"legacy membership excluded": {map[string]any{"query": legacy.ID}, []string{}, false, 0},
					"past end":                   {map[string]any{"offset": 2}, []string{}, false, 0},
				} {
					s.Run(label, func() {
						out := identityCall(s.T(), session, "list_orgs", tc.args)
						ids := []string{}
						for _, org := range out["orgs"].([]any) {
							ids = append(ids, org.(map[string]any)["id"].(string))
						}
						require.Equal(s.T(), tc.ids, ids)
						require.Equal(s.T(), tc.more, out["has_more"])
						if tc.more {
							require.Equal(s.T(), float64(tc.next), out["next_offset"])
						}
					})
				}
			}
			for _, header := range []string{"", legacy.ID} {
				unselected := identitySession(t, ts.URL, token.Token, header)
				require.Nil(t, identityCall(t, unselected, "whoami", nil)["current_org"])
			}
			require.NoError(t, s.deps.DB.Delete(resources[1]).Error)
			require.NoError(t, s.deps.DB.Delete(&bindings[0]).Error)
			who = identityCall(t, session, "whoami", nil)
			require.Nil(t, who["current_org"])
			if employee {
				require.Empty(t, who["orgs"])
			} else {
				require.Equal(t, float64(0), who["org_count"])
				require.Empty(t, identityCall(t, session, "list_orgs", nil)["orgs"])
			}
			var retained app.RoleBinding
			require.NoError(t, s.deps.DB.Where(app.RoleBinding{ID: bindings[1].ID}).Take(&retained).Error)
			listed, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_skills"})
			require.NoError(t, err)
			require.False(t, listed.IsError)
			require.Len(t, listed.Content, 1)
			require.Contains(t, listed.Content[0].(*mcp.TextContent).Text, "write-readme")
			loaded, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "load_skill", Arguments: map[string]any{"domain": "apps", "name": "write-readme"}})
			require.NoError(t, err)
			require.False(t, loaded.IsError)
			require.Len(t, loaded.Content, 1)
			require.Contains(t, loaded.Content[0].(*mcp.TextContent).Text, "Defensive rendering")
			resource, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "skill:///apps/write-readme.md"})
			require.NoError(t, err)
			require.Len(t, resource.Contents, 1)
			require.Equal(t, loaded.Content[0].(*mcp.TextContent).Text, resource.Contents[0].Text)
		})
	}
}
