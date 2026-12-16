package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	orgservice "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/service"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/public"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *OIDCFederationTestSuite) bearerRouter(surface permissions.API) *gin.Engine {
	router := tests.NewTestRouter(tests.RouterOptions{L: s.deps.L, DB: s.deps.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		public.New(public.Params{L: s.deps.L, Cfg: s.deps.Service.cfg}).Handler(),
		global.New(s.deps.L).Handler(),
		authmw.New(authmw.Params{L: s.deps.L, DB: s.deps.DB, AcctClient: account.New(account.Params{DB: s.deps.DB}), MW: s.deps.MW}).Handler(),
		orgmw.New(orgmw.Params{L: s.deps.L, DB: s.deps.DB, AuthzClient: s.deps.AuthzClient}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(surface),
	}})
	if surface == permissions.APIRunner {
		require.NoError(s.T(), s.deps.Service.RegisterRunnerRoutes(router))
	} else {
		require.NoError(s.T(), s.deps.Service.RegisterPublicRoutes(router))
	}
	return router
}

func (s *OIDCFederationTestSuite) bearerRequest(router *gin.Engine, method, path string, body any, token, orgID string) *httptest.ResponseRecorder {
	data, err := json.Marshal(body)
	require.NoError(s.T(), err)
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("X-Nuon-Org-ID", orgID)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	return rr
}

func (s *OIDCFederationTestSuite) TestNativePolicyAdmission() {
	idp := newFakeIDP(s.T())
	for name, route := range map[string]struct {
		method string
		op     permissions.OperationID
		status int
		point  bool
	}{
		"list":   {http.MethodGet, permissions.TrustPoliciesRead, http.StatusOK, false},
		"get":    {http.MethodGet, permissions.TrustPoliciesRead, http.StatusOK, true},
		"create": {http.MethodPost, permissions.TrustPolicyCreate, http.StatusCreated, false},
		"update": {http.MethodPatch, permissions.TrustPolicyUpdate, http.StatusOK, true},
		"delete": {http.MethodDelete, permissions.TrustPolicyDelete, http.StatusNoContent, true},
	} {
		s.Run(name, func() {
			for scenario, tc := range map[string]struct{ wrong, foreign, readOnly, escalate bool }{
				"allowed": {}, "wrong capability": {wrong: true}, "foreign target": {foreign: true},
				"read-only OAuth": {readOnly: true}, "grant escalation": {escalate: true},
			} {
				if tc.escalate && route.method != http.MethodPost && route.method != http.MethodPatch {
					continue
				}
				s.Run(scenario, func() {
					t := s.T()
					policy := s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:*:*"})
					_, other := s.deps.Seeder.EnsureOrg(s.ctx, t)
					require.NoError(t, s.deps.AuthzClient.EnsureStandardRoles(s.ctx, other.ID))
					foreignAccount, err := account.New(account.Params{DB: s.deps.DB}).CreateOrgServiceAccount(s.ctx, other.ID, other.ID+"-oidc", "Acme foreign", app.RoleTypeOrgReadOnly)
					require.NoError(t, err)
					foreign := app.OIDCTrustPolicy{OrgID: other.ID, CreatedByID: s.testAcc.ID, Name: "acme foreign", ServiceAccountID: foreignAccount.ID,
						IssuerURL: idp.issuer(), Audience: "nuon-test", ClaimConditions: map[string]string{"sub": "foreign"}, Role: policy.Role, Enabled: true}
					require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(&foreign).Error)
					_, caller := s.deps.Seeder.EnsureAccount(s.ctx, t)
					op := route.op
					if tc.wrong {
						op = permissions.OrgReadOp
					}
					definition := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme federation manager", Description: "Reader plus one federation operation",
						Permissions: []permissions.PermissionRef{permissions.OrgRead.Ref(), permissions.SlackConnectionStart.Ref(), op.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
					require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(&definition).Error)
					require.NoError(t, s.deps.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount,
						PrincipalID: caller.ID, RoleID: definition.ID, ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
					token := s.deps.Seeder.CreateToken(s.ctx, t, caller, time.Now().Add(time.Hour))
					if tc.readOnly {
						require.NoError(t, s.deps.DB.Model(token).Updates(app.Token{TokenType: app.TokenTypeOAuth, Role: string(app.RoleTypeOrgReadOnly)}).Error)
					}
					path := "/v1/oidc/trust-policies"
					if route.point {
						id := policy.ID
						if tc.foreign {
							id = foreign.ID
						}
						path += "/" + id
					}
					body := map[string]any{"name": "updated", "issuer_url": idp.issuer(), "audience": "nuon-test", "claim_conditions": map[string]string{"sub": "new-subject"}, "org_id": other.ID}
					if tc.escalate {
						body["role"] = string(app.RoleTypeOrgAdmin)
					}
					status := route.status
					if tc.wrong || tc.escalate || (tc.readOnly && route.method != http.MethodGet) {
						status = http.StatusForbidden
					} else if tc.foreign && route.point {
						status = http.StatusNotFound
					}
					var before int64
					require.NoError(t, s.deps.DB.Model(&app.OIDCTrustPolicy{}).Where(app.OIDCTrustPolicy{OrgID: s.testOrg.ID}).Count(&before).Error)
					rr := s.bearerRequest(s.bearerRouter(permissions.APICtl), route.method, path, body, token.Token, s.testOrg.ID)
					require.Equal(t, status, rr.Code, rr.Body.String())
					var saved app.OIDCTrustPolicy
					require.NoError(t, s.deps.DB.Unscoped().Where(app.OIDCTrustPolicy{ID: policy.ID}).Take(&saved).Error)
					require.Equal(t, status == http.StatusNoContent, saved.DeletedAt != 0)
					if route.method == http.MethodPatch && status == http.StatusOK {
						require.Equal(t, "updated", saved.Name)
						require.Equal(t, "new-subject", saved.ClaimConditions["sub"])
					} else {
						require.Equal(t, policy.ClaimConditions, saved.ClaimConditions)
					}
					require.Equal(t, policy.Role, saved.Role)
					require.Equal(t, s.testOrg.ID, saved.OrgID)
					var untouched app.OIDCTrustPolicy
					require.NoError(t, s.deps.DB.Where(app.OIDCTrustPolicy{ID: foreign.ID}).Take(&untouched).Error)
					require.Equal(t, foreign.ClaimConditions, untouched.ClaimConditions)
					var after int64
					require.NoError(t, s.deps.DB.Model(&app.OIDCTrustPolicy{}).Where(app.OIDCTrustPolicy{OrgID: s.testOrg.ID}).Count(&after).Error)
					if status == http.StatusCreated {
						require.Equal(t, before+1, after)
						var created app.OIDCTrustPolicy
						require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &created))
						require.Equal(t, s.testOrg.ID, created.OrgID)
						s.assertPolicyRole(created, roles.OrgReader)
					} else if status == http.StatusNoContent {
						require.Equal(t, before-1, after)
					} else {
						require.Equal(t, before, after)
					}
					if name == "list" && status == http.StatusOK {
						require.Contains(t, rr.Body.String(), policy.ID)
						require.NotContains(t, rr.Body.String(), foreign.ID)
					}
				})
			}
		})
	}
}

