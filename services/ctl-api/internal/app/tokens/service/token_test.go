package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *TokensServiceTestSuite) makeOrgAdmin() *app.Account {
	ctx := cctx.SetAccountContext(s.ctx, s.testAcc)
	require.NoError(s.T(), s.service.AuthzClient.EnsureStandardRoles(ctx, s.testOrg.ID))
	require.NoError(s.T(), s.service.AcctClient.AddOrgRole(ctx, s.testOrg.ID, s.testAcc.ID, app.RoleTypeOrgAdmin))

	admin, err := s.service.AcctClient.FindAccount(ctx, s.testAcc.ID)
	require.NoError(s.T(), err)
	return admin
}

func (s *TokensServiceTestSuite) useAdminRouter() {
	admin := s.makeOrgAdmin()
	s.router = tests.NewTestRouter(tests.RouterOptions{
		L:          s.service.L,
		DB:         s.service.DB,
		TestOrg:    s.testOrg,
		TestAcc:    admin,
		NativeAuth: true,
	})
	require.NoError(s.T(), s.service.TokensService.RegisterPublicRoutes(s.router))
}

func (s *TokensServiceTestSuite) createOrgServiceAccount(orgID string, roleType app.RoleType) *app.Account {
	ctx := cctx.SetAccountContext(s.ctx, s.testAcc)

	acct := s.service.Seeder.CreateServiceAccount(ctx, s.T(), domains.NewAccountID())
	require.NoError(s.T(), s.service.AcctClient.AddOrgRole(ctx, orgID, acct.ID, roleType))

	return acct
}

func (s *TokensServiceTestSuite) createOtherOrg() *app.Org {
	ctx := cctx.SetAccountContext(s.ctx, s.testAcc)

	org := s.service.Seeder.CreateOrg(ctx, s.T())
	require.NoError(s.T(), s.service.AuthzClient.EnsureStandardRoles(ctx, org.ID))

	return org
}

func (s *TokensServiceTestSuite) seedToken(orgID, accountID, name string) *app.Token {
	token := &app.Token{
		CreatedByID: s.testAcc.ID,
		Name:        name,
		Role:        string(app.RoleTypeOrgReadOnly),
		OrgID:       orgID,
		Token:       domains.NewUserTokenID(),
		TokenType:   app.TokenTypeStatic,
		ExpiresAt:   time.Now().Add(time.Hour),
		IssuedAt:    time.Now(),
		Issuer:      accountID,
		AccountID:   accountID,
	}
	require.NoError(s.T(), s.service.DB.Create(token).Error)
	return token
}

func (s *TokensServiceTestSuite) listTokens(path string) []app.Token {
	return tokensFromResponses(s.listTokenResponses(path))
}

func (s *TokensServiceTestSuite) listTokenResponses(path string) []TokenResponse {
	rr := s.makeRequest(http.MethodGet, path, nil)
	if rr.Code != http.StatusOK {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	require.Equal(s.T(), http.StatusOK, rr.Code)

	var tokens []TokenResponse
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &tokens))
	return tokens
}

func tokenIDs(tokens []app.Token) []string {
	ids := make([]string, 0, len(tokens))
	for _, token := range tokens {
		ids = append(ids, token.ID)
	}
	return ids
}

func tokensFromResponses(tokens []TokenResponse) []app.Token {
	out := make([]app.Token, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, t.Token)
	}
	return out
}

func (s *TokensServiceTestSuite) ensureOrgRoles() {
	require.NoError(s.T(), s.service.AuthzClient.EnsureStandardRoles(cctx.SetAccountContext(s.ctx, s.testAcc), s.testOrg.ID))
}

