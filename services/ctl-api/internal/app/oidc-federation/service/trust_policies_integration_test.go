package service

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *OIDCFederationTestSuite) createPolicy(idp *fakeIDP, conditions map[string]string) app.OIDCTrustPolicy {
	s.deps.Service.cfg.OIDCFederationAllowInsecureIssuers = true

	rr := s.makeRequest(http.MethodPost, "/v1/oidc/trust-policies", CreateOIDCTrustPolicyRequest{
		Name:            "ci",
		IssuerURL:       idp.issuer(),
		Audience:        "nuon-test",
		ClaimConditions: conditions,
	})
	require.Equal(s.T(), http.StatusCreated, rr.Code, rr.Body.String())

	var policy app.OIDCTrustPolicy
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &policy))
	return policy
}

func (s *OIDCFederationTestSuite) assertPolicyRole(policy app.OIDCTrustPolicy, key roles.Key) {
	var acct app.Account
	require.NoError(s.T(), s.deps.DB.Where(app.Account{ID: policy.ServiceAccountID}).Take(&acct).Error)
	require.Equal(s.T(), app.AccountTypeService, acct.AccountType)
	definition, err := s.deps.AuthzClient.StandardRole(s.ctx, policy.OrgID, key)
	require.NoError(s.T(), err)
	var bindings []app.RoleBinding
	require.NoError(s.T(), s.deps.DB.Where(app.RoleBinding{OrgID: policy.OrgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: acct.ID}).Find(&bindings).Error)
	require.Len(s.T(), bindings, 1)
	require.Equal(s.T(), definition.ID, bindings[0].RoleID)
	var legacy int64
	require.NoError(s.T(), s.deps.DB.Model(&app.AccountRole{}).Where(app.AccountRole{AccountID: acct.ID}).Count(&legacy).Error)
	require.Zero(s.T(), legacy)
}

func (s *OIDCFederationTestSuite) TestFederationDisabled() {
	idp := newFakeIDP(s.T())
	policy := s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:ref:refs/heads/main"})
	token := idp.signToken(s.T(), jwt.MapClaims{"sub": "repo:acme/app:ref:refs/heads/main"})

	s.deps.Service.cfg.OIDCFederationEnabled = false
	defer func() { s.deps.Service.cfg.OIDCFederationEnabled = true }()

	rr := s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: token})
	require.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())

	rr = s.makeRequest(http.MethodGet, "/v1/oidc/trust-policies", nil)
	require.Equal(s.T(), http.StatusBadRequest, rr.Code, rr.Body.String())
	require.Contains(s.T(), rr.Body.String(), "not enabled")

	rr = s.makeRequest(http.MethodDelete, "/v1/oidc/trust-policies/"+policy.ID, nil)
	require.Equal(s.T(), http.StatusBadRequest, rr.Code, rr.Body.String())
}

func (s *OIDCFederationTestSuite) TestCreatePolicyCreatesServiceAccount() {
	idp := newFakeIDP(s.T())
	policy := s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:*:*"})

	require.Equal(s.T(), s.testOrg.ID, policy.OrgID)
	require.Equal(s.T(), string(app.RoleTypeOrgReadOnly), policy.Role)
	require.Equal(s.T(), app.OIDCTrustPolicyDefaultTokenDuration, policy.TokenDurationSeconds)
	require.True(s.T(), policy.Enabled)
	require.NotEmpty(s.T(), policy.ServiceAccountID)

	s.assertPolicyRole(policy, roles.OrgReader)
}

func (s *OIDCFederationTestSuite) TestCreatePolicyValidation() {
	s.deps.Service.cfg.OIDCFederationAllowInsecureIssuers = false

	cases := []struct {
		name string
		req  CreateOIDCTrustPolicyRequest
	}{
		{
			name: "missing sub condition",
			req: CreateOIDCTrustPolicyRequest{
				Name: "ci", IssuerURL: "https://idp.example.com", Audience: "aud",
				ClaimConditions: map[string]string{"repository_owner": "acme"},
			},
		},
		{
			name: "http issuer rejected",
			req: CreateOIDCTrustPolicyRequest{
				Name: "ci", IssuerURL: "http://idp.example.com", Audience: "aud",
				ClaimConditions: map[string]string{"sub": "repo:acme/app:*:*"},
			},
		},
		{
			name: "invalid role",
			req: CreateOIDCTrustPolicyRequest{
				Name: "ci", IssuerURL: "https://idp.example.com", Audience: "aud",
				ClaimConditions: map[string]string{"sub": "repo:acme/app:*:*"},
				Role:            "runner",
			},
		},
		{
			name: "excessive token duration",
			req: CreateOIDCTrustPolicyRequest{
				Name: "ci", IssuerURL: "https://idp.example.com", Audience: "aud",
				ClaimConditions:      map[string]string{"sub": "repo:acme/app:*:*"},
				TokenDurationSeconds: app.OIDCTrustPolicyMaxTokenDuration + 1,
			},
		},
	}

	for _, tc := range cases {
		rr := s.makeRequest(http.MethodPost, "/v1/oidc/trust-policies", tc.req)
		require.Equal(s.T(), http.StatusBadRequest, rr.Code, "%s: %s", tc.name, rr.Body.String())
	}
}