func (s *OIDCFederationTestSuite) TestPublicExchangeAndNativeCredential() {
	for _, surface := range []permissions.API{permissions.APICtl, permissions.APIRunner} {
		s.Run(string(surface), func() {
			t := s.T()
			idp := newFakeIDP(t)
			policy := s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:ref:refs/heads/main"})
			_, other := s.deps.Seeder.EnsureOrg(s.ctx, t)
			router := s.bearerRouter(surface)
			jwtToken := idp.signToken(t, jwt.MapClaims{"sub": "repo:acme/app:ref:refs/heads/main"})
			body := ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: jwtToken}
			rr := s.bearerRequest(router, http.MethodPost, "/v1/oidc/token", body, "", other.ID)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			var resp ExchangeOIDCTokenResponse
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
			require.Equal(t, s.testOrg.ID, resp.OrgID)
			require.Equal(t, policy.ID, resp.TrustPolicyID)
			var minted app.Token
			require.NoError(t, s.deps.DB.Where(app.Token{Token: resp.Token}).Take(&minted).Error)
			require.Equal(t, policy.ServiceAccountID, minted.AccountID)
			require.Equal(t, policy.ID, minted.SourceID)
			require.Equal(t, app.TokenTypeFederated, minted.TokenType)
			acct, err := account.New(account.Params{DB: s.deps.DB}).FetchNativeAccount(t.Context(), minted.AccountID)
			require.NoError(t, err)
			require.Equal(t, []string{s.testOrg.ID}, acct.OrgIDs)
			publicRouter := s.bearerRouter(permissions.APICtl)
			require.NoError(t, orgservice.New(orgservice.Params{DB: s.deps.DB}).RegisterPublicRoutes(publicRouter))
			read := s.bearerRequest(publicRouter, http.MethodGet, "/v1/orgs/current", nil, resp.Token, s.testOrg.ID)
			require.Equal(t, http.StatusOK, read.Code, read.Body.String())
			require.Contains(t, read.Body.String(), s.testOrg.ID)
			read = s.bearerRequest(publicRouter, http.MethodGet, "/v1/orgs/current", nil, resp.Token, other.ID)
			require.Equal(t, http.StatusForbidden, read.Code, read.Body.String())
			rr = s.bearerRequest(router, http.MethodPost, "/v1/oidc/token", body, "", "")
			require.Equal(t, http.StatusUnauthorized, rr.Code, rr.Body.String())
			var count int64
			require.NoError(t, s.deps.DB.Model(&app.Token{}).Where(app.Token{SourceID: policy.ID}).Count(&count).Error)
			require.Equal(t, int64(1), count)
			adminToken := s.deps.Seeder.CreateToken(s.ctx, t, s.testAcc, time.Now().Add(time.Hour))
			rr = s.bearerRequest(publicRouter, http.MethodPatch, "/v1/oidc/trust-policies/"+policy.ID, map[string]any{"enabled": false}, adminToken.Token, s.testOrg.ID)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			read = s.bearerRequest(publicRouter, http.MethodGet, "/v1/orgs/current", nil, resp.Token, s.testOrg.ID)
			require.Equal(t, http.StatusUnauthorized, read.Code, read.Body.String())
			require.NoError(t, s.deps.DB.Model(&app.Token{}).Where(app.Token{SourceID: policy.ID}).Count(&count).Error)
			require.Zero(t, count)
		})
	}
}