func (s *TokensServiceTestSuite) requireNonAdminForbidden(method, path string, body any) {
	rr := s.makeRequest(method, path, body)
	if rr.Code != http.StatusForbidden {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	require.Equal(s.T(), http.StatusForbidden, rr.Code)
}

// ---------------------------------------------------------------------------
// List
// ---------------------------------------------------------------------------

func (s *TokensServiceTestSuite) TestListTokens() {
	s.useAdminRouter()

	acct := s.createOrgServiceAccount(s.testOrg.ID, app.RoleTypeOrgReadOnly)
	otherAcct := s.createOrgServiceAccount(s.testOrg.ID, app.RoleTypeOrgReadOnly)

	deployToken := s.seedToken(s.testOrg.ID, acct.ID, "Acme-Deploy")
	ciToken := s.seedToken(s.testOrg.ID, acct.ID, "ci")
	otherToken := s.seedToken(s.testOrg.ID, otherAcct.ID, "other-deploy")
	personalToken := s.seedToken(s.testOrg.ID, s.testAcc.ID, "personal-deploy")

	otherOrg := s.createOtherOrg()
	otherOrgAcct := s.createOrgServiceAccount(otherOrg.ID, app.RoleTypeOrgReadOnly)
	otherOrgToken := s.seedToken(otherOrg.ID, otherOrgAcct.ID, "other-org-deploy")

	s.Run("returns tokens across service accounts, excluding personal and other-org tokens", func() {
		ids := tokenIDs(s.listTokens("/v1/tokens"))

		assert.ElementsMatch(s.T(), []string{deployToken.ID, ciToken.ID, otherToken.ID}, ids)
		assert.NotContains(s.T(), ids, personalToken.ID)
		assert.NotContains(s.T(), ids, otherOrgToken.ID)
	})

	s.Run("filters by account_id", func() {
		ids := tokenIDs(s.listTokens(fmt.Sprintf("/v1/tokens?account_id=%s", acct.ID)))
		assert.ElementsMatch(s.T(), []string{deployToken.ID, ciToken.ID}, ids)
	})

	s.Run("q matches name case-insensitively", func() {
		ids := tokenIDs(s.listTokens("/v1/tokens?q=DEPLOY"))
		assert.ElementsMatch(s.T(), []string{deployToken.ID, otherToken.ID}, ids)
	})

	s.Run("q matches exact ID", func() {
		ids := tokenIDs(s.listTokens(fmt.Sprintf("/v1/tokens?q=%s", ciToken.ID)))
		assert.Equal(s.T(), []string{ciToken.ID}, ids)
	})

	s.Run("q combined with account_id", func() {
		ids := tokenIDs(s.listTokens(fmt.Sprintf("/v1/tokens?q=deploy&account_id=%s", otherAcct.ID)))
		assert.Equal(s.T(), []string{otherToken.ID}, ids)
	})

	s.Run("limit and offset page through results", func() {
		rr := s.makeRequest(http.MethodGet, "/v1/tokens?limit=2&offset=0", nil)
		require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
		assert.Equal(s.T(), "true", rr.Header().Get("X-Nuon-Page-Next"))

		var first []app.Token
		require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &first))
		require.Len(s.T(), first, 2)

		rr = s.makeRequest(http.MethodGet, "/v1/tokens?limit=2&offset=2", nil)
		require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
		assert.Equal(s.T(), "false", rr.Header().Get("X-Nuon-Page-Next"))

		var second []app.Token
		require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &second))
		require.Len(s.T(), second, 1)

		assert.ElementsMatch(s.T(), []string{deployToken.ID, ciToken.ID, otherToken.ID}, append(tokenIDs(first), tokenIDs(second)...))
	})

	s.Run("secrets are not returned", func() {
		rr := s.makeRequest(http.MethodGet, "/v1/tokens", nil)
		require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())

		body := rr.Body.String()
		assert.NotContains(s.T(), body, deployToken.Token)
		assert.NotContains(s.T(), body, ciToken.Token)
		assert.NotContains(s.T(), body, otherToken.Token)
	})

	s.Run("account_id that is not a service account returns 404", func() {
		rr := s.makeRequest(http.MethodGet, fmt.Sprintf("/v1/tokens?account_id=%s", s.testAcc.ID), nil)
		require.Equal(s.T(), http.StatusNotFound, rr.Code, rr.Body.String())
	})

	s.Run("service account in another org returns 403", func() {
		rr := s.makeRequest(http.MethodGet, fmt.Sprintf("/v1/tokens?account_id=%s", otherOrgAcct.ID), nil)
		require.Equal(s.T(), http.StatusForbidden, rr.Code, rr.Body.String())
	})

	s.Run("includes the owning account's name, email, and current org role", func() {
		resp := s.listTokenResponses(fmt.Sprintf("/v1/tokens?account_id=%s", acct.ID))
		require.NotEmpty(s.T(), resp)

		for _, t := range resp {
			assert.Equal(s.T(), acct.Name, t.AccountName)
			assert.Equal(s.T(), acct.Email, t.AccountEmail)
			assert.Equal(s.T(), string(app.RoleTypeOrgReadOnly), t.AccountRole)
		}
	})

	s.Run("account_role reflects a role change after token creation, not the stale token role", func() {
		roleAcct := s.createOrgServiceAccount(s.testOrg.ID, app.RoleTypeOrgReadOnly)
		roleToken := s.seedToken(s.testOrg.ID, roleAcct.ID, "role-change")
		require.Equal(s.T(), string(app.RoleTypeOrgReadOnly), roleToken.Role)

		ctx := cctx.SetAccountContext(s.ctx, s.testAcc)
		require.NoError(s.T(), s.service.AcctClient.SetOrgRole(ctx, s.testOrg.ID, roleAcct.ID, app.RoleTypeOrgAdmin))

		resp := s.listTokenResponses(fmt.Sprintf("/v1/tokens?account_id=%s", roleAcct.ID))
		require.Len(s.T(), resp, 1)
		assert.Equal(s.T(), string(app.RoleTypeOrgAdmin), resp[0].AccountRole)
	})
}