func (s *OIDCFederationTestSuite) TestCreatePolicyAllowsAdminRole() {
	idp := newFakeIDP(s.T())
	s.deps.Service.cfg.OIDCFederationAllowInsecureIssuers = true

	rr := s.makeRequest(http.MethodPost, "/v1/oidc/trust-policies", CreateOIDCTrustPolicyRequest{
		Name: "admin", IssuerURL: idp.issuer(), Audience: "nuon-test",
		ClaimConditions: map[string]string{"sub": "repo:acme/app:*:*"},
		Role:            string(app.RoleTypeOrgAdmin),
	})
	require.Equal(s.T(), http.StatusCreated, rr.Code, rr.Body.String())

	var policy app.OIDCTrustPolicy
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &policy))
	require.Equal(s.T(), string(app.RoleTypeOrgAdmin), policy.Role)

	s.assertPolicyRole(policy, roles.OrgAdmin)
}

func (s *OIDCFederationTestSuite) TestCreatePolicyRejectsDeprecatedBuilderRole() {
	idp := newFakeIDP(s.T())
	s.deps.Service.cfg.OIDCFederationAllowInsecureIssuers = true

	rr := s.makeRequest(http.MethodPost, "/v1/oidc/trust-policies", CreateOIDCTrustPolicyRequest{
		Name: "builder", IssuerURL: idp.issuer(), Audience: "nuon-test",
		ClaimConditions: map[string]string{"sub": "repo:acme/app:*:*"},
		Role:            string(app.RoleTypeOrgBuilder),
	})
	require.Equal(s.T(), http.StatusBadRequest, rr.Code, rr.Body.String())
}

func (s *OIDCFederationTestSuite) TestCRUDRequiresOrgAdmin() {
	s.demoteTestAccount()

	rr := s.makeRequest(http.MethodGet, "/v1/oidc/trust-policies", nil)
	require.Equal(s.T(), http.StatusForbidden, rr.Code, rr.Body.String())

	rr = s.makeRequest(http.MethodPost, "/v1/oidc/trust-policies", CreateOIDCTrustPolicyRequest{
		Name: "ci", IssuerURL: "https://idp.example.com", Audience: "aud",
		ClaimConditions: map[string]string{"sub": "repo:acme/app:*:*"},
	})
	require.Equal(s.T(), http.StatusForbidden, rr.Code, rr.Body.String())
}

func (s *OIDCFederationTestSuite) TestUpdatePolicyRoleUpdatesServiceAccount() {
	idp := newFakeIDP(s.T())
	policy := s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:*:*"})

	rr := s.makeRequest(http.MethodPatch, "/v1/oidc/trust-policies/"+policy.ID, UpdateOIDCTrustPolicyRequest{
		Role: string(app.RoleTypeOrgAdmin),
	})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())

	s.assertPolicyRole(policy, roles.OrgAdmin)
}

func (s *OIDCFederationTestSuite) TestDeletePolicyDeletesServiceAccount() {
	idp := newFakeIDP(s.T())
	policy := s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:*:*"})

	rr := s.makeRequest(http.MethodDelete, "/v1/oidc/trust-policies/"+policy.ID, nil)
	require.Equal(s.T(), http.StatusNoContent, rr.Code, rr.Body.String())

	var count int64
	s.deps.DB.Model(&app.OIDCTrustPolicy{}).Where("id = ?", policy.ID).Count(&count)
	require.Zero(s.T(), count)

	s.deps.DB.Model(&app.Account{}).Where("id = ?", policy.ServiceAccountID).Count(&count)
	require.Zero(s.T(), count)
}

func (s *OIDCFederationTestSuite) issueFederatedTokenForPolicy(idp *fakeIDP, sub string) app.Token {
	token := idp.signToken(s.T(), jwt.MapClaims{"sub": sub})
	rr := s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: token})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())

	var resp ExchangeOIDCTokenResponse
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))

	var minted app.Token
	require.NoError(s.T(), s.deps.DB.Where(app.Token{Token: resp.Token}).First(&minted).Error)
	return minted
}

