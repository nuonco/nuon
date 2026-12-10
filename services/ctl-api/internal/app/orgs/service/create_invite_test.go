package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	accountshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/accounts/helpers"
	orgshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/helpers"
	orginvitecreated "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/signals/invite_created"
	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

// CreateOrgInviteTestService holds all fx-injected dependencies for create org invite tests.
type CreateOrgInviteTestService struct {
	fx.In

	DB              *gorm.DB `name:"psql"`
	CHDB            *gorm.DB `name:"ch"`
	V               *validator.Validate
	L               *zap.Logger
	OrgsHelpers     *orgshelpers.Helpers
	RunnersHelpers  *runnershelpers.Helpers
	AccountsHelpers *accountshelpers.Helpers
	Seeder          *testseed.Seeder
	AuthzClient     *authz.Client
}

// CreateOrgInviteTestSuite is the testify suite for create org invite endpoint.
type CreateOrgInviteTestSuite struct {
	tests.BaseDBTestSuite

	app         *fxtest.App
	service     CreateOrgInviteTestService
	router      *gin.Engine
	testOrg     *app.Org
	testAcc     *app.Account
	orgsService *service
	bearer      string
}

func TestCreateOrgInviteSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}

	suite.Run(t, new(CreateOrgInviteTestSuite))
}

func (s *CreateOrgInviteTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)

	options := append(
		tests.CtlApiFXOptionsWithMocks(tests.TestOpts{
			T: s.T(),

			CustomValidator: true,
		}),
		// service under test
		fx.Provide(New),
		fx.Populate(&s.service, &s.orgsService),
	)

	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()

	// Store DB reference for automatic truncation
	s.SetDB(s.service.DB)
}

func (s *CreateOrgInviteTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()
	s.setupTestData()

	tests.ClearQueueSignals(s.T(), s.service.DB)

	s.bearer = s.service.Seeder.CreateToken(s.T().Context(), s.T(), s.testAcc, time.Now().Add(time.Hour)).Token
	s.router = orgBearerRouter(s.T(), s.orgsService)
}

func (s *CreateOrgInviteTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *CreateOrgInviteTestSuite) setupTestData() {
	ctx := context.Background()
	ctx, s.testAcc = s.service.Seeder.EnsureAccount(ctx, s.T())
	_, s.testOrg = s.service.Seeder.EnsureOrg(ctx, s.T())
	createOrgSignalsQueue(s.T(), s.service.DB, s.testAcc, s.testOrg.ID)
	createOrgRoles(s.T(), s.service.AuthzClient, s.testAcc, s.testOrg.ID)
	require.NoError(s.T(), account.New(account.Params{DB: s.service.DB}).AddOrgRole(ctx, s.testOrg.ID, s.testAcc.ID, app.RoleTypeOrgAdmin))
}

func (s *CreateOrgInviteTestSuite) makeRequest(method, path string, body interface{}) *httptest.ResponseRecorder {
	var reqBody *bytes.Buffer
	if body != nil {
		bodyBytes, err := json.Marshal(body)
		require.NoError(s.T(), err)
		reqBody = bytes.NewBuffer(bodyBytes)
	} else {
		reqBody = bytes.NewBuffer([]byte{})
	}

	req, err := http.NewRequest(method, path, reqBody)
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.bearer)
	req.Header.Set("X-Nuon-Org-ID", s.testOrg.ID)

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}

