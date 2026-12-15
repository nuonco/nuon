package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/public"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/runnerguard"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	guard "github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
	controlmetrics "github.com/nuonco/nuon/services/ctl-api/internal/pkg/metrics"
	signaldb "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/db"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

type nativeProbe struct {
	stubMCPService
	db         *gorm.DB
	undeclared atomic.Int32
}

type nativeProbeInput struct {
	ID string `json:"id"`
}

func (p *nativeProbe) RegisterMCPTools(server *mcp.Server) {
	guard.MCPIdentityTool(server, api.MCPWriteTool("identity_write", "Identity write", "Update caller identity", false, true),
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return api.MCPJSONResult("updated")
		})
	guard.MCPIdentityTool(server, api.MCPReadTool("identity", "Identity", "Read caller identity"),
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			acct, err := cctx.AccountFromContext(ctx)
			if err != nil {
				return nil, nil, err
			}
			return api.MCPJSONResult(map[string]string{"id": acct.ID})
		})
	guard.MCPTool(server, api.MCPReadTool("inspect", "Inspect", "Inspect one app"),
		guard.MCPResolve(guard.RequirementDescription{Kind: "point", Operations: []permissions.OperationID{permissions.AppInspect}}, func(ctx context.Context, in nativeProbeInput, authority *authz.Authority) (*authz.AccessContext, error) {
			orgID, err := cctx.OrgIDFromContext(ctx)
			if err != nil {
				return nil, err
			}
			a, err := applookup.ByRef(ctx, p.db, orgID, in.ID)
			if err != nil {
				return nil, err
			}
			return authority.Require(authz.Requirement{Operation: permissions.AppInspect, Target: permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
				Scope: permissions.Scope{Kind: permissions.KindApp, OrgID: a.OrgID, ID: a.ID}, AppID: a.ID,
			}}})
		}), func(ctx context.Context, _ *mcp.CallToolRequest, _ nativeProbeInput) (*mcp.CallToolResult, any, error) {
			access, err := guard.MCPAccess(ctx)
			if err != nil {
				return nil, nil, err
			}
			target, err := access.Target(permissions.AppInspect)
			if err != nil {
				return nil, nil, err
			}
			return api.MCPJSONResult(map[string]string{"id": target.ID})
		})
	for _, consumed := range []bool{false, true} {
		name := "unconsumed"
		if consumed {
			name = "list"
		}
		guard.MCPTool(server, api.MCPReadTool(name, "List", "Read scoped apps"),
			guard.MCPResolve(guard.RequirementDescription{Kind: "collection", Operations: []permissions.OperationID{permissions.AppInspect}}, func(ctx context.Context, _ struct{}, authority *authz.Authority) (*authz.AccessContext, error) {
				orgID, _ := cctx.OrgIDFromContext(ctx)
				resources, err := authz.NewResources(p.db.WithContext(ctx).Model(&app.App{}).
					Select("id, org_id, id AS app_id, NULL AS install_id, NULL AS runner_job_id, NULL AS runner_id"), permissions.KindApp, orgID)
				if err != nil {
					return nil, err
				}
				return authority.RequireCollection(permissions.AppInspect, resources)
			}), func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
				if consumed {
					access, err := guard.MCPAccess(ctx)
					if err != nil {
						return nil, nil, err
					}
					selection, err := access.Collection()
					if err != nil {
						return nil, nil, err
					}
					var ids []string
					if err := p.db.WithContext(ctx).Model(&app.App{}).Scopes(selection.Scope(clause.Column{Name: "id"})).Pluck("id", &ids).Error; err != nil {
						return nil, nil, err
					}
					return api.MCPJSONResult(ids)
				}
				return api.MCPJSONResult(map[string]string{"secret": "unfiltered"})
			})
	}
	mcp.AddTool(server, api.MCPReadTool("undeclared", "Undeclared", "An undeclared tool"),
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			p.undeclared.Add(1)
			return api.MCPJSONResult("unfiltered")
		})
}