func (s *OIDCFederationTestSuite) TestDisablePolicyRevokesIssuedTokens() {
	idp := newFakeIDP(s.T())
	policy := s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:ref:refs/heads/main"})
	minted := s.issueFederatedTokenForPolicy(idp, "repo:acme/app:ref:refs/heads/main")

	disabled := false
	rr := s.makeRequest(http.MethodPatch, "/v1/oidc/trust-policies/"+policy.ID, UpdateOIDCTrustPolicyRequest{Enabled: &disabled})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())

	var count int64
	require.NoError(s.T(), s.deps.DB.Model(&app.Token{}).Where("id = ?", minted.ID).Count(&count).Error)
	require.Zero(s.T(), count)
}

func (s *OIDCFederationTestSuite) TestEnablingPolicyDoesNotRevokeTokens() {
	idp := newFakeIDP(s.T())
	policy := s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:ref:refs/heads/main"})
	minted := s.issueFederatedTokenForPolicy(idp, "repo:acme/app:ref:refs/heads/main")

	enabled := true
	rr := s.makeRequest(http.MethodPatch, "/v1/oidc/trust-policies/"+policy.ID, UpdateOIDCTrustPolicyRequest{Enabled: &enabled})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())

	var count int64
	require.NoError(s.T(), s.deps.DB.Model(&app.Token{}).Where("id = ?", minted.ID).Count(&count).Error)
	require.Equal(s.T(), int64(1), count)
}

func (s *OIDCFederationTestSuite) TestDeletePolicyRevokesIssuedTokens() {
	idp := newFakeIDP(s.T())
	policy := s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:ref:refs/heads/main"})
	minted := s.issueFederatedTokenForPolicy(idp, "repo:acme/app:ref:refs/heads/main")

	rr := s.makeRequest(http.MethodDelete, "/v1/oidc/trust-policies/"+policy.ID, nil)
	require.Equal(s.T(), http.StatusNoContent, rr.Code, rr.Body.String())

	var count int64
	require.NoError(s.T(), s.deps.DB.Model(&app.Token{}).Where("id = ?", minted.ID).Count(&count).Error)
	require.Zero(s.T(), count)
}

func (s *OIDCFederationTestSuite) TestExchangeIssuesToken() {
	idp := newFakeIDP(s.T())
	policy := s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:ref:refs/heads/main"})

	token := idp.signToken(s.T(), jwt.MapClaims{"sub": "repo:acme/app:ref:refs/heads/main"})

	rr := s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{
		OrgID: s.testOrg.ID,
		Token: token,
	})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())

	var resp ExchangeOIDCTokenResponse
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	require.True(s.T(), resp.Authenticated)
	require.NotEmpty(s.T(), resp.Token)
	require.Equal(s.T(), policy.ID, resp.TrustPolicyID)
	require.Equal(s.T(), string(app.RoleTypeOrgReadOnly), resp.Role)

	var minted app.Token
	require.NoError(s.T(), s.deps.DB.Where(app.Token{Token: resp.Token}).First(&minted).Error)
	require.Equal(s.T(), app.TokenTypeFederated, minted.TokenType)
	require.Equal(s.T(), policy.ServiceAccountID, minted.AccountID)
	require.Equal(s.T(), s.testOrg.ID, minted.OrgID)
	require.WithinDuration(s.T(), minted.IssuedAt.Add(time.Duration(app.OIDCTrustPolicyDefaultTokenDuration)*time.Second), minted.ExpiresAt, 2*time.Second)

	var updated app.OIDCTrustPolicy
	require.NoError(s.T(), s.deps.DB.Where("id = ?", policy.ID).First(&updated).Error)
	require.NotNil(s.T(), updated.LastUsedAt)
}

func (s *OIDCFederationTestSuite) TestExchangeRejectsReplayedToken() {
	idp := newFakeIDP(s.T())
	s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:ref:refs/heads/main"})

	token := idp.signToken(s.T(), jwt.MapClaims{
		"sub": "repo:acme/app:ref:refs/heads/main",
		"jti": "jti-replay-test",
	})

	rr := s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: token})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())

	var resp ExchangeOIDCTokenResponse
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	require.True(s.T(), resp.Authenticated)

	rr = s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: token})
	require.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())
	require.Equal(s.T(), int64(1), s.federatedTokenCount())
}