func (s *TokensServiceTestSuite) TestListTokensRequiresOrgAdmin() {
	s.requireNonAdminForbidden(http.MethodGet, "/v1/tokens", nil)
}

// ---------------------------------------------------------------------------
// Create
// ---------------------------------------------------------------------------

func (s *TokensServiceTestSuite) TestCreateToken() {
	s.useAdminRouter()

	acct := s.createOrgServiceAccount(s.testOrg.ID, app.RoleTypeOrgReadOnly)

	s.Run("creates a static token and returns the secret", func() {
		rr := s.makeRequest(http.MethodPost, "/v1/tokens", CreateTokenRequest{
			AccountID: acct.ID,
			Name:      "acme-ci",
			Duration:  "24h",
		})
		if rr.Code != http.StatusCreated {
			s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
		}
		require.Equal(s.T(), http.StatusCreated, rr.Code)

		var resp CreateTokenResponse
		require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
		assert.NotEmpty(s.T(), resp.ID)
		assert.NotEmpty(s.T(), resp.Token)
		assert.Equal(s.T(), acct.ID, resp.AccountID)
		assert.Equal(s.T(), "acme-ci", resp.Name)
		assert.WithinDuration(s.T(), time.Now().Add(24*time.Hour), resp.ExpiresAt, time.Minute)
		assert.NotZero(s.T(), resp.CreatedAt)

		var token app.Token
		require.NoError(s.T(), s.service.DB.Where(app.Token{ID: resp.ID}).First(&token).Error)
		assert.Equal(s.T(), app.TokenTypeStatic, token.TokenType)
		assert.Equal(s.T(), s.testOrg.ID, token.OrgID)
		assert.Equal(s.T(), "acme-ci", token.Name)
		assert.Equal(s.T(), acct.ID, token.AccountID)
		assert.Equal(s.T(), resp.Token, token.Token)
	})

	s.Run("missing account_id returns 400", func() {
		rr := s.makeRequest(http.MethodPost, "/v1/tokens", CreateTokenRequest{Name: "acme-ci"})
		require.Equal(s.T(), http.StatusBadRequest, rr.Code, rr.Body.String())
	})

	s.Run("account that is not a service account returns 404", func() {
		rr := s.makeRequest(http.MethodPost, "/v1/tokens", CreateTokenRequest{AccountID: s.testAcc.ID})
		require.Equal(s.T(), http.StatusNotFound, rr.Code, rr.Body.String())
	})

	s.Run("service account in another org returns 403", func() {
		otherOrgAcct := s.createOrgServiceAccount(s.createOtherOrg().ID, app.RoleTypeOrgReadOnly)

		rr := s.makeRequest(http.MethodPost, "/v1/tokens", CreateTokenRequest{AccountID: otherOrgAcct.ID})
		require.Equal(s.T(), http.StatusForbidden, rr.Code, rr.Body.String())
	})

	s.Run("invalidate revokes existing tokens", func() {
		target := s.createOrgServiceAccount(s.testOrg.ID, app.RoleTypeOrgReadOnly)
		existing := s.seedToken(s.testOrg.ID, target.ID, "old")

		rr := s.makeRequest(http.MethodPost, "/v1/tokens", CreateTokenRequest{
			AccountID:  target.ID,
			Invalidate: true,
		})
		require.Equal(s.T(), http.StatusCreated, rr.Code, rr.Body.String())

		var resp CreateTokenResponse
		require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))

		err := s.service.DB.Where(app.Token{ID: existing.ID}).First(&app.Token{}).Error
		assert.ErrorIs(s.T(), err, gorm.ErrRecordNotFound)
		require.NoError(s.T(), s.service.DB.Where(app.Token{ID: resp.ID}).First(&app.Token{}).Error)
	})
}