func (s *MCPTestSuite) TestNativeBearerConstructors() {
	t := s.T()
	ctx, acct := s.deps.Seeder.EnsureAccount(context.Background(), t)
	require.NoError(t, s.deps.DB.Model(acct).Updates(map[string]any{"email": acct.ID + "@nuon.co", "account_type": app.AccountTypeAuth}).Error)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	require.NoError(t, s.deps.Authz.EnsureStandardRoles(ctx, org.ID))
	definition, err := s.deps.Authz.StandardRole(ctx, org.ID, roles.AppReader)
	require.NoError(t, err)
	a := s.deps.Seeder.CreateApp(ctx, t)
	sibling := s.deps.Seeder.CreateApp(ctx, t)
	binding := app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: acct.ID,
		RoleID: definition.ID, ScopeKind: permissions.KindApp, ScopeID: a.ID, Source: app.BindingSourceCustomer}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&binding).Error)
	token := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
	require.NoError(t, s.deps.DB.Model(token).Updates(map[string]any{"token_type": app.TokenTypeOAuth, "role": string(app.RoleTypeOrgAdmin)}).Error)
	static := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
	expired := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(-time.Hour))
	readOnly := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
	require.NoError(t, s.deps.DB.Model(readOnly).Updates(map[string]any{"token_type": app.TokenTypeOAuth, "role": string(app.RoleTypeOrgReadOnly)}).Error)
	_, customer := s.deps.Seeder.EnsureAccount(ctx, t)
	require.NoError(t, s.deps.DB.Model(customer).Updates(map[string]any{"email": customer.ID + "@example.com", "account_type": app.AccountTypeAuth}).Error)
	customerToken := s.deps.Seeder.CreateToken(ctx, t, customer, time.Now().Add(time.Hour))
	require.NoError(t, s.deps.DB.Model(customerToken).Update("token_type", app.TokenTypeOAuth).Error)
	metrics, err := controlmetrics.NewHTTPMetrics(noop.NewMeterProvider())
	require.NoError(t, err)
	for _, employee := range []bool{false, true} {
		s.Run(fmt.Sprintf("employee=%t", employee), func() {
			t := s.T()
			probe := &nativeProbe{db: s.deps.DB}
			lc := fxtest.NewLifecycle(t)
			var server *Server
			if employee {
				server = NewNuonctl(NuonctlParams{LC: lc, DB: s.deps.DB, AcctClient: s.deps.Account, AuthzClient: s.deps.Authz,
					L: zap.NewNop(), Cfg: s.deps.Cfg, MW: s.deps.MW, HTTPMetrics: metrics, Services: []api.MCPService{probe}})
			} else {
				server = New(Params{LC: lc, DB: s.deps.DB, AcctClient: s.deps.Account, AuthzClient: s.deps.Authz,
					L: zap.NewNop(), Cfg: s.deps.Cfg, MW: s.deps.MW, HTTPMetrics: metrics, Services: []api.Service{probe}})
			}
			ts := httptest.NewServer(server.httpServer.Handler)
			defer ts.Close()
			customerStatus := 200
			if employee {
				customerStatus = 403
			}
			for name, tc := range map[string]struct {
				tool, id, org, bearer string
				status                int
				denied                bool
			}{
				"scoped positive":                {"inspect", a.ID, org.ID, token.Token, 200, false},
				"name resolves canonical target": {"inspect", a.Name, org.ID, token.Token, 200, false},
				"sibling denied":                 {"inspect", sibling.ID, org.ID, token.Token, 200, true},
				"missing org denied":             {"inspect", a.ID, "", token.Token, 200, true},
				"unavailable org denied":         {"inspect", a.ID, domains.NewOrgID(), token.Token, 200, true},
				"identity without org":           {"identity", "", "", token.Token, 200, false},
				"missing declaration":            {"undeclared", "", org.ID, token.Token, 200, true},
				"unconsumed collection":          {"unconsumed", "", org.ID, token.Token, 200, true},
				"scoped collection":              {"list", "", org.ID, token.Token, 200, false},
				"read-only read":                 {"inspect", a.ID, org.ID, readOnly.Token, 200, false},
				"read-only write denied":         {"identity_write", "", "", readOnly.Token, 200, true},
				"write credential allowed":       {"identity_write", "", "", token.Token, 200, false},
				"customer eligibility":           {"identity", "", "", customerToken.Token, customerStatus, employee},
				"static token ineligible":        {"identity", "", "", static.Token, 403, true},
				"expired token":                  {"identity", "", "", expired.Token, 401, true},
				"unknown token":                  {"identity", "", "", "unknown", 401, true},
			} {
				s.Run(name, func() {
					t := s.T()
					arguments := "{}"
					if tc.id != "" {
						arguments = fmt.Sprintf(`{"id":%q}`, tc.id)
					}
					body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tc.tool, arguments)
					r, err := http.NewRequestWithContext(ctx, "POST", ts.URL, strings.NewReader(body))
					require.NoError(t, err)
					r.Header.Set("Authorization", "Bearer "+tc.bearer)
					r.Header.Set("X-Nuon-Org-ID", tc.org)
					r.Header.Set("Content-Type", "application/json")
					r.Header.Set("Accept", "application/json, text/event-stream")
					response, err := ts.Client().Do(r)
					require.NoError(t, err)
					defer response.Body.Close()
					data, err := io.ReadAll(response.Body)
					require.NoError(t, err)
					require.Equal(t, tc.status, response.StatusCode, string(data))
					denied := response.StatusCode != 200 || strings.Contains(string(data), `"isError":true`) || strings.Contains(string(data), `"error":`)
					require.Equal(t, tc.denied, denied, string(data))
					require.NotContains(t, string(data), "unfiltered")
					if tc.tool == "inspect" && tc.denied {
						require.Contains(t, string(data), `"isError":true`)
						require.NotContains(t, string(data), tc.id)
						require.NotContains(t, string(data), "suggested_bindings")
						switch tc.org {
						case "":
							require.Contains(t, string(data), "org_context_required")
						case org.ID:
							require.Contains(t, string(data), "resource not found")
						default:
							require.Contains(t, string(data), "org_access_unavailable")
							require.NotContains(t, string(data), tc.org)
						}
					}
					if tc.tool == "unconsumed" {
						require.Contains(t, string(data), "collection authorization was not applied")
					}
					if !tc.denied && tc.tool == "inspect" {
						require.Contains(t, string(data), a.ID)
					}
					if tc.tool == "list" {
						require.Contains(t, string(data), a.ID)
						require.NotContains(t, string(data), sibling.ID)
					}
				})
			}
			require.Zero(t, probe.undeclared.Load())
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			rr := httptest.NewRecorder()
			server.httpServer.Handler.ServeHTTP(rr, httptest.NewRequestWithContext(ctx, "GET", "/readyz", nil))
			require.Equal(t, 503, rr.Code)
		})
	}
}