func (s *OIDCFederationTestSuite) TestExchangeRejectsReplayedTokenWithoutJTI() {
	idp := newFakeIDP(s.T())
	s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:ref:refs/heads/main"})

	issuedAt := time.Now().Add(-time.Minute).Unix()
	token := idp.signToken(s.T(), jwt.MapClaims{
		"sub": "repo:acme/app:ref:refs/heads/main",
		"iat": issuedAt,
	})

	rr := s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: token})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())

	rr = s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: token})
	require.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())
	require.Equal(s.T(), int64(1), s.federatedTokenCount())

	other := idp.signToken(s.T(), jwt.MapClaims{
		"sub": "repo:acme/app:ref:refs/heads/main",
		"iat": issuedAt + 1,
	})
	require.NotEqual(s.T(), token, other)

	rr = s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: other})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(s.T(), int64(2), s.federatedTokenCount())
}

func (s *OIDCFederationTestSuite) TestExchangeRejections() {
	idp := newFakeIDP(s.T())
	policy := s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:ref:refs/heads/main"})

	matching := jwt.MapClaims{"sub": "repo:acme/app:ref:refs/heads/main"}

	s.Run("unmatched sub", func() {
		token := idp.signToken(s.T(), jwt.MapClaims{"sub": "repo:evil/app:ref:refs/heads/main"})
		rr := s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: token})
		require.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())
	})

	s.Run("wrong org", func() {
		token := idp.signToken(s.T(), matching)
		rr := s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: "orgdoesnotexist", Token: token})
		require.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())
	})

	s.Run("wrong audience", func() {
		token := idp.signToken(s.T(), jwt.MapClaims{"sub": "repo:acme/app:ref:refs/heads/main", "aud": "someone-else"})
		rr := s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: token})
		require.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())
	})

	s.Run("missing fields", func() {
		rr := s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID})
		require.Equal(s.T(), http.StatusBadRequest, rr.Code, rr.Body.String())
	})

	s.Run("disabled policy", func() {
		disabled := false
		rr := s.makeRequest(http.MethodPatch, "/v1/oidc/trust-policies/"+policy.ID, UpdateOIDCTrustPolicyRequest{Enabled: &disabled})
		require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())

		token := idp.signToken(s.T(), matching)
		rr = s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: token})
		require.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())
	})
}

func (s *OIDCFederationTestSuite) federatedTokenCount() int64 {
	var count int64
	require.NoError(s.T(), s.deps.DB.Model(&app.Token{}).
		Where(app.Token{OrgID: s.testOrg.ID, TokenType: app.TokenTypeFederated}).
		Count(&count).Error)
	return count
}

func (s *OIDCFederationTestSuite) TestExchangeRejectsNonCompactTokens() {
	idp := newFakeIDP(s.T())
	s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:ref:refs/heads/main"})

	signed := idp.signToken(s.T(), jwt.MapClaims{"sub": "repo:attacker/app:ref:refs/heads/main"})

	unsigned, err := json.Marshal(map[string]any{
		"iss": idp.issuer(),
		"aud": "nuon-test",
		"sub": "repo:acme/app:ref:refs/heads/main",
		"exp": time.Now().Add(5 * time.Minute).Unix(),
	})
	require.NoError(s.T(), err)
	dotted := "." + base64.RawURLEncoding.EncodeToString(unsigned) + "."

	tokens := map[string]string{
		"flattened JSON serialization":                toJSONSerialization(s.T(), signed, nil),
		"flattened JSON with dotted unknown property": toJSONSerialization(s.T(), signed, map[string]string{"extra": dotted}),
	}

	for name, token := range tokens {
		s.Run(name, func() {
			rr := s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: token})
			require.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())
			require.Zero(s.T(), s.federatedTokenCount())
		})
	}
}

func (s *OIDCFederationTestSuite) TestExchangeMatchesVerifiedClaims() {
	idp := newFakeIDP(s.T())
	s.createPolicy(idp, map[string]string{
		"sub":        "repo:acme/*:ref:refs/heads/main",
		"repository": "acme/other",
	})

	token := idp.signToken(s.T(), jwt.MapClaims{
		"sub":        "repo:acme/app:ref:refs/heads/main",
		"repository": "acme/app",
	})

	rr := s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: token})
	require.Equal(s.T(), http.StatusUnauthorized, rr.Code, rr.Body.String())
	require.Zero(s.T(), s.federatedTokenCount())
}