func (s *CreateOrgInviteTestSuite) TestCreateOrgInvite() {
	testCases := []struct {
		name             string
		setupFunc        func() interface{}
		expectedStatus   int
		validateResponse func(*httptest.ResponseRecorder)
		validateSignal   bool
		validateDB       func(*app.OrgInvite)
	}{
		{
			name: "successfully creates invite with valid email",
			setupFunc: func() interface{} {
				testEmail := fmt.Sprintf("invite-%s@test.nuon.co", domains.NewAccountID()[:8])
				return CreateOrgInviteRequest{
					Email: testEmail,
				}
			},
			expectedStatus: http.StatusCreated,
			validateResponse: func(rr *httptest.ResponseRecorder) {
				var invite app.OrgInvite
				err := json.Unmarshal(rr.Body.Bytes(), &invite)
				require.NoError(s.T(), err)

				assert.NotEmpty(s.T(), invite.ID)
				assert.NotEmpty(s.T(), invite.Email)
				assert.Equal(s.T(), app.OrgInviteStatusPending, invite.Status)
				assert.Equal(s.T(), app.RoleTypeOrgAdmin, invite.RoleType)
				assert.Equal(s.T(), s.testOrg.ID, invite.OrgID)
				assert.NotEmpty(s.T(), invite.CreatedByID)
			},
			validateSignal: true,
			validateDB: func(invite *app.OrgInvite) {
				var dbInvite app.OrgInvite
				err := s.service.DB.Where("id = ?", invite.ID).First(&dbInvite).Error
				require.NoError(s.T(), err)

				assert.Equal(s.T(), invite.ID, dbInvite.ID)
				assert.Equal(s.T(), invite.Email, dbInvite.Email)
				assert.Equal(s.T(), app.OrgInviteStatusPending, dbInvite.Status)
				assert.Equal(s.T(), app.RoleTypeOrgAdmin, dbInvite.RoleType)
				assert.Equal(s.T(), s.testOrg.ID, dbInvite.OrgID)
				assert.Equal(s.T(), s.testAcc.ID, dbInvite.CreatedByID)
			},
		},
		{
			name: "validation error when email is empty",
			setupFunc: func() interface{} {
				return CreateOrgInviteRequest{
					Email: "",
				}
			},
			expectedStatus: http.StatusBadRequest,
			validateResponse: func(rr *httptest.ResponseRecorder) {
				body := rr.Body.String()
				assert.Contains(s.T(), body, "email is required")
			},
			validateSignal: false,
		},
		{
			name: "validation error when email is missing from JSON",
			setupFunc: func() interface{} {
				return map[string]string{}
			},
			expectedStatus: http.StatusBadRequest,
			validateResponse: func(rr *httptest.ResponseRecorder) {
				body := rr.Body.String()
				assert.Contains(s.T(), body, "email is required")
			},
			validateSignal: false,
		},
		{
			name: "validation error when email format is invalid - no domain",
			setupFunc: func() interface{} {
				return CreateOrgInviteRequest{
					Email: "invalidemail",
				}
			},
			expectedStatus: http.StatusBadRequest,
			validateResponse: func(rr *httptest.ResponseRecorder) {
				body := rr.Body.String()
				assert.Contains(s.T(), body, "invalid email")
			},
			validateSignal: false,
		},
		{
			name: "validation error when email format is invalid - no @",
			setupFunc: func() interface{} {
				return CreateOrgInviteRequest{
					Email: "invalid.example.com",
				}
			},
			expectedStatus: http.StatusBadRequest,
			validateResponse: func(rr *httptest.ResponseRecorder) {
				body := rr.Body.String()
				assert.Contains(s.T(), body, "invalid email")
			},
			validateSignal: false,
		},
		{
			name: "validation error when email format is invalid - no TLD",
			setupFunc: func() interface{} {
				return CreateOrgInviteRequest{
					Email: "test@domain",
				}
			},
			expectedStatus: http.StatusBadRequest,
			validateResponse: func(rr *httptest.ResponseRecorder) {
				body := rr.Body.String()
				assert.Contains(s.T(), body, "invalid email")
			},
			validateSignal: false,
		},
		{
			name: "validation error when email has spaces",
			setupFunc: func() interface{} {
				return CreateOrgInviteRequest{
					Email: "invalid email@example.com",
				}
			},
			expectedStatus: http.StatusBadRequest,
			validateResponse: func(rr *httptest.ResponseRecorder) {
				body := rr.Body.String()
				assert.Contains(s.T(), body, "invalid email")
			},
			validateSignal: false,
		},
		{
			name: "invalid JSON handling",
			setupFunc: func() interface{} {
				// Return nil to signal we'll send raw invalid JSON
				return nil
			},
			expectedStatus: http.StatusBadRequest,
			validateResponse: func(rr *httptest.ResponseRecorder) {
				body := rr.Body.String()
				// BindJSON returns JSON parsing errors with "invalid character" message
				assert.Contains(s.T(), body, "invalid")
			},
			validateSignal: false,
		},
		{
			name: "accepts valid email with subdomain",
			setupFunc: func() interface{} {
				testEmail := fmt.Sprintf("user-%s@subdomain.test.nuon.co", domains.NewAccountID()[:8])
				return CreateOrgInviteRequest{
					Email: testEmail,
				}
			},
			expectedStatus: http.StatusCreated,
			validateResponse: func(rr *httptest.ResponseRecorder) {
				var invite app.OrgInvite
				err := json.Unmarshal(rr.Body.Bytes(), &invite)
				require.NoError(s.T(), err)
				assert.NotEmpty(s.T(), invite.Email)
			},
			validateSignal: true,
		},
		{
			name: "accepts valid email with plus addressing",
			setupFunc: func() interface{} {
				testEmail := fmt.Sprintf("user+tag-%s@test.nuon.co", domains.NewAccountID()[:8])
				return CreateOrgInviteRequest{
					Email: testEmail,
				}
			},
			expectedStatus: http.StatusCreated,
			validateResponse: func(rr *httptest.ResponseRecorder) {
				var invite app.OrgInvite
				err := json.Unmarshal(rr.Body.Bytes(), &invite)
				require.NoError(s.T(), err)
				assert.NotEmpty(s.T(), invite.Email)
			},
			validateSignal: true,
		},
		{
			name: "accepts valid email with dots and numbers",
			setupFunc: func() interface{} {
				testEmail := fmt.Sprintf("user.name123-%s@test.nuon.co", domains.NewAccountID()[:8])
				return CreateOrgInviteRequest{
					Email: testEmail,
				}
			},
			expectedStatus: http.StatusCreated,
			validateResponse: func(rr *httptest.ResponseRecorder) {
				var invite app.OrgInvite
				err := json.Unmarshal(rr.Body.Bytes(), &invite)
				require.NoError(s.T(), err)
				assert.NotEmpty(s.T(), invite.Email)
			},
			validateSignal: true,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			tests.ClearQueueSignals(s.T(), s.service.DB)

			// Setup test data
			reqBody := tc.setupFunc()

			// Make request
			var rr *httptest.ResponseRecorder
			if tc.name == "invalid JSON handling" {
				// Send invalid JSON for that specific test
				req, err := http.NewRequest(http.MethodPost, "/v1/orgs/current/invites", bytes.NewBufferString("{invalid json}"))
				require.NoError(s.T(), err)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+s.bearer)
				req.Header.Set("X-Nuon-Org-ID", s.testOrg.ID)
				rr = httptest.NewRecorder()
				s.router.ServeHTTP(rr, req)
			} else {
				rr = s.makeRequest(http.MethodPost, "/v1/orgs/current/invites", reqBody)
			}

			if rr.Code != tc.expectedStatus {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			}
			require.Equal(s.T(), tc.expectedStatus, rr.Code)

			// Validate response
			if tc.validateResponse != nil {
				tc.validateResponse(rr)
			}

			// Validate signal was sent (or not sent)
			if tc.validateSignal {
				signals := tests.GetQueueSignals(s.T(), s.service.DB)
				require.Len(s.T(), signals, 1, "expected exactly one signal to be sent")

				signal := signals[0]
				assert.Equal(s.T(), s.testOrg.ID, signal.OwnerID, "signal should be sent to correct org ID")
				assert.Equal(s.T(), orginvitecreated.SignalType, signal.Type, "signal type should be OperationInviteCreated")
			} else {
				signals := tests.GetQueueSignals(s.T(), s.service.DB)
				assert.Len(s.T(), signals, 0, "no signal should be sent for failed validation")
			}

			// Validate database state for successful creations
			if tc.validateDB != nil && rr.Code == http.StatusCreated {
				var invite app.OrgInvite
				err := json.Unmarshal(rr.Body.Bytes(), &invite)
				require.NoError(s.T(), err)

				tc.validateDB(&invite)

				// Cleanup
				s.T().Cleanup(func() {
					s.service.DB.Unscoped().Delete(&app.OrgInvite{}, "id = ?", invite.ID)
				})
			}
		})
	}
}