func (s *MCPTestSuite) TestNativeCutoverReadiness() {
	for name, status := range map[string]migrations.MigrationStatus{
		"missing": "", "in progress": migrations.MigrationStatusInProgress, "failed": migrations.MigrationStatusError, "complete": migrations.MigrationStatusApplied,
	} {
		s.Run(name, func() {
			t := s.T()
			tx := s.deps.DB.Begin()
			require.NoError(t, tx.Error)
			defer tx.Rollback()
			if status != "" {
				require.NoError(t, tx.Where(migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Assign(migrations.MigrationModel{Status: status}).FirstOrCreate(&migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Error)
			} else {
				require.NoError(t, tx.Unscoped().Where(migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Delete(&migrations.MigrationModel{}).Error)
			}
			rr := httptest.NewRecorder()
			server := &Server{db: tx}
			server.readyHandler(rr, httptest.NewRequest("GET", "/readyz", nil))
			require.Equal(t, 200, rr.Code)
			for _, employee := range []bool{false, true} {
				t.Run(fmt.Sprintf("employee=%t", employee), func(t *testing.T) {
					lc := fxtest.NewLifecycle(t)
					cfg := *s.deps.Cfg
					cfg.MCPHTTPPort, cfg.NuonctlMCPHTTPPort = "0", "0"
					if employee {
						NewNuonctl(NuonctlParams{LC: lc, DB: tx, L: zap.NewNop(), Cfg: &cfg, MW: s.deps.MW})
					} else {
						New(Params{LC: lc, DB: tx, L: zap.NewNop(), Cfg: &cfg, MW: s.deps.MW})
					}
					err := lc.Start(context.Background())
					if status == migrations.MigrationStatusApplied {
						require.NoError(t, err)
						require.NoError(t, lc.Stop(context.Background()))
					} else {
						require.ErrorContains(t, err, "native RBAC cutover is not complete")
					}
				})
			}
		})
	}
}

func (s *MCPTestSuite) TestConsumerRouteDeclarations() {
	services := []api.Service{s.deps.Orgs, s.deps.Apps, s.deps.Components, s.deps.Installs,
		s.deps.Actions, s.deps.Runbooks, s.deps.Notebooks, s.deps.Runners, s.deps.Stacks,
		s.deps.Queues, s.deps.Reports, s.deps.Bundles, s.deps.Triggers, s.deps.General}
	for _, listener := range []string{"public", "runner", "stack"} {
		s.Run(listener, func() {
			t := s.T()
			var matched string
			var declared, exception bool
			router := tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB,
				AdditionalMiddlewares: []gin.HandlerFunc{
					public.New(public.Params{L: zap.NewNop(), Cfg: s.deps.Cfg}).Handler(),
					func(ctx *gin.Context) {
						matched, declared, exception = ctx.FullPath(), guard.IsNativeDeclared(ctx), cctx.IsPublic(ctx)
						for _, description := range guard.RouteRequirements(ctx) {
							if description.Kind != "identity" {
								require.NotZero(t, len(description.Operations)+len(description.Conditional), "missing operations for %s", matched)
							}
						}
						ctx.AbortWithStatus(http.StatusNoContent)
					},
				}})
			for _, service := range services {
				switch listener {
				case "public":
					require.NoError(t, service.RegisterPublicRoutes(router))
				case "runner":
					require.NoError(t, service.RegisterRunnerRoutes(router))
				case "stack":
					if service, ok := service.(interface{ RegisterStackRoutes(*gin.Engine) error }); ok {
						require.NoError(t, service.RegisterStackRoutes(router))
					}
				}
			}
			routes := router.Routes()
			require.NotEmpty(t, routes)
			for _, route := range routes {
				segments := strings.Split(route.Path, "/")
				for i, segment := range segments {
					if strings.HasPrefix(segment, ":") || strings.HasPrefix(segment, "*") {
						segments[i] = "acme"
					}
				}
				matched, declared, exception = "", false, false
				rr := httptest.NewRecorder()
				router.ServeHTTP(rr, httptest.NewRequest(route.Method, strings.Join(segments, "/"), nil))
				require.Equal(t, route.Path, matched)
				require.Equal(t, http.StatusNoContent, rr.Code)
				require.True(t, declared || exception, "undeclared %s %s %s", listener, route.Method, route.Path)
			}
			t.Logf("checked %d registered %s routes for native declarations or explicit public exceptions", len(routes), listener)
		})
	}
}

func (s *MCPTestSuite) TestToolPermissionMetadata() {
	t := s.T()
	ctx, acct := s.deps.Seeder.EnsureAccount(context.Background(), t)
	require.NoError(t, s.deps.DB.Model(acct).Update("account_type", app.AccountTypeAuth).Error)
	token := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
	require.NoError(t, s.deps.DB.Model(token).Update("token_type", app.TokenTypeOAuth).Error)
	metrics, err := controlmetrics.NewHTTPMetrics(noop.NewMeterProvider())
	require.NoError(t, err)
	server := New(Params{LC: fxtest.NewLifecycle(t), DB: s.deps.DB, AcctClient: s.deps.Account, AuthzClient: s.deps.Authz,
		L: zap.NewNop(), Cfg: s.deps.Cfg, MW: s.deps.MW, HTTPMetrics: metrics,
		Services: []api.Service{s.deps.Orgs, s.deps.Apps, s.deps.Components, s.deps.Installs, s.deps.Actions, s.deps.Runbooks, s.deps.Runners}})
	ts := httptest.NewServer(server.httpServer.Handler)
	t.Cleanup(ts.Close)
	session := identitySession(t, ts.URL, token.Token, "")
	tools, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	descriptions := map[string]guard.RequirementDescription{}
	for _, tool := range tools.Tools {
		data, err := json.Marshal(tool.Meta[guard.MCPAuthorizationMetadata])
		require.NoError(t, err)
		var entries []guard.RequirementDescription
		require.NoError(t, json.Unmarshal(data, &entries), tool.Name)
		require.Len(t, entries, 1, tool.Name)
		descriptions[tool.Name] = entries[0]
		if entries[0].Kind != "identity" {
			require.NotZero(t, len(entries[0].Operations)+len(entries[0].Conditional), tool.Name)
		}
		for _, conditional := range entries[0].Conditional {
			require.NotEmpty(t, conditional.When, tool.Name)
		}
	}
	for name, tc := range map[string]struct {
		kind                string
		always, conditional []permissions.OperationID
	}{
		"whoami":                 {kind: "identity"},
		"list_installs":          {kind: "collection", always: []permissions.OperationID{permissions.InstallInspect}},
		"run_runbook":            {kind: "point", always: []permissions.OperationID{permissions.InstallExecute}},
		"get_workflow":           {kind: "all", always: []permissions.OperationID{permissions.WorkflowInspect}},
		"cancel_workflow":        {kind: "all", always: []permissions.OperationID{permissions.InstallExecute}},
		"approve_step":           {kind: "dynamic", always: []permissions.OperationID{permissions.InstallExecute}, conditional: []permissions.OperationID{permissions.InstallConfigure, permissions.ActionAdhocExecute, permissions.AppAutomationManage}},
		"get_runbook":            {kind: "dynamic", conditional: []permissions.OperationID{permissions.InstallRunbookInspect, permissions.RunbookInspect}},
		"get_workflow_step_logs": {kind: "dynamic", always: []permissions.OperationID{permissions.WorkflowInspect}, conditional: []permissions.OperationID{permissions.LogStreamRead}},
	} {
		s.Run(name, func() {
			description, ok := descriptions[name]
			require.True(s.T(), ok)
			require.Equal(s.T(), tc.kind, description.Kind)
			require.ElementsMatch(s.T(), tc.always, description.Operations)
			var conditional []permissions.OperationID
			for _, entry := range description.Conditional {
				conditional = append(conditional, entry.Operation)
			}
			require.ElementsMatch(s.T(), tc.conditional, conditional)
		})
	}
	t.Logf("checked permission discovery for %d MCP tools without org membership", len(tools.Tools))
}

func (s *MCPTestSuite) TestTriggerAndAccountAdmission() {
	t := s.T()
	ctx, acct := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	foreignCtx, foreign := s.deps.Seeder.EnsureOrg(ctx, t)
	trigger := app.Trigger{Name: "acme-events", IngressKeyHash: org.ID}
	foreignTrigger := app.Trigger{Name: "acme-foreign", IngressKeyHash: foreign.ID}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&trigger).Error)
	require.NoError(t, s.deps.DB.WithContext(foreignCtx).Create(&foreignTrigger).Error)
	event := app.TriggerEvent{OrgID: org.ID, TriggerID: trigger.ID, ExternalID: "acme-event", EventType: "acme",
		Payload: json.RawMessage(`{"acme":true}`), RawBody: []byte(`{"acme":true}`), RoutingStatus: app.EventRoutingStatusMatched}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&event).Error)
	queue := app.Queue{OrgID: &org.ID, OwnerID: org.ID, OwnerType: "orgs", Name: "org-signals", MaxInFlight: 10, MaxDepth: 50,
		Workflow: signaldb.WorkflowRef{Namespace: "orgs", IDTemplate: "queue-%s", TaskQueue: "api"}}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&queue).Error)
	grant := func(operations ...permissions.OperationID) *app.RoleBinding {
		definition := app.RoleDefinition{OrgID: org.ID, Title: "Acme capability", Scopes: []permissions.ResourceKind{permissions.KindOrg}}
		for _, operation := range operations {
			definition.Permissions = append(definition.Permissions, operation.Ref())
		}
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(&definition).Error)
		binding := &app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: acct.ID, RoleID: definition.ID,
			ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}
		require.NoError(t, s.deps.DB.WithContext(ctx).Create(binding).Error)
		return binding
	}
	reader := grant(permissions.TriggerRead)
	token := s.deps.Seeder.CreateToken(ctx, t, acct, time.Now().Add(time.Hour))
	router := tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(zap.NewNop()).Handler(),
		authmw.New(authmw.Params{L: zap.NewNop(), DB: s.deps.DB, AcctClient: s.deps.Account, AccountsHelpers: s.deps.AccountsHelpers, MW: s.deps.MW}).Handler(),
		orgmw.New(orgmw.Params{DB: s.deps.DB, AuthzClient: s.deps.Authz}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	require.NoError(t, s.deps.Triggers.RegisterPublicRoutes(router))
	require.NoError(t, s.deps.General.RegisterPublicRoutes(router))
	request := func(method, path, orgID, body string, status int) *httptest.ResponseRecorder {
		s.T().Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token.Token)
		req.Header.Set("X-Nuon-Org-ID", orgID)
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(s.T(), status, rr.Code, "%s %s: %s", method, path, rr.Body.String())
		return rr
	}
	request("GET", "/v1/triggers/"+trigger.ID, org.ID, "", 200)
	request("GET", "/v1/triggers/"+foreignTrigger.ID, org.ID, "", 404)
	request("GET", "/v1/triggers/"+foreignTrigger.ID, foreign.ID, "", 403)
	for name, tc := range map[string]struct{ method, path, body string }{
		"create":      {"POST", "/v1/triggers", `{"name":"acme-denied"}`},
		"delete":      {"DELETE", "/v1/triggers/" + trigger.ID, ""},
		"credentials": {"PATCH", "/v1/triggers/" + trigger.ID + "/ingress-url", ""},
		"update":      {"POST", "/v1/triggers/" + trigger.ID + "/disable", ""},
		"replay":      {"POST", "/v1/triggers/events/" + event.ID + "/replay", ""},
		"retry":       {"POST", "/v1/triggers/dispatches/acme/retry", ""},
	} {
		s.Run(name, func() { request(tc.method, tc.path, org.ID, tc.body, 403) })
	}
	var stored app.Trigger
	require.NoError(t, s.deps.DB.Where(app.Trigger{ID: trigger.ID}).Take(&stored).Error)
	require.Equal(t, app.TriggerStatusActive, stored.Status)
	var signals, triggers int64
	require.NoError(t, s.deps.DB.Model(&app.QueueSignal{}).Where(app.QueueSignal{OrgID: &org.ID}).Count(&signals).Error)
	require.Zero(t, signals)
	require.NoError(t, s.deps.DB.Model(&app.Trigger{}).Where(app.Trigger{OrgID: org.ID}).Count(&triggers).Error)
	require.EqualValues(t, 1, triggers)
	update := grant(permissions.TriggerUpdate)
	request("POST", "/v1/triggers/"+trigger.ID+"/disable", org.ID, "", 200)
	require.NoError(t, s.deps.DB.Where(app.Trigger{ID: trigger.ID}).Take(&stored).Error)
	require.Equal(t, app.TriggerStatusSuspended, stored.Status)
	request("PATCH", "/v1/triggers/"+trigger.ID+"/ingress-url", org.ID, "", 403)
	replay := grant(permissions.TriggerReplay)
	request("POST", "/v1/triggers/events/"+event.ID+"/replay", org.ID, "", 202)
	require.NoError(t, s.deps.DB.Model(&app.QueueSignal{}).Where(app.QueueSignal{OrgID: &org.ID}).Count(&signals).Error)
	require.EqualValues(t, 1, signals)
	require.NoError(t, s.deps.DB.Delete(replay).Error)
	require.NoError(t, s.deps.DB.Delete(update).Error)
	require.NoError(t, s.deps.DB.Delete(reader).Error)
	request("GET", "/v1/triggers/"+trigger.ID, org.ID, "", 403)
	request("GET", "/v1/general/current-user", "", "", 200)
	request("POST", "/v1/general/waitlist", "", `{"org_name":"acme"}`, 201)
	request("POST", "/v1/general/cli-events", "", `{"command":"orgs list","cli_version":"test","duration_ms":1}`, 202)
	var waitlist app.Waitlist
	require.NoError(t, s.deps.DB.Where(app.Waitlist{CreatedByID: acct.ID}).Take(&waitlist).Error)
	require.Equal(t, "acme", waitlist.OrgName)
}

