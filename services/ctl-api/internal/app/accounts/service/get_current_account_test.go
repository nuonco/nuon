package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

// ---------------------------------------------------------------------------
// Success: basic account retrieval
// ---------------------------------------------------------------------------

func (s *AccountsServiceTestSuite) TestGetCurrentAccountSuccess() {
	rr := s.makeRequest(http.MethodGet, "/v1/account", nil)

	if rr.Code != http.StatusOK {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	require.Equal(s.T(), http.StatusOK, rr.Code)

	var response app.Account
	err := json.Unmarshal(rr.Body.Bytes(), &response)
	require.NoError(s.T(), err)

	assert.Equal(s.T(), s.testAcc.ID, response.ID)
	assert.Equal(s.T(), s.testAcc.Email, response.Email)
	assert.Equal(s.T(), s.testAcc.Subject, response.Subject)
	assert.Equal(s.T(), s.testAcc.AccountType, response.AccountType)
	assert.NotZero(s.T(), response.CreatedAt)
	assert.NotZero(s.T(), response.UpdatedAt)

	// Verify computed fields are present in the JSON response
	var raw map[string]interface{}
	err = json.Unmarshal(rr.Body.Bytes(), &raw)
	require.NoError(s.T(), err)

	_, hasOrgIDs := raw["org_ids"]
	assert.True(s.T(), hasOrgIDs, "response should include org_ids field")

	_, hasPermissions := raw["permissions"]
	assert.True(s.T(), hasPermissions, "response should include permissions field")

	_, hasRoles := raw["roles"]
	assert.True(s.T(), hasRoles, "response should include roles field")
}

// ---------------------------------------------------------------------------
// Success: identities are NOT leaked in the account response
// ---------------------------------------------------------------------------

func (s *AccountsServiceTestSuite) TestGetCurrentAccountDoesNotLeakIdentities() {
	// Create an identity for the account
	identity := app.AccountIdentity{
		AccountID:    s.testAcc.ID,
		ProviderType: app.ProviderTypeGoogle,
		Sub:          fmt.Sprintf("google-oauth2|leak-%s", s.testAcc.ID),
		Name:         "Test User",
		Picture:      "https://example.com/photo.jpg",
	}
	err := s.service.DB.WithContext(s.ctx).Create(&identity).Error
	require.NoError(s.T(), err)

	rr := s.makeRequest(http.MethodGet, "/v1/account", nil)
	require.Equal(s.T(), http.StatusOK, rr.Code)

	// Parse as raw JSON to verify identities field is not present
	var raw map[string]interface{}
	err = json.Unmarshal(rr.Body.Bytes(), &raw)
	require.NoError(s.T(), err)

	// Account model has `json:"-"` on Identities, so it should not appear
	_, hasIdentities := raw["identities"]
	assert.False(s.T(), hasIdentities, "GET /v1/account should not include identities")
}

func (s *AccountsServiceTestSuite) TestNativeAccountSelfAdmission() {
	t := s.T()
	client := s.service.AccountsService
	require.NoError(t, client.authzClient.CreateOrgRoles(s.ctx, s.testOrg.ID))
	require.NoError(t, client.authzClient.AddAccountOrgRole(s.ctx, app.RoleTypeOrgAdmin, s.testOrg.ID, s.testAcc.ID))
	other := s.service.Seeder.CreateAccount(s.ctx, t)
	token := s.service.Seeder.CreateToken(s.ctx, t, s.testAcc, time.Now().Add(time.Hour))
	readOnly := s.service.Seeder.CreateToken(s.ctx, t, s.testAcc, time.Now().Add(time.Hour))
	require.NoError(t, s.service.DB.Model(readOnly).Updates(map[string]any{"token_type": app.TokenTypeOAuth, "role": string(app.RoleTypeOrgReadOnly)}).Error)
	router := tests.NewTestRouter(tests.RouterOptions{L: s.service.L, DB: s.service.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(s.service.L).Handler(),
		authmw.New(authmw.Params{L: s.service.L, DB: s.service.DB, AcctClient: client.acctClient, MW: s.service.MW}).Handler(),
		orgmw.New(orgmw.Params{DB: s.service.DB, AuthzClient: client.authzClient}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	require.NoError(t, client.RegisterPublicRoutes(router))
	for name, tc := range map[string]struct {
		method, path, bearer, body string
		status                     int
	}{
		"account without native membership": {"GET", "/v1/account", token.Token, "", 200},
		"identity without selected org":     {"GET", "/v1/auth/me", token.Token, "", 200},
		"validate credential":               {"GET", "/v1/auth/validate", token.Token, "", 200},
		"journeys without org":              {"GET", "/v1/account/user-journeys", token.Token, "", 200},
		"invalid credential":                {"GET", "/v1/account", "invalid", "", 401},
		"missing credential":                {"GET", "/v1/account", "", "", 401},
		"read-only cannot write":            {"POST", "/v1/account/user-journeys", readOnly.Token, `{"name":"denied","title":"Denied","steps":[]}`, 403},
		"journey belongs to caller":         {"POST", "/v1/account/user-journeys", token.Token, `{"name":"native","title":"Native","steps":[],"account_id":"` + other.ID + `"}`, 201},
		"legacy admin does not grant org":   {"GET", "/v1/account/static-tokens", token.Token, "", 403},
	} {
		s.Run(name, func() {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.bearer != "" {
				req.Header.Set("Authorization", "Bearer "+tc.bearer)
			}
			req.Header.Set("Content-Type", "application/json")
			if tc.path == "/v1/account/static-tokens" {
				req.Header.Set("X-Nuon-Org-ID", s.testOrg.ID)
			}
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			require.Equal(s.T(), tc.status, rr.Code, rr.Body.String())
			if tc.status == 200 && (tc.path == "/v1/account" || tc.path == "/v1/auth/me") {
				var acct app.Account
				require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &acct))
				require.Equal(s.T(), s.testAcc.ID, acct.ID)
				require.Empty(s.T(), acct.OrgIDs)
				require.Empty(s.T(), acct.Roles)
				require.Empty(s.T(), acct.AllPermissions)
			}
		})
	}
	var stored, untouched app.Account
	require.NoError(t, s.service.DB.Where(app.Account{ID: s.testAcc.ID}).Take(&stored).Error)
	require.NoError(t, s.service.DB.Where(app.Account{ID: other.ID}).Take(&untouched).Error)
	require.Len(t, stored.UserJourneys, 1)
	require.Equal(t, "native", stored.UserJourneys[0].Name)
	require.Empty(t, untouched.UserJourneys)

	adminOrg := s.service.Seeder.CreateOrg(s.ctx, t)
	readerOrg := s.service.Seeder.CreateOrg(s.ctx, t)
	for orgID, role := range map[string]app.RoleType{adminOrg.ID: app.RoleTypeOrgAdmin, readerOrg.ID: app.RoleTypeOrgReadOnly} {
		require.NoError(t, client.authzClient.EnsureStandardRoles(s.ctx, orgID))
		require.NoError(t, client.acctClient.AddOrgRole(s.ctx, orgID, s.testAcc.ID, role))
	}
	for _, path := range []string{"/v1/account", "/v1/auth/me"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token.Token)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		var acct app.Account
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &acct))
		require.ElementsMatch(t, []string{adminOrg.ID, readerOrg.ID}, acct.OrgIDs)
		require.Len(t, acct.RoleBindings, 2)
		require.Len(t, acct.Roles, 2)
		labels := map[string]app.RoleType{}
		for _, role := range acct.Roles {
			labels[role.OrgID.String] = role.RoleType
		}
		require.Equal(t, map[string]app.RoleType{adminOrg.ID: app.RoleTypeOrgAdmin, readerOrg.ID: app.RoleTypeOrgReadOnly}, labels)
		require.Empty(t, acct.AllPermissions)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/account/user-journeys", strings.NewReader(`{"name":"after-grant","title":"After grant","steps":[]}`))
	request.Header.Set("Authorization", "Bearer "+token.Token)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var legacyRoles int64
	require.NoError(t, s.service.DB.Model(&app.AccountRole{}).Where(app.AccountRole{AccountID: s.testAcc.ID}).Count(&legacyRoles).Error)
	require.EqualValues(t, 1, legacyRoles, "display labels must not create legacy assignments")
}