func (s *TokensServiceTestSuite) TestCreateTokenRequiresOrgAdmin() {
	s.ensureOrgRoles()
	acct := s.createOrgServiceAccount(s.testOrg.ID, app.RoleTypeOrgReadOnly)
	s.requireNonAdminForbidden(http.MethodPost, "/v1/tokens", CreateTokenRequest{AccountID: acct.ID})
}

func (s *TokensServiceTestSuite) TestCreateTokenForUnownedWorkloadAccounts() {
	s.useAdminRouter()
	a := s.service.Seeder.CreateApp(s.ctx, s.T())
	s.service.Seeder.CreateAppConfig(s.ctx, s.T(), a.ID)
	for name, tc := range map[string]struct {
		foreign bool
		retired bool
		status  int
	}{
		"backfilled stack":            {status: http.StatusCreated},
		"binding in another org":      {foreign: true, status: http.StatusForbidden},
		"retired workload definition": {retired: true, status: http.StatusNotFound},
	} {
		s.Run(name, func() {
			ctx := cctx.SetAccountContext(s.ctx, s.testAcc)
			install := s.service.Seeder.CreateInstall(s.ctx, s.T(), a)
			acct := s.service.Seeder.CreateServiceAccount(ctx, s.T(), domains.NewAccountID())
			role, err := s.service.AuthzClient.StandardRole(ctx, s.testOrg.ID, roles.Stack)
			require.NoError(s.T(), err)
			require.NoError(s.T(), s.service.DB.WithContext(ctx).Create(&app.RoleBinding{
				OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: acct.ID,
				RoleID: role.ID, ScopeKind: permissions.KindInstall, ScopeID: install.ID, Source: app.BindingSourceBackfill,
			}).Error)
			if tc.foreign {
				other := s.createOtherOrg()
				reader, err := s.service.AuthzClient.StandardRole(ctx, other.ID, roles.OrgReader)
				require.NoError(s.T(), err)
				require.NoError(s.T(), s.service.DB.WithContext(ctx).Create(&app.RoleBinding{
					OrgID: other.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: acct.ID,
					RoleID: reader.ID, ScopeKind: permissions.KindOrg, ScopeID: other.ID, Source: app.BindingSourceBackfill,
				}).Error)
			}
			if tc.retired {
				require.NoError(s.T(), s.service.DB.Model(role).UpdateColumn("deleted_at", time.Now().Unix()).Error)
				defer func() {
					require.NoError(s.T(), s.service.DB.Unscoped().Model(role).UpdateColumn("deleted_at", 0).Error)
				}()
			}
			existing := s.seedToken(s.testOrg.ID, acct.ID, "existing")
			rr := s.makeRequest(http.MethodPost, "/v1/tokens", CreateTokenRequest{AccountID: acct.ID, Invalidate: true})
			require.Equal(s.T(), tc.status, rr.Code, rr.Body.String())
			var tokens []app.Token
			require.NoError(s.T(), s.service.DB.Where(app.Token{AccountID: acct.ID}).Find(&tokens).Error)
			require.Len(s.T(), tokens, 1)
			if tc.status == http.StatusCreated {
				require.NotEqual(s.T(), existing.ID, tokens[0].ID)
				require.Equal(s.T(), app.TokenTypeStatic, tokens[0].TokenType)
				return
			}
			require.Equal(s.T(), existing.ID, tokens[0].ID)
		})
	}
}