func (s *MCPTestSuite) TestPublicRunnerExceptions() {
	t := s.T()
	ctx, _ := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	job := s.deps.Seeder.CreateRunnerJob(ctx, t, org.ID, "orgs")
	process := app.RunnerProcess{RunnerID: job.RunnerID, Type: app.RunnerProcessTypeBuild}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&process).Error)
	shutdown := app.RunnerProcessShutdown{RunnerProcessID: process.ID, Type: app.RunnerProcessShutdownTypeGraceful}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&shutdown).Error)
	previous := s.deps.Cfg.PublicRunnerProcessShutdowns
	t.Cleanup(func() { s.deps.Cfg.PublicRunnerProcessShutdowns = previous })
	for _, enabled := range []bool{false, true} {
		s.deps.Cfg.PublicRunnerProcessShutdowns = enabled
		guard := runnerguard.New(runnerguard.Params{DB: s.deps.DB})
		router := tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, AdditionalMiddlewares: []gin.HandlerFunc{
			public.New(public.Params{L: zap.NewNop(), Cfg: s.deps.Cfg}).Handler(),
			global.New(zap.NewNop()).Handler(),
			authmw.New(authmw.Params{L: zap.NewNop(), DB: s.deps.DB, AcctClient: s.deps.Account, MW: s.deps.MW}).Handler(),
			orgmw.NewRunner(orgmw.Params{DB: s.deps.DB, AuthzClient: s.deps.Authz}).Handler(),
			apisurface.New(apisurface.Params{}).Handler(permissions.APIRunner),
			guard.JobHandler(), guard.InstallHandler(),
		}})
		require.NoError(t, s.deps.Runners.RegisterRunnerRoutes(router))
		shutdownStatus := 401
		if enabled {
			shutdownStatus = 200
		}
		prefix := "/v1/runners/" + job.RunnerID
		for name, tc := range map[string]struct {
			method, path string
			status       int
		}{
			"bootstrap settings": {"GET", prefix + "/public-settings", 200},
			"private settings":   {"GET", prefix + "/settings", 401},
			"queue polling":      {"GET", prefix + "/jobs", 401},
			"shutdown polling":   {"GET", prefix + "/processes/" + process.ID + "/shutdowns", shutdownStatus},
			"shutdown reporting": {"POST", prefix + "/processes/" + process.ID + "/shutdowns/" + shutdown.ID + "/complete", 401},
		} {
			s.Run(fmt.Sprintf("%s public_shutdowns=%t", name, enabled), func() {
				rr := httptest.NewRecorder()
				router.ServeHTTP(rr, httptest.NewRequest(tc.method, tc.path, nil))
				require.Equal(s.T(), tc.status, rr.Code, "%s", rr.Body.String())
				if name == "bootstrap settings" {
					var settings map[string]any
					require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &settings))
					for key := range settings {
						require.Contains(s.T(), []string{"binary_version", "aws_auth_method", "runner_api_url", "azure_auth_audience"}, key)
					}
				}
				if name == "shutdown polling" && enabled {
					var shutdowns []app.RunnerProcessShutdown
					require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &shutdowns))
					require.Len(s.T(), shutdowns, 1)
					require.Equal(s.T(), shutdown.ID, shutdowns[0].ID)
				}
			})
		}
	}
	var stored app.RunnerProcessShutdown
	require.NoError(t, s.deps.DB.First(&stored, app.RunnerProcessShutdown{ID: shutdown.ID}).Error)
	require.Equal(t, shutdown.CompositeStatus, stored.CompositeStatus)
}