func (s *CreateOrgInviteTestSuite) TestCreateOrgInvite_SetsCorrectDefaults() {
	// This test specifically validates default values
	testEmail := fmt.Sprintf("defaults-%s@test.nuon.co", domains.NewAccountID()[:8])
	req := CreateOrgInviteRequest{
		Email: testEmail,
	}

	rr := s.makeRequest(http.MethodPost, "/v1/orgs/current/invites", req)
	require.Equal(s.T(), http.StatusCreated, rr.Code)

	var invite app.OrgInvite
	err := json.Unmarshal(rr.Body.Bytes(), &invite)
	require.NoError(s.T(), err)

	// Verify all default values
	assert.Equal(s.T(), app.OrgInviteStatusPending, invite.Status, "status should default to pending")
	assert.Equal(s.T(), app.RoleTypeOrgAdmin, invite.RoleType, "role_type should default to org_admin")
	assert.Equal(s.T(), s.testOrg.ID, invite.OrgID, "org_id should be set from context")
	assert.Equal(s.T(), s.testAcc.ID, invite.CreatedByID, "created_by_id should be set from context")
	assert.NotEmpty(s.T(), invite.ID, "ID should be generated")
	assert.NotZero(s.T(), invite.CreatedAt, "created_at should be set")
	assert.NotZero(s.T(), invite.UpdatedAt, "updated_at should be set")

	// Cleanup
	s.T().Cleanup(func() {
		s.service.DB.Unscoped().Delete(&app.OrgInvite{}, "id = ?", invite.ID)
	})
}