func (s *TokensServiceTestSuite) managedTokenAccount(ctx context.Context, install *app.Install, purpose app.ManagedServiceAccountPurpose) *app.ManagedServiceAccount {
	t := s.T()
	var managed *app.ManagedServiceAccount
	var err error
	switch purpose {
	case app.ManagedServiceAccountPurposeStack:
		managed, err = s.service.AcctClient.EnsureStack(ctx, install.InstallStack.ID)
	case app.ManagedServiceAccountPurposePhoneHome:
		version := s.service.Seeder.CreateInstallStackVersion(ctx, t, install.ID, install.InstallStack.ID, install.AppConfigID)
		managed, err = s.service.AcctClient.EnsurePhoneHomeServiceAccount(ctx, install.OrgID, install.InstallStack.ID, version.ID)
	case app.ManagedServiceAccountPurposeTelemetryCollector:
		managed, err = s.service.AcctClient.EnsureTelemetryCollector(ctx, install.OrgID, install.ID)
	default:
		job := s.service.Seeder.CreateRunnerJob(ctx, t, install.ID, "installs")
		var runner app.Runner
		require.NoError(t, s.service.DB.Where(app.Runner{ID: job.RunnerID}).Take(&runner).Error)
		require.NoError(t, s.service.DB.Model(&app.RunnerGroup{}).Where(app.RunnerGroup{ID: runner.RunnerGroupID}).
			Updates(map[string]any{"type": app.RunnerGroupTypeInstall, "owner_type": "installs", "owner_id": install.ID}).Error)
		switch purpose {
		case app.ManagedServiceAccountPurposeRunner:
			acct, runnerErr := s.service.AcctClient.EnsureRunner(ctx, runner.ID)
			require.NoError(t, runnerErr)
			managed = &app.ManagedServiceAccount{}
			err = s.service.DB.Where(app.ManagedServiceAccount{AccountID: acct.ID}).Take(managed).Error
		case app.ManagedServiceAccountPurposeRunnerJob:
			managed, err = s.service.AcctClient.EnsureRunnerJob(ctx, job.ID)
		case app.ManagedServiceAccountPurposeLogStream:
			require.NoError(t, s.service.DB.Model(&app.LogStream{}).Where(app.LogStream{ID: *job.LogStreamID}).
				Updates(map[string]any{"owner_type": "runners", "owner_id": runner.ID}).Error)
			token, tokenErr := s.service.AcctClient.IssueLogStreamToken(ctx, install.OrgID, *job.LogStreamID, time.Hour)
			require.NoError(t, tokenErr)
			managed = &app.ManagedServiceAccount{}
			err = s.service.DB.Where(app.ManagedServiceAccount{AccountID: token.AccountID}).Take(managed).Error
		default:
			t.Fatalf("unsupported fixture purpose %s", purpose)
		}
	}
	require.NoError(t, err)
	return managed
}