func (s *MCPTestSuite) TestPublicTriggerIngress() {
	t := s.T()
	ctx, _ := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	_, foreign := s.deps.Seeder.EnsureOrg(ctx, t)
	key := "acme-ingress-" + org.ID
	hash := sha256.Sum256([]byte(key))
	trigger := app.Trigger{Name: "acme-ingress", IngressKeyHash: hex.EncodeToString(hash[:]), AuthType: app.TriggerAuthTypeAPIKey,
		Envelope: app.EventEnvelopeTypeNone, AuthConfig: app.TriggerAuthConfig{Header: "X-Acme-Key"}}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&trigger).Error)
	secret := app.TriggerSecret{TriggerID: trigger.ID, Secret: "acme-trigger-secret", NotBefore: time.Now().Add(-time.Minute)}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&secret).Error)
	queue := app.Queue{OrgID: &org.ID, OwnerID: org.ID, OwnerType: "orgs", Name: "org-signals", MaxInFlight: 10, MaxDepth: 50,
		Workflow: signaldb.WorkflowRef{Namespace: "orgs", IDTemplate: "queue-%s", TaskQueue: "api"}}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&queue).Error)
	router := tests.NewTestRouter(tests.RouterOptions{L: zap.NewNop(), DB: s.deps.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		public.New(public.Params{L: zap.NewNop(), Cfg: s.deps.Cfg}).Handler(),
		global.New(zap.NewNop()).Handler(),
		authmw.New(authmw.Params{L: zap.NewNop(), DB: s.deps.DB, AcctClient: s.deps.Account, MW: s.deps.MW}).Handler(),
		orgmw.New(orgmw.Params{DB: s.deps.DB, AuthzClient: s.deps.Authz}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	require.NoError(t, s.deps.Triggers.RegisterPublicRoutes(router))
	request := func(path, credential, body string, status int) {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("X-Acme-Key", credential)
		req.Header.Set("X-Nuon-Org-ID", foreign.ID)
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(t, status, rr.Code, "%s", rr.Body.String())
	}
	path := "/v1/event-ingress/" + key
	request(path, "", `{"event":"denied"}`, 401)
	request(path, "wrong", `{"event":"denied"}`, 401)
	var events, signals int64
	require.NoError(t, s.deps.DB.Model(&app.TriggerEvent{}).Where(app.TriggerEvent{TriggerID: trigger.ID}).Count(&events).Error)
	require.Zero(t, events)
	require.NoError(t, s.deps.DB.Model(&app.QueueSignal{}).Where(app.QueueSignal{QueueID: queue.ID}).Count(&signals).Error)
	require.Zero(t, signals)
	request(path, secret.Secret, `{"event":"accepted"}`, 202)
	request(path, secret.Secret, `{"event":"accepted"}`, 202)
	var stored []app.TriggerEvent
	require.NoError(t, s.deps.DB.Where(app.TriggerEvent{TriggerID: trigger.ID}).Find(&stored).Error)
	require.Len(t, stored, 1)
	require.Equal(t, org.ID, stored[0].OrgID)
	require.Equal(t, secret.ID, *stored[0].TriggerSecretID)
	var queued []app.QueueSignal
	require.NoError(t, s.deps.DB.Where(app.QueueSignal{QueueID: queue.ID}).Find(&queued).Error)
	require.Len(t, queued, 1)
	require.Equal(t, &org.ID, queued[0].OrgID)
	require.Equal(t, trigger.CreatedByID, queued[0].CreatedByID)
	require.Equal(t, stored[0].ID, queued[0].OwnerID)
	require.NoError(t, s.deps.DB.Model(&secret).Update("revoked_at", time.Now()).Error)
	request(path, secret.Secret, `{"event":"revoked"}`, 401)
	require.NoError(t, s.deps.DB.Model(&app.TriggerEvent{}).Where(app.TriggerEvent{TriggerID: trigger.ID}).Count(&events).Error)
	require.EqualValues(t, 1, events)
}
