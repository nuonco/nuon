package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *AccountsServiceTestSuite) TestDedicatedTokenGrantContainment() {
	s.makeOrgAdmin()
	caller := s.service.Seeder.CreateAccount(s.ctx, s.T())
	role := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme token manager", Description: "Token issuance only",
		Permissions: []permissions.PermissionRef{permissions.TokenCreate.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
	require.NoError(s.T(), s.service.DB.WithContext(s.ctx).Create(&role).Error)
	require.NoError(s.T(), s.service.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount,
		PrincipalID: caller.ID, RoleID: role.ID, ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
	require.NoError(s.T(), s.service.AccountsService.acctClient.AddOrgRole(s.ctx, s.testOrg.ID, caller.ID, app.RoleTypeOrgReadOnly))
	router := tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, TestOrg: s.testOrg, TestAcc: caller, NativeAuth: true})
	require.NoError(s.T(), s.service.AccountsService.RegisterPublicRoutes(router))
	for name, tc := range map[string]struct {
		role   app.RoleType
		status int
	}{
		"contained reader": {app.RoleTypeOrgReadOnly, http.StatusCreated},
		"escalated admin":  {app.RoleTypeOrgAdmin, http.StatusForbidden},
	} {
		s.Run(name, func() {
			beforeTokens, beforeAccounts := s.countStaticTokens(), s.countServiceAccounts()
			rr := serveJSON(router, http.MethodPost, "/v1/account/static-token", CreateStaticTokenRequest{Name: "acme", Role: string(tc.role)})
			require.Equal(s.T(), tc.status, rr.Code, rr.Body.String())
			var added int64
			if tc.status == http.StatusCreated {
				added = 1
			}
			require.Equal(s.T(), beforeTokens+added, s.countStaticTokens())
			require.Equal(s.T(), beforeAccounts+added, s.countServiceAccounts())
		})
	}
}

func (s *AccountsServiceTestSuite) TestNativeTokenAliases() {
	s.makeOrgAdmin()
	t := s.T()
	client := s.service.AccountsService
	router := tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(s.service.L).Handler(),
		authmw.New(authmw.Params{L: s.service.L, DB: s.service.DB, AcctClient: client.acctClient, MW: s.service.MW}).Handler(),
		orgmw.New(orgmw.Params{DB: s.service.DB, AuthzClient: client.authzClient}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	require.NoError(t, client.RegisterPublicRoutes(router))
	for name, tc := range map[string]struct {
		operation permissions.OperationID
		method    string
		status    int
	}{
		"metadata grant":               {permissions.TokensRead, "GET", 200},
		"metadata cannot revoke":       {permissions.TokensRead, "DELETE", 403},
		"revoke dedicated identity":    {permissions.TokenDelete, "DELETE", 204},
		"member manager cannot read":   {permissions.OrgMemberRoleUpdate, "GET", 403},
		"member manager cannot revoke": {permissions.OrgMemberRoleUpdate, "DELETE", 403},
		"service account token alias":  {permissions.TokenCreate, "POST", 201},
	} {
		s.Run(name, func() {
			t := s.T()
			caller := s.service.Seeder.CreateAccount(s.ctx, t)
			definition := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme token capability", Description: "Single capability",
				Permissions: []permissions.PermissionRef{tc.operation.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
			require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&definition).Error)
			require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID,
				PrincipalType: app.BindingPrincipalAccount, PrincipalID: caller.ID, RoleID: definition.ID,
				ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
			credential := s.service.Seeder.CreateToken(s.ctx, t, caller, time.Now().Add(time.Hour))
			target, err := client.acctClient.CreateDedicatedStaticToken(s.ctx, account.StaticTokenRequest{
				OrgID: s.testOrg.ID, CreatedByID: s.testAcc.ID, Role: app.RoleTypeOrgReadOnly, Name: "acme", Duration: time.Hour,
			})
			require.NoError(t, err)
			path := "/v1/account/static-tokens"
			if tc.method == "DELETE" {
				path += "/" + target.ID
			} else if tc.method == "POST" {
				path = "/v1/service-accounts/" + target.AccountID + "/tokens"
			}
			req := httptest.NewRequest(tc.method, path, strings.NewReader(`{}`))
			req.Header.Set("Authorization", "Bearer "+credential.Token)
			req.Header.Set("X-Nuon-Org-ID", s.testOrg.ID)
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			var tokens, accounts int64
			require.NoError(t, s.service.DB.Model(&app.Token{}).Where(app.Token{AccountID: target.AccountID}).Count(&tokens).Error)
			require.NoError(t, s.service.DB.Model(&app.Account{}).Where(app.Account{ID: target.AccountID}).Count(&accounts).Error)
			switch tc.status {
			case 204:
				require.Zero(t, tokens)
				require.Zero(t, accounts)
			case 201:
				require.EqualValues(t, 2, tokens)
				require.EqualValues(t, 1, accounts)
			default:
				require.EqualValues(t, 1, tokens)
				require.EqualValues(t, 1, accounts)
			}
			if tc.status == 200 {
				require.Contains(t, rr.Body.String(), target.ID)
				require.NotContains(t, rr.Body.String(), target.Token)
			}
		})
	}
}