func (s *CreateOrgInviteTestSuite) TestCreateOrgInvite_UniqueConstraint() {
	// Create first invite
	testEmail := fmt.Sprintf("unique-%s@test.nuon.co", domains.NewAccountID()[:8])
	req := CreateOrgInviteRequest{
		Email: testEmail,
	}

	rr1 := s.makeRequest(http.MethodPost, "/v1/orgs/current/invites", req)
	require.Equal(s.T(), http.StatusCreated, rr1.Code)

	var invite1 app.OrgInvite
	err := json.Unmarshal(rr1.Body.Bytes(), &invite1)
	require.NoError(s.T(), err)

	s.T().Cleanup(func() {
		s.service.DB.Unscoped().Delete(&app.OrgInvite{}, "id = ?", invite1.ID)
	})

	// Try to create second invite with same email in same org
	rr2 := s.makeRequest(http.MethodPost, "/v1/orgs/current/invites", req)

	// Should fail due to unique constraint (org_id, email, deleted_at)
	// Stderr middleware automatically returns 409 Conflict for duplicate keys
	assert.Equal(s.T(), http.StatusConflict, rr2.Code)
	body := rr2.Body.String()
	assert.Contains(s.T(), body, "duplicate key")
}

func (s *CreateOrgInviteTestSuite) TestCreateOrgInvite_DifferentOrgsCanInviteSameEmail() {
	// Create second account and org
	acc2ID := domains.NewAccountID()
	acc2 := &app.Account{
		ID:          acc2ID,
		Email:       fmt.Sprintf("%s@test.nuon.co", acc2ID),
		Subject:     acc2ID,
		AccountType: app.AccountTypeAuth0,
	}
	err := s.service.DB.Create(acc2).Error
	require.NoError(s.T(), err)
	s.T().Cleanup(func() {
		s.service.DB.Unscoped().Delete(&app.Account{}, "id = ?", acc2.ID)
	})

	ctx := context.Background()
	ctx = cctx.SetAccountContext(ctx, acc2)
	org2ID := domains.NewOrgID()
	org2 := &app.Org{
		ID:          org2ID,
		Name:        fmt.Sprintf("other-org-%s", org2ID),
		SandboxMode: true,
		NotificationsConfig: app.NotificationsConfig{
			InternalSlackWebhookURL: "https://hooks.slack.com/foo",
		},
	}
	err = s.service.DB.WithContext(ctx).Create(org2).Error
	require.NoError(s.T(), err)
	createOrgSignalsQueue(s.T(), s.service.DB, acc2, org2.ID)
	createOrgRoles(s.T(), s.service.AuthzClient, acc2, org2.ID)
	require.NoError(s.T(), account.New(account.Params{DB: s.service.DB}).AddOrgRole(ctx, org2.ID, acc2.ID, app.RoleTypeOrgAdmin))
	s.T().Cleanup(func() {
		s.service.DB.Unscoped().Delete(&app.Org{}, "id = ?", org2.ID)
	})

	// Create invite in first org
	testEmail := fmt.Sprintf("shared-%s@test.nuon.co", domains.NewAccountID()[:8])
	req := CreateOrgInviteRequest{
		Email: testEmail,
	}
	rr1 := s.makeRequest(http.MethodPost, "/v1/orgs/current/invites", req)
	require.Equal(s.T(), http.StatusCreated, rr1.Code)

	var invite1 app.OrgInvite
	err = json.Unmarshal(rr1.Body.Bytes(), &invite1)
	require.NoError(s.T(), err)
	s.T().Cleanup(func() {
		s.service.DB.Unscoped().Delete(&app.OrgInvite{}, "id = ?", invite1.ID)
	})

	// Create invite in second org with same email (should succeed)
	router2 := tests.NewTestRouter(tests.RouterOptions{
		NativeAuth: true,
		L:          s.service.L,
		DB:         s.service.DB,
		TestOrg:    org2,
		TestAcc:    acc2,
	})
	err = s.orgsService.RegisterPublicRoutes(router2)
	require.NoError(s.T(), err)

	bodyBytes, err := json.Marshal(req)
	require.NoError(s.T(), err)
	req2, err := http.NewRequest(http.MethodPost, "/v1/orgs/current/invites", bytes.NewBuffer(bodyBytes))
	require.NoError(s.T(), err)
	req2.Header.Set("Content-Type", "application/json")

	rr2 := httptest.NewRecorder()
	router2.ServeHTTP(rr2, req2)

	require.Equal(s.T(), http.StatusCreated, rr2.Code, fmt.Sprintf("Body: %s", rr2.Body.String()))

	var invite2 app.OrgInvite
	err = json.Unmarshal(rr2.Body.Bytes(), &invite2)
	require.NoError(s.T(), err)
	assert.Equal(s.T(), testEmail, invite2.Email)
	assert.Equal(s.T(), org2.ID, invite2.OrgID)
	assert.NotEqual(s.T(), invite1.ID, invite2.ID)

	s.T().Cleanup(func() {
		s.service.DB.Unscoped().Delete(&app.OrgInvite{}, "id = ?", invite2.ID)
	})
}