func (s *TokensServiceTestSuite) TestCreateManagedTokensRequiresOrgAuthority() {
	s.makeOrgAdmin()
	a := s.service.Seeder.CreateApp(s.ctx, s.T())
	s.service.Seeder.CreateAppConfig(s.ctx, s.T(), a.ID)
	router := tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(s.service.L).Handler(),
		authmw.New(authmw.Params{L: s.service.L, DB: s.service.DB, AcctClient: s.service.AcctClient}).Handler(),
		orgmw.New(orgmw.Params{DB: s.service.DB, AuthzClient: s.service.AuthzClient}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	require.NoError(s.T(), s.service.TokensService.RegisterPublicRoutes(router))
	require.NoError(s.T(), s.service.AccountsService.RegisterPublicRoutes(router))
	for name, tc := range map[string]struct {
		purpose app.ManagedServiceAccountPurpose
		role    roles.Key
		scope   string
		mutate  string
		status  int
	}{
		"stack token authority":      {"stack", "token_only", "org", "", 201},
		"collector token authority":  {"telemetry_collector", "token_only", "org", "", 201},
		"runner token authority":     {"runner", "token_only", "org", "", 201},
		"job token authority":        {"runner_job", "token_only", "org", "", 201},
		"phone home token authority": {"phone_home", "token_only", "org", "", 201},
		"log writer token authority": {"log_stream", "token_only", "org", "", 201},
		"org admin":                  {"stack", roles.OrgAdmin, "org", "", 201},
		"org reader denied":          {"stack", roles.OrgReader, "org", "", 403},
		"install admin insufficient": {"stack", roles.InstallAdmin, "install", "", 403},
		"app admin insufficient":     {"stack", roles.InstallAdmin, "app", "", 403},
		"foreign org denied":         {"stack", "token_only", "other org", "", 403},
		"foreign managed owner":      {"stack", "token_only", "org", "foreign owner", 403},
		"revoked target grants":      {"stack", "token_only", "org", "revoke grants", 403},
		"deleted account":            {"stack", "token_only", "org", "delete account", 404},
		"federated cannot mint":      {"stack", "token_only", "org", "federated", 403},
		"read only cannot mint":      {"stack", "token_only", "org", "read only", 403},
	} {
		for _, legacy := range []bool{false, true} {
			s.Run(fmt.Sprintf("%s/legacy=%t", name, legacy), func() {
				t := s.T()
				install := s.service.Seeder.CreateInstall(s.ctx, t, a)
				managed := s.managedTokenAccount(s.ctx, install, tc.purpose)
				caller := s.service.Seeder.CreateAccount(s.ctx, t)
				orgID, scopeID := s.testOrg.ID, install.ID
				kind := permissions.KindInstall
				switch tc.scope {
				case "app":
					kind, scopeID = permissions.KindApp, a.ID
				case "org":
					kind, scopeID = permissions.KindOrg, orgID
				case "other org":
					orgID = s.createOtherOrg().ID
					kind, scopeID = permissions.KindOrg, orgID
				}
				var definition *app.RoleDefinition
				if tc.role == "token_only" {
					definition = &app.RoleDefinition{OrgID: orgID, Title: "Acme token issuer", Description: "Org token issuance only",
						Permissions: []permissions.PermissionRef{permissions.TokenCreate.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
					require.NoError(t, s.service.DB.WithContext(s.ctx).Create(definition).Error)
				} else {
					var err error
					definition, err = s.service.AuthzClient.StandardRole(s.ctx, orgID, tc.role)
					require.NoError(t, err)
				}
				require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount,
					PrincipalID: caller.ID, RoleID: definition.ID, ScopeKind: kind, ScopeID: scopeID, Source: app.BindingSourceCustomer}).Error)
				credential := s.service.Seeder.CreateToken(s.ctx, t, caller, time.Now().Add(time.Hour))
				require.NoError(t, s.service.DB.Model(credential).Update("token_type", app.TokenTypeNuon).Error)
				switch tc.mutate {
				case "revoke grants":
					require.NoError(t, s.service.DB.Where(app.RoleBinding{PrincipalID: managed.AccountID}).Delete(&app.RoleBinding{}).Error)
				case "delete account":
					require.NoError(t, s.service.AcctClient.DeleteServiceAccount(s.ctx, managed.OwnerID))
				case "foreign owner":
					require.NoError(t, s.service.DB.Model(managed).Update("org_id", s.createOtherOrg().ID).Error)
				case "federated":
					require.NoError(t, s.service.DB.Model(credential).Update("token_type", app.TokenTypeFederated).Error)
				case "read only":
					require.NoError(t, s.service.DB.Model(credential).Updates(map[string]any{"token_type": app.TokenTypeOAuth, "role": string(app.RoleTypeOrgReadOnly)}).Error)
				}
				existing := s.seedToken(s.testOrg.ID, managed.AccountID, "existing")
				var bindingsBefore []app.RoleBinding
				require.NoError(t, s.service.DB.Unscoped().Where(app.RoleBinding{PrincipalID: managed.AccountID}).Order("id").Find(&bindingsBefore).Error)
				var tokensBefore []app.Token
				require.NoError(t, s.service.DB.Where(app.Token{AccountID: managed.AccountID}).Order("id").Find(&tokensBefore).Error)
				path := "/v1/tokens"
				if legacy {
					path = fmt.Sprintf("/v1/service-accounts/%s/tokens", managed.AccountID)
				}
				body, err := json.Marshal(CreateTokenRequest{AccountID: managed.AccountID, Name: "acme workload", Duration: "24h", Invalidate: true})
				require.NoError(t, err)
				req := httptest.NewRequest("POST", path, bytes.NewReader(body))
				req.Header.Set("Authorization", "Bearer "+credential.Token)
				req.Header.Set("X-Nuon-Org-ID", orgID)
				req.Header.Set("Content-Type", "application/json")
				rr := httptest.NewRecorder()
				router.ServeHTTP(rr, req)
				require.Equal(t, tc.status, rr.Code, rr.Body.String())
				var bindingsAfter []app.RoleBinding
				require.NoError(t, s.service.DB.Unscoped().Where(app.RoleBinding{PrincipalID: managed.AccountID}).Order("id").Find(&bindingsAfter).Error)
				require.Equal(t, bindingsBefore, bindingsAfter)
				var tokensAfter []app.Token
				require.NoError(t, s.service.DB.Where(app.Token{AccountID: managed.AccountID}).Order("id").Find(&tokensAfter).Error)
				if tc.status != 201 {
					require.Equal(t, tokensBefore, tokensAfter)
					return
				}
				require.Len(t, tokensAfter, 1)
				issued := tokensAfter[0]
				require.NotEqual(t, existing.ID, issued.ID)
				require.Equal(t, app.TokenTypeStatic, issued.TokenType)
				require.Equal(t, caller.ID, issued.CreatedByID)
				require.Equal(t, s.testOrg.ID, issued.OrgID)
				require.Equal(t, managed.AccountID, issued.AccountID)
				require.Empty(t, issued.SourceType)
				require.Empty(t, issued.SourceID)
				require.WithinDuration(t, time.Now().Add(24*time.Hour), issued.ExpiresAt, time.Minute)
				var response struct {
					Token string `json:"token"`
				}
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
				require.Equal(t, issued.Token, response.Token)
				if tc.purpose == app.ManagedServiceAccountPurposeRunnerJob {
					var job app.RunnerJob
					require.NoError(t, s.service.DB.Where(app.RunnerJob{ID: managed.OwnerID}).Take(&job).Error)
					require.Equal(t, app.RunnerJobStatusFinished, job.Status)
					_, err := s.service.AcctClient.ClaimRunnerJobToken(s.ctx, s.testOrg.ID, job.RunnerID, job.ID)
					require.ErrorIs(t, err, account.ErrJobClaimConflict)
				}
			})
		}
	}
}