func (s *OIDCFederationTestSuite) TestExchangeTrimsSurroundingWhitespace() {
	idp := newFakeIDP(s.T())
	policy := s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:ref:refs/heads/main"})

	token := idp.signToken(s.T(), jwt.MapClaims{"sub": "repo:acme/app:ref:refs/heads/main"})

	rr := s.makeRequest(http.MethodPost, "/v1/oidc/token", ExchangeOIDCTokenRequest{OrgID: s.testOrg.ID, Token: token + "\n"})
	require.Equal(s.T(), http.StatusOK, rr.Code, rr.Body.String())

	var resp ExchangeOIDCTokenResponse
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	require.Equal(s.T(), policy.ID, resp.TrustPolicyID)
}

func (s *OIDCFederationTestSuite) TestNativeTrustPolicyGrantContainment() {
	idp := newFakeIDP(s.T())
	policy := s.createPolicy(idp, map[string]string{"sub": "repo:acme/app:*:*"})
	caller := s.deps.Seeder.CreateAccount(s.ctx, s.T())
	role := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme trust manager", Description: "Trust management only",
		Permissions: []permissions.PermissionRef{permissions.TrustPolicyCreate.Ref(), permissions.TrustPolicyUpdate.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&role).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount,
		PrincipalID: caller.ID, RoleID: role.ID, ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
	require.NoError(s.T(), account.New(account.Params{DB: s.deps.DB}).AddOrgRole(s.ctx, s.testOrg.ID, caller.ID, app.RoleTypeOrgReadOnly))
	s.router = tests.NewTestRouter(tests.RouterOptions{L: s.deps.L, DB: s.deps.DB, TestOrg: s.testOrg, TestAcc: caller, NativeAuth: true})
	require.NoError(s.T(), s.deps.Service.RegisterPublicRoutes(s.router))
	for name, tc := range map[string]struct {
		method string
		path   string
		body   any
		status int
	}{
		"create contained reader":  {http.MethodPost, "/v1/oidc/trust-policies", CreateOIDCTrustPolicyRequest{Name: "acme reader", IssuerURL: idp.issuer(), Audience: "nuon-test", ClaimConditions: map[string]string{"sub": "acme"}}, http.StatusCreated},
		"create escalated admin":   {http.MethodPost, "/v1/oidc/trust-policies", CreateOIDCTrustPolicyRequest{Name: "acme admin", IssuerURL: idp.issuer(), Audience: "nuon-test", ClaimConditions: map[string]string{"sub": "acme"}, Role: string(app.RoleTypeOrgAdmin)}, http.StatusForbidden},
		"update escalated admin":   {http.MethodPatch, "/v1/oidc/trust-policies/" + policy.ID, UpdateOIDCTrustPolicyRequest{Role: string(app.RoleTypeOrgAdmin)}, http.StatusForbidden},
		"update contained subject": {http.MethodPatch, "/v1/oidc/trust-policies/" + policy.ID, UpdateOIDCTrustPolicyRequest{ClaimConditions: map[string]string{"sub": "acme"}}, http.StatusOK},
	} {
		s.Run(name, func() {
			var beforePolicies []app.OIDCTrustPolicy
			var beforeBindings []app.RoleBinding
			var beforeAccounts int64
			require.NoError(s.T(), s.deps.DB.Where(app.OIDCTrustPolicy{OrgID: s.testOrg.ID}).Order("id").Find(&beforePolicies).Error)
			require.NoError(s.T(), s.deps.DB.Where(app.RoleBinding{OrgID: s.testOrg.ID}).Order("id").Find(&beforeBindings).Error)
			require.NoError(s.T(), s.deps.DB.Model(&app.Account{}).Count(&beforeAccounts).Error)
			rr := s.makeRequest(tc.method, tc.path, tc.body)
			require.Equal(s.T(), tc.status, rr.Code, rr.Body.String())
			if tc.status == http.StatusForbidden {
				var afterPolicies []app.OIDCTrustPolicy
				var afterBindings []app.RoleBinding
				var afterAccounts int64
				require.NoError(s.T(), s.deps.DB.Where(app.OIDCTrustPolicy{OrgID: s.testOrg.ID}).Order("id").Find(&afterPolicies).Error)
				require.NoError(s.T(), s.deps.DB.Where(app.RoleBinding{OrgID: s.testOrg.ID}).Order("id").Find(&afterBindings).Error)
				require.NoError(s.T(), s.deps.DB.Model(&app.Account{}).Count(&afterAccounts).Error)
				require.Equal(s.T(), beforePolicies, afterPolicies)
				require.Equal(s.T(), beforeBindings, afterBindings)
				require.Equal(s.T(), beforeAccounts, afterAccounts)
			}
		})
	}
}