func (s *CreateOrgInviteTestSuite) TestInviteGrantContainment() {
	ctx := cctx.SetOrgContext(cctx.SetAccountContext(context.Background(), s.testAcc), s.testOrg)
	for name, managementOnly := range map[string]bool{"outsider": false, "invite manager without grant authority": true} {
		s.Run(name, func() {
			caller := s.service.Seeder.CreateAccount(ctx, s.T())
			if managementOnly {
				role := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme invite manager", Description: "Invitations only",
					Permissions: []permissions.PermissionRef{permissions.OrgInviteCreate.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
				require.NoError(s.T(), s.service.DB.WithContext(ctx).Create(&role).Error)
				require.NoError(s.T(), s.service.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount,
					PrincipalID: caller.ID, RoleID: role.ID, ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
			}
			router := orgBearerRouter(s.T(), s.orgsService)
			token := s.service.Seeder.CreateToken(ctx, s.T(), caller, time.Now().Add(time.Hour))
			orgReader := []app.OrgInviteBinding{{RoleID: s.standardRoleIDs()[roles.OrgReader], Scope: permissions.BindingScope{Kind: permissions.KindOrg, ID: s.testOrg.ID}}}
			for _, invite := range []CreateOrgInviteRequest{{RoleType: app.RoleTypeOrgAdmin}, {RoleType: app.RoleTypeOrgReadOnly}, {Bindings: orgReader}} {
				invite.Email = domains.NewAccountID() + "@example.com"
				body, err := json.Marshal(invite)
				require.NoError(s.T(), err)
				path := "/v1/orgs/current/invites"
				if invite.Bindings != nil {
					path += "/scoped"
				}
				req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+token.Token)
				req.Header.Set("X-Nuon-Org-ID", s.testOrg.ID)
				rr := httptest.NewRecorder()
				router.ServeHTTP(rr, req)
				require.Equal(s.T(), http.StatusForbidden, rr.Code, rr.Body.String())
			}
			var count int64
			require.NoError(s.T(), s.service.DB.Model(&app.OrgInvite{}).Where(app.OrgInvite{OrgID: s.testOrg.ID, CreatedByID: caller.ID}).Count(&count).Error)
			require.Zero(s.T(), count)
		})
	}
}

func (s *CreateOrgInviteTestSuite) TestNativeInvitationCapabilities() {
	ctx := cctx.SetOrgContext(cctx.SetAccountContext(s.T().Context(), s.testAcc), s.testOrg)
	router := orgBearerRouter(s.T(), s.orgsService)
	for name, tc := range map[string]struct {
		operation permissions.OperationID
		action    string
		foreign   bool
		status    int
	}{
		"read":                 {permissions.OrgInvitesRead, "read", false, http.StatusOK},
		"resend":               {permissions.OrgInviteCreate, "resend", false, http.StatusOK},
		"revoke":               {permissions.OrgInviteRevoke, "revoke", false, http.StatusOK},
		"read cannot resend":   {permissions.OrgInvitesRead, "resend", false, http.StatusForbidden},
		"create cannot revoke": {permissions.OrgInviteCreate, "revoke", false, http.StatusForbidden},
		"revoke cannot read":   {permissions.OrgInviteRevoke, "read", false, http.StatusForbidden},
		"foreign resend":       {permissions.OrgInviteCreate, "resend", true, http.StatusNotFound},
		"foreign revoke":       {permissions.OrgInviteRevoke, "revoke", true, http.StatusNotFound},
	} {
		s.Run(name, func() {
			t := s.T()
			caller := s.service.Seeder.CreateAccount(ctx, t)
			role := app.RoleDefinition{OrgID: s.testOrg.ID, Title: "Acme invitation capability", Description: "One invitation capability",
				Permissions: []permissions.PermissionRef{tc.operation.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
			require.NoError(t, s.service.DB.WithContext(ctx).Create(&role).Error)
			require.NoError(t, s.service.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount,
				PrincipalID: caller.ID, RoleID: role.ID, ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
			inviteOrg := s.testOrg
			if tc.foreign {
				_, inviteOrg = s.service.Seeder.EnsureOrg(ctx, t)
			}
			invite := app.OrgInvite{OrgID: inviteOrg.ID, Email: domains.NewAccountID() + "@example.com", RoleType: app.RoleTypeOrgReadOnly, Status: app.OrgInviteStatusPending}
			require.NoError(t, s.service.DB.WithContext(ctx).Create(&invite).Error)
			beforeSignals := len(tests.GetQueueSignals(t, s.service.DB))
			token := s.service.Seeder.CreateToken(ctx, t, caller, time.Now().Add(time.Hour))
			method, path := http.MethodPost, "/v1/orgs/current/invites/"+invite.ID+"/"+tc.action
			if tc.action == "read" {
				method, path = http.MethodGet, "/v1/orgs/current/invites?limit=100"
			}
			req := httptest.NewRequest(method, path, nil)
			req.Header.Set("Authorization", "Bearer "+token.Token)
			req.Header.Set("X-Nuon-Org-ID", s.testOrg.ID)
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			var stored app.OrgInvite
			require.NoError(t, s.service.DB.Unscoped().Where(app.OrgInvite{ID: invite.ID}).Take(&stored).Error)
			wantStatus := app.OrgInviteStatusPending
			if tc.status == http.StatusOK && tc.action == "revoke" {
				wantStatus = app.OrgInviteStatusRevoked
			}
			require.Equal(t, wantStatus, stored.Status)
			wantSignals := beforeSignals
			if tc.status == http.StatusOK && tc.action == "resend" {
				wantSignals++
			}
			require.Len(t, tests.GetQueueSignals(t, s.service.DB), wantSignals)
			if tc.status == http.StatusOK && tc.action == "read" {
				var response []app.OrgInvite
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
				ids := []string{}
				for _, item := range response {
					require.Equal(t, s.testOrg.ID, item.OrgID)
					ids = append(ids, item.ID)
				}
				require.Contains(t, ids, invite.ID)
			}
		})
	}
}

func (s *CreateOrgInviteTestSuite) standardRoleIDs() map[roles.Key]string {
	ids := map[roles.Key]string{}
	var definitions []app.RoleDefinition
	require.NoError(s.T(), s.service.DB.Where(app.RoleDefinition{OrgID: s.testOrg.ID}).Find(&definitions).Error)
	for _, definition := range definitions {
		if definition.SystemKey != nil {
			ids[*definition.SystemKey] = definition.ID
		}
	}
	return ids
}

func (s *CreateOrgInviteTestSuite) TestCreateNativeOrgInvite() {
	t := s.T()
	ctx := cctx.SetOrgContext(cctx.SetAccountContext(t.Context(), s.testAcc), s.testOrg)
	ids := s.standardRoleIDs()
	acme := s.service.Seeder.CreateApp(ctx, t)
	_, foreignOrg := s.service.Seeder.EnsureOrg(ctx, t)
	foreign := s.service.Seeder.CreateApp(cctx.SetOrgContext(ctx, foreignOrg), t)
	appScope := func(id string) permissions.BindingScope {
		return permissions.BindingScope{Kind: permissions.KindApp, ID: id}
	}
	for name, tc := range map[string]struct {
		roleType app.RoleType
		bindings []app.OrgInviteBinding
		status   int
		code     string
		index    *int
		path     string
	}{
		"app editor at app scope": {bindings: []app.OrgInviteBinding{{RoleID: ids[roles.AppEditor], Scope: appScope(acme.ID)}}, status: http.StatusCreated},
		"role type preset":        {roleType: app.RoleTypeOrgReadOnly, status: http.StatusCreated},
		"unsupported role type":   {roleType: app.RoleTypeInstaller, status: http.StatusBadRequest, code: "invalid_invite"},
		"role type and bindings":  {roleType: app.RoleTypeOrgReadOnly, bindings: []app.OrgInviteBinding{{RoleID: ids[roles.AppEditor], Scope: appScope(acme.ID)}}, status: http.StatusBadRequest, code: "invalid_invite"},
		"empty bindings":          {bindings: []app.OrgInviteBinding{}, status: http.StatusBadRequest, code: "invalid_invite"},
		"scoped missing bindings": {path: "/v1/orgs/current/invites/scoped", status: http.StatusBadRequest, code: "invalid_invite"},
		"legacy rejects bindings": {path: "/v1/orgs/current/invites", bindings: []app.OrgInviteBinding{{RoleID: ids[roles.AppEditor], Scope: appScope(acme.ID)}}, status: http.StatusBadRequest, code: "invalid_invite"},
		"app editor at install scope": {bindings: []app.OrgInviteBinding{{RoleID: ids[roles.AppEditor], Scope: permissions.BindingScope{Kind: permissions.KindInstall, ID: "*"}}},
			status: http.StatusBadRequest, code: "invalid_assignment", index: generics.ToPtr(0)},
		"org admin at app scope": {bindings: []app.OrgInviteBinding{{RoleID: ids[roles.OrgAdmin], Scope: appScope(acme.ID)}},
			status: http.StatusBadRequest, code: "invalid_assignment", index: generics.ToPtr(0)},
		"missing scope": {bindings: []app.OrgInviteBinding{{RoleID: ids[roles.AppEditor]}},
			status: http.StatusBadRequest, code: "invalid_assignment", index: generics.ToPtr(0)},
		"foreign app scope": {bindings: []app.OrgInviteBinding{{RoleID: ids[roles.AppReader], Scope: appScope(acme.ID)}, {RoleID: ids[roles.AppEditor], Scope: appScope(foreign.ID)}},
			status: http.StatusNotFound, code: "scope_not_found", index: generics.ToPtr(1)},
		"workload role": {bindings: []app.OrgInviteBinding{{RoleID: ids[roles.RunnerInstall], Scope: permissions.BindingScope{Kind: permissions.KindInstall, ID: domains.NewInstallID()}}},
			status: http.StatusBadRequest, code: "role_not_assignable", index: generics.ToPtr(0)},
	} {
		s.Run(name, func() {
			tests.ClearQueueSignals(t, s.service.DB)
			email := domains.NewAccountID() + "@example.com"
			path := tc.path
			if path == "" {
				path = "/v1/orgs/current/invites"
				if tc.bindings != nil {
					path += "/scoped"
				}
			}
			rr := s.makeRequest(http.MethodPost, path, CreateOrgInviteRequest{Email: email, RoleType: tc.roleType, Bindings: tc.bindings})
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			var stored []app.OrgInvite
			require.NoError(t, s.service.DB.Where(app.OrgInvite{OrgID: s.testOrg.ID, Email: email}).Find(&stored).Error)
			if tc.status != http.StatusCreated {
				var body account.AccessErrorResponse
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
				require.Equal(t, tc.code, body.Code)
				require.Equal(t, tc.index, body.BindingIndex)
				require.Empty(t, stored)
				require.Empty(t, tests.GetQueueSignals(t, s.service.DB))
				return
			}
			require.Len(t, stored, 1)
			want := tc.bindings
			if want == nil {
				want = []app.OrgInviteBinding{{RoleID: ids[roles.OrgReader], Scope: permissions.BindingScope{Kind: permissions.KindOrg, ID: s.testOrg.ID}}}
			}
			require.Equal(t, tc.roleType, stored[0].RoleType)
			require.Equal(t, want, stored[0].Bindings)
			require.Len(t, tests.GetQueueSignals(t, s.service.DB), 1)
		})
	}
}