// ---------------------------------------------------------------------------
// Delete
// ---------------------------------------------------------------------------

func (s *TokensServiceTestSuite) TestDeleteToken() {
	s.useAdminRouter()

	acct := s.createOrgServiceAccount(s.testOrg.ID, app.RoleTypeOrgReadOnly)
	token := s.seedToken(s.testOrg.ID, acct.ID, "acme-ci")

	s.Run("revokes the token and keeps the service account", func() {
		rr := s.makeRequest(http.MethodDelete, fmt.Sprintf("/v1/tokens/%s", token.ID), nil)
		require.Equal(s.T(), http.StatusNoContent, rr.Code, rr.Body.String())

		err := s.service.DB.Where(app.Token{ID: token.ID}).First(&app.Token{}).Error
		assert.ErrorIs(s.T(), err, gorm.ErrRecordNotFound)

		require.NoError(s.T(), s.service.DB.Where(app.Account{ID: acct.ID}).First(&app.Account{}).Error)
	})

	s.Run("personal token returns 404 and is not deleted", func() {
		personal := s.seedToken(s.testOrg.ID, s.testAcc.ID, "personal")

		rr := s.makeRequest(http.MethodDelete, fmt.Sprintf("/v1/tokens/%s", personal.ID), nil)
		require.Equal(s.T(), http.StatusNotFound, rr.Code, rr.Body.String())

		require.NoError(s.T(), s.service.DB.Where(app.Token{ID: personal.ID}).First(&app.Token{}).Error)
	})

	s.Run("other org token returns 404 and is not deleted", func() {
		otherOrg := s.createOtherOrg()
		otherOrgAcct := s.createOrgServiceAccount(otherOrg.ID, app.RoleTypeOrgReadOnly)
		otherOrgToken := s.seedToken(otherOrg.ID, otherOrgAcct.ID, "other-org")

		rr := s.makeRequest(http.MethodDelete, fmt.Sprintf("/v1/tokens/%s", otherOrgToken.ID), nil)
		require.Equal(s.T(), http.StatusNotFound, rr.Code, rr.Body.String())

		require.NoError(s.T(), s.service.DB.Where(app.Token{ID: otherOrgToken.ID}).First(&app.Token{}).Error)
	})
}

func (s *TokensServiceTestSuite) TestDeleteTokenRequiresOrgAdmin() {
	s.ensureOrgRoles()
	acct := s.createOrgServiceAccount(s.testOrg.ID, app.RoleTypeOrgReadOnly)
	token := s.seedToken(s.testOrg.ID, acct.ID, "acme-ci")

	s.requireNonAdminForbidden(http.MethodDelete, fmt.Sprintf("/v1/tokens/%s", token.ID), nil)

	require.NoError(s.T(), s.service.DB.Where(app.Token{ID: token.ID}).First(&app.Token{}).Error)
}

func (s *TokensServiceTestSuite) TestNativeTokenAdmission() {
	s.makeOrgAdmin()
	t := s.T()
	foreignOrg := s.createOtherOrg()
	foreignAccount := s.createOrgServiceAccount(foreignOrg.ID, app.RoleTypeOrgReadOnly)
	foreignToken := s.seedToken(foreignOrg.ID, foreignAccount.ID, "foreign")
	router := tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(s.service.L).Handler(),
		authmw.New(authmw.Params{L: s.service.L, DB: s.service.DB, AcctClient: s.service.AcctClient}).Handler(),
		orgmw.New(orgmw.Params{DB: s.service.DB, AuthzClient: s.service.AuthzClient}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	require.NoError(t, s.service.TokensService.RegisterPublicRoutes(router))
	for name, tc := range map[string]struct {
		operation permissions.OperationID
		method    string
		tokenType app.TokenType
		foreign   bool
		expired   bool
		status    int
	}{
		"metadata permission":      {permissions.TokensRead, "GET", app.TokenTypeNuon, false, false, 200},
		"read cannot issue":        {permissions.TokensRead, "POST", app.TokenTypeNuon, false, false, 403},
		"read cannot revoke":       {permissions.TokensRead, "DELETE", app.TokenTypeNuon, false, false, 403},
		"issue with native grant":  {permissions.TokenCreate, "POST", app.TokenTypeNuon, false, false, 201},
		"revoke with native grant": {permissions.TokenDelete, "DELETE", app.TokenTypeNuon, false, false, 204},
		"foreign subject rejected": {permissions.TokenCreate, "POST", app.TokenTypeNuon, true, false, 403},
		"foreign token hidden":     {permissions.TokenDelete, "DELETE", app.TokenTypeNuon, true, false, 404},
		"federated cannot issue":   {permissions.TokenCreate, "POST", app.TokenTypeFederated, false, false, 403},
		"read-only cannot issue":   {permissions.TokenCreate, "POST", app.TokenTypeOAuth, false, false, 403},
		"expired cannot read":      {permissions.TokensRead, "GET", app.TokenTypeNuon, false, true, 401},
	} {
		s.Run(name, func() {
			t := s.T()
			caller := s.service.Seeder.CreateAccount(s.ctx, t)
			definition := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme token capability", Description: "Single token capability",
				Permissions: []permissions.PermissionRef{tc.operation.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
			require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&definition).Error)
			binding := app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: caller.ID,
				RoleID: definition.ID, ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}
			require.NoError(t, s.service.DB.WithContext(s.ctx).Create(&binding).Error)
			credential := s.service.Seeder.CreateToken(s.ctx, t, caller, time.Now().Add(time.Hour))
			updates := map[string]any{"token_type": tc.tokenType, "role": string(app.RoleTypeOrgReadOnly)}
			if tc.expired {
				updates["expires_at"] = time.Now().Add(-time.Hour)
			}
			require.NoError(t, s.service.DB.Model(credential).Updates(updates).Error)
			target := s.createOrgServiceAccount(s.testOrg.ID, app.RoleTypeOrgReadOnly)
			existing := s.seedToken(s.testOrg.ID, target.ID, "existing")
			if tc.foreign {
				target, existing = foreignAccount, foreignToken
			}
			path := "/v1/tokens"
			if tc.method == "DELETE" {
				path += "/" + existing.ID
			}
			body, err := json.Marshal(CreateTokenRequest{AccountID: target.ID, Name: "native", Invalidate: true})
			require.NoError(t, err)
			req := httptest.NewRequest(tc.method, path, bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+credential.Token)
			req.Header.Set("X-Nuon-Org-ID", s.testOrg.ID)
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			var stored []app.Token
			require.NoError(t, s.service.DB.Where(app.Token{AccountID: target.ID}).Find(&stored).Error)
			switch tc.status {
			case 201:
				var response CreateTokenResponse
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
				require.Len(t, stored, 1)
				require.Equal(t, response.ID, stored[0].ID)
				require.NotEqual(t, existing.ID, stored[0].ID)
			case 204:
				require.Empty(t, stored)
			default:
				require.Len(t, stored, 1)
				require.Equal(t, existing.ID, stored[0].ID)
			}
			if tc.status == 200 {
				var listed []TokenResponse
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &listed))
				require.Contains(t, tokenIDs(tokensFromResponses(listed)), existing.ID)
				require.NotContains(t, tokenIDs(tokensFromResponses(listed)), foreignToken.ID)
				for _, token := range listed {
					require.Equal(t, s.testOrg.ID, token.OrgID)
					require.Empty(t, token.Token.Token)
				}
			}
		})
	}
}
