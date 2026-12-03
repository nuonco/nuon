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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	orgcreated "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/signals/created"
	orgprovision "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/signals/provision"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

// CreateOrgTestSuite is the testify suite for create org endpoint.
type CreateOrgTestSuite struct {
	tests.BaseDBTestSuite

	app         *fxtest.App
	service     TestService
	router      *gin.Engine
	testAcc     *app.Account
	orgsService *service
	bearer      string
}

func TestCreateOrgSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}

	suite.Run(t, new(CreateOrgTestSuite))
}

func (s *CreateOrgTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)

	options := append(
		tests.CtlApiFXOptionsWithMocks(tests.TestOpts{
			T:     s.T(),
			Mocks: &tests.TestMocks{MockTC: newPermissiveTemporalMock(s.T())},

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

func (s *CreateOrgTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()
	s.setupTestData()

	tests.ClearQueueSignals(s.T(), s.service.DB)

	s.bearer = s.service.Seeder.CreateToken(s.T().Context(), s.T(), s.testAcc, time.Now().Add(time.Hour)).Token
	s.router = orgBearerRouter(s.T(), s.orgsService)
}

func (s *CreateOrgTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *CreateOrgTestSuite) setupTestData() {
	ctx := context.Background()
	_, s.testAcc = s.service.Seeder.EnsureAccount(ctx, s.T())
}

func (s *CreateOrgTestSuite) makeRequest(method, path string, body interface{}) *httptest.ResponseRecorder {
	var reqBody *bytes.Buffer
	if body != nil {
		jsonBytes, err := json.Marshal(body)
		require.NoError(s.T(), err)
		reqBody = bytes.NewBuffer(jsonBytes)
	} else {
		reqBody = bytes.NewBuffer([]byte{})
	}

	req, err := http.NewRequest(method, path, reqBody)
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.bearer)

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}

func (s *CreateOrgTestSuite) TestCreateOrg() {
	// Generate unique names for each test case to avoid cross-run collisions
	minimalName := fmt.Sprintf("test-org-minimal-%s", domains.NewOrgID()[:8])
	sandboxName := fmt.Sprintf("test-org-sandbox-%s", domains.NewOrgID()[:8])
	notificationsName := fmt.Sprintf("test-org-notifications-%s", domains.NewOrgID()[:8])

	testCases := []struct {
		name           string
		request        CreateOrgRequest
		expectedStatus int
		validateFunc   func(*app.Org)
		validateSignal bool
	}{
		{
			name: "successfully creates org with minimal data",
			request: CreateOrgRequest{
				Name: minimalName,
			},
			expectedStatus: http.StatusCreated,
			validateFunc: func(org *app.Org) {
				require.Equal(s.T(), minimalName, org.Name)
				// OrgType has json:"-" tag, so it's not returned in API response
				// Check database record instead
				var dbOrg app.Org
				err := s.service.DB.First(&dbOrg, "id = ?", org.ID).Error
				require.NoError(s.T(), err)
				require.Equal(s.T(), app.OrgTypeDefault, dbOrg.OrgType)
				require.False(s.T(), org.SandboxMode)
				require.NotEmpty(s.T(), org.ID)
				require.NotEmpty(s.T(), org.CreatedByID)
				require.Equal(s.T(), s.testAcc.ID, org.CreatedByID)

				// Cleanup
				s.T().Cleanup(func() {
					s.service.DB.Unscoped().Delete(&app.Org{}, "id = ?", org.ID)
				})
			},
			validateSignal: true,
		},
		{
			name: "successfully creates org with sandbox mode",
			request: CreateOrgRequest{
				Name:           sandboxName,
				UseSandboxMode: true,
			},
			expectedStatus: http.StatusCreated,
			validateFunc: func(org *app.Org) {
				require.Equal(s.T(), sandboxName, org.Name)
				// OrgType has json:"-" tag, so it's not returned in API response
				// Check database record instead
				var dbOrg app.Org
				err := s.service.DB.First(&dbOrg, "id = ?", org.ID).Error
				require.NoError(s.T(), err)
				require.Equal(s.T(), app.OrgTypeSandbox, dbOrg.OrgType)
				require.True(s.T(), org.SandboxMode)

				// Cleanup
				s.T().Cleanup(func() {
					s.service.DB.Unscoped().Delete(&app.Org{}, "id = ?", org.ID)
				})
			},
			validateSignal: true,
		},
		{
			name: "successfully creates org with notifications config",
			request: CreateOrgRequest{
				Name: notificationsName,
			},
			expectedStatus: http.StatusCreated,
			validateFunc: func(org *app.Org) {
				require.Equal(s.T(), notificationsName, org.Name)

				// Verify notifications config was created
				var notifConfig app.NotificationsConfig
				err := s.service.DB.Where("owner_id = ?", org.ID).First(&notifConfig).Error
				require.NoError(s.T(), err)
				require.Equal(s.T(), org.ID, notifConfig.OrgID)
				require.True(s.T(), notifConfig.EnableSlackNotifications)
				require.True(s.T(), notifConfig.EnableEmailNotifications)

				// Cleanup
				s.T().Cleanup(func() {
					s.service.DB.Unscoped().Delete(&app.Org{}, "id = ?", org.ID)
				})
			},
			validateSignal: true,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			tests.ClearQueueSignals(s.T(), s.service.DB)

			// Make request
			rr := s.makeRequest(http.MethodPost, "/v1/orgs", tc.request)

			if rr.Code != tc.expectedStatus {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			}
			require.Equal(s.T(), tc.expectedStatus, rr.Code)

			// Parse response
			var response app.Org
			err := json.Unmarshal(rr.Body.Bytes(), &response)
			if err != nil {
				s.T().Logf("Unmarshal error. Body: %s", rr.Body.String())
			}
			require.NoError(s.T(), err)

			// Verify org exists in database
			var dbOrg app.Org
			err = s.service.DB.First(&dbOrg, "id = ?", response.ID).Error
			require.NoError(s.T(), err)
			require.Equal(s.T(), tc.request.Name, dbOrg.Name)

			// Run validation
			if tc.validateFunc != nil {
				tc.validateFunc(&response)
			}

			// Validate signals were sent
			if tc.validateSignal {
				signals := tests.GetQueueSignals(s.T(), s.service.DB)
				require.GreaterOrEqual(s.T(), len(signals), 2, "expected at least org created and provision signals")

				foundCreated := false
				foundProvision := false
				for _, qs := range signals {
					if qs.Type == orgcreated.SignalType {
						foundCreated = true
					} else if qs.Type == orgprovision.SignalType {
						foundProvision = true
					}
				}

				assert.True(s.T(), foundCreated, "expected org-created signal")
				assert.True(s.T(), foundProvision, "expected org-provision signal")
			}
		})
	}
}

func (s *CreateOrgTestSuite) TestCreateOrgValidation() {
	testCases := []struct {
		name           string
		request        CreateOrgRequest
		expectedStatus int
	}{
		{
			name: "fails with empty name",
			request: CreateOrgRequest{
				Name: "",
			},
			expectedStatus: http.StatusBadRequest,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			// Make request
			rr := s.makeRequest(http.MethodPost, "/v1/orgs", tc.request)

			require.Equal(s.T(), tc.expectedStatus, rr.Code)

			// No signals should be sent on validation failure
			signals := tests.GetQueueSignals(s.T(), s.service.DB)
			assert.Len(s.T(), signals, 0)
		})
	}
}

func (s *CreateOrgTestSuite) TestCreateOrgServiceAccountRestriction() {
	// Create service account
	serviceAccID := domains.NewAccountID()
	serviceAcc := &app.Account{
		ID:          serviceAccID,
		Email:       fmt.Sprintf("%s@test.nuon.co", serviceAccID),
		Subject:     "service-subject",
		AccountType: app.AccountTypeService,
	}
	err := s.service.DB.Create(serviceAcc).Error
	require.NoError(s.T(), err)
	s.T().Cleanup(func() {
		s.service.DB.Unscoped().Delete(&app.Account{}, "id = ?", serviceAcc.ID)
	})

	// Create router with service account context
	router := tests.NewTestRouter(tests.RouterOptions{
		NativeAuth: true,
		L:          s.service.L,
		DB:         s.service.DB,
		TestAcc:    serviceAcc,
	})
	err = s.orgsService.RegisterPublicRoutes(router)
	require.NoError(s.T(), err)

	// Make request
	request := CreateOrgRequest{
		Name: fmt.Sprintf("service-org-%s", domains.NewOrgID()[:8]),
	}
	jsonBytes, err := json.Marshal(request)
	require.NoError(s.T(), err)

	req, err := http.NewRequest(http.MethodPost, "/v1/orgs", bytes.NewBuffer(jsonBytes))
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	// Should fail for service accounts
	require.Equal(s.T(), http.StatusBadRequest, rr.Code)
	require.Contains(s.T(), rr.Body.String(), "not allowed to create new orgs")
}

func (s *CreateOrgTestSuite) TestCreateOrgFederatedTokenRestriction() {
	router := tests.NewTestRouter(tests.RouterOptions{
		NativeAuth: true,
		L:          s.service.L,
		DB:         s.service.DB,
		TestAcc:    s.testAcc,
		AdditionalMiddlewares: []gin.HandlerFunc{
			func(c *gin.Context) {
				cctx.SetTokenTypeGinContext(c, app.TokenTypeFederated)
				c.Next()
			},
		},
	})
	require.NoError(s.T(), s.orgsService.RegisterPublicRoutes(router))

	name := fmt.Sprintf("federated-org-%s", domains.NewOrgID()[:8])
	jsonBytes, err := json.Marshal(CreateOrgRequest{Name: name})
	require.NoError(s.T(), err)
	req, err := http.NewRequest(http.MethodPost, "/v1/orgs", bytes.NewBuffer(jsonBytes))
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	require.Equal(s.T(), http.StatusForbidden, rr.Code)
	require.Contains(s.T(), rr.Body.String(), "federated tokens cannot create organizations")

	var count int64
	require.NoError(s.T(), s.service.DB.Model(&app.Org{}).Unscoped().Where(app.Org{Name: name}).Count(&count).Error)
	require.Zero(s.T(), count)
}

func (s *CreateOrgTestSuite) TestCreateOrgCreatesAdminBinding() {
	request := CreateOrgRequest{
		Name: fmt.Sprintf("test-org-roles-%s", domains.NewOrgID()[:8]),
	}

	tests.ClearQueueSignals(s.T(), s.service.DB)

	// Make request with account context
	ctx := context.Background()
	ctx = cctx.SetAccountContext(ctx, s.testAcc)

	rr := s.makeRequest(http.MethodPost, "/v1/orgs", request)

	require.Equal(s.T(), http.StatusCreated, rr.Code)

	// Parse response
	var response app.Org
	err := json.Unmarshal(rr.Body.Bytes(), &response)
	require.NoError(s.T(), err)
	s.T().Cleanup(func() {
		s.service.DB.Unscoped().Delete(&app.Org{}, "id = ?", response.ID)
	})

	var legacyRoles int64
	require.NoError(s.T(), s.service.DB.Model(&app.Role{}).Where(app.Role{OrgID: generics.NewNullString(response.ID)}).Count(&legacyRoles).Error)
	require.Zero(s.T(), legacyRoles)
	var bindings []app.RoleBinding
	require.NoError(s.T(), s.service.DB.Where(app.RoleBinding{OrgID: response.ID}).Find(&bindings).Error)
	require.Len(s.T(), bindings, 1)
	require.Equal(s.T(), s.testAcc.ID, bindings[0].PrincipalID)
	var definition app.RoleDefinition
	require.NoError(s.T(), s.service.DB.Where(app.RoleDefinition{ID: bindings[0].RoleID, OrgID: response.ID}).Take(&definition).Error)
	require.Equal(s.T(), generics.ToPtr(roles.OrgAdmin), definition.SystemKey)
	var definitions int64
	require.NoError(s.T(), s.service.DB.Model(&app.RoleDefinition{}).Where(app.RoleDefinition{OrgID: response.ID}).Count(&definitions).Error)
	require.EqualValues(s.T(), len(roles.Definitions()), definitions)
	require.Equal(s.T(), permissions.KindOrg, bindings[0].ScopeKind)
	require.Equal(s.T(), response.ID, bindings[0].ScopeID)
	require.Equal(s.T(), app.BindingSourceCustomer, bindings[0].Source)

	listed := s.makeRequest(http.MethodGet, "/v1/orgs", nil)
	require.Equal(s.T(), http.StatusOK, listed.Code, listed.Body.String())
	var orgs []app.Org
	require.NoError(s.T(), json.Unmarshal(listed.Body.Bytes(), &orgs))
	require.Len(s.T(), orgs, 1)
	require.Equal(s.T(), response.ID, orgs[0].ID)
	req := httptest.NewRequest(http.MethodGet, "/v1/orgs/current", nil)
	req.Header.Set("Authorization", "Bearer "+s.bearer)
	req.Header.Set("X-Nuon-Org-ID", response.ID)
	selected := httptest.NewRecorder()
	s.router.ServeHTTP(selected, req)
	require.Equal(s.T(), http.StatusOK, selected.Code, selected.Body.String())
	var current app.Org
	require.NoError(s.T(), json.Unmarshal(selected.Body.Bytes(), &current))
	require.Equal(s.T(), response.ID, current.ID)
}

func (s *CreateOrgTestSuite) TestCreateOrgIntegrationAccountType() {
	// Create integration account
	integrationAccID := domains.NewAccountID()
	integrationAcc := &app.Account{
		ID:          integrationAccID,
		Email:       fmt.Sprintf("%s@test.nuon.co", integrationAccID),
		Subject:     "integration-subject",
		AccountType: app.AccountTypeIntegration,
	}
	err := s.service.DB.Create(integrationAcc).Error
	require.NoError(s.T(), err)
	s.T().Cleanup(func() {
		s.service.DB.Unscoped().Delete(&app.Account{}, "id = ?", integrationAcc.ID)
	})

	// Create router with integration account context
	router := tests.NewTestRouter(tests.RouterOptions{
		NativeAuth: true,
		L:          s.service.L,
		DB:         s.service.DB,
		TestAcc:    integrationAcc,
	})
	err = s.orgsService.RegisterPublicRoutes(router)
	require.NoError(s.T(), err)

	// Make request
	request := CreateOrgRequest{
		Name: fmt.Sprintf("integration-org-%s", domains.NewOrgID()[:8]),
	}
	jsonBytes, err := json.Marshal(request)
	require.NoError(s.T(), err)

	req, err := http.NewRequest(http.MethodPost, "/v1/orgs", bytes.NewBuffer(jsonBytes))
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")

	tests.ClearQueueSignals(s.T(), s.service.DB)

	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	require.Equal(s.T(), http.StatusCreated, rr.Code)

	// Parse response
	var response app.Org
	err = json.Unmarshal(rr.Body.Bytes(), &response)
	require.NoError(s.T(), err)
	s.T().Cleanup(func() {
		s.service.DB.Unscoped().Delete(&app.Org{}, "id = ?", response.ID)
	})

	// Verify org type is integration (check database since OrgType has json:"-")
	var dbOrg app.Org
	err = s.service.DB.First(&dbOrg, "id = ?", response.ID).Error
	require.NoError(s.T(), err)
	require.Equal(s.T(), app.OrgTypeIntegration, dbOrg.OrgType)
}

func (s *CreateOrgTestSuite) TestCreateOrgDuplicateName() {
	// Create first org
	ctx := context.Background()
	ctx = cctx.SetAccountContext(ctx, s.testAcc)

	dupName := fmt.Sprintf("duplicate-org-%s", domains.NewOrgID()[:8])
	existingOrg := &app.Org{
		ID:          domains.NewOrgID(),
		Name:        dupName,
		SandboxMode: true,
		NotificationsConfig: app.NotificationsConfig{
			InternalSlackWebhookURL: "https://hooks.slack.com/test",
		},
	}
	err := s.service.DB.WithContext(ctx).Create(existingOrg).Error
	require.NoError(s.T(), err)
	s.T().Cleanup(func() {
		s.service.DB.Unscoped().Delete(&app.Org{}, "id = ?", existingOrg.ID)
	})

	// Try to create org with same name
	request := CreateOrgRequest{
		Name: dupName,
	}

	rr := s.makeRequest(http.MethodPost, "/v1/orgs", request)

	// Should fail with conflict/error
	require.Equal(s.T(), http.StatusConflict, rr.Code)
	s.T().Logf("Duplicate org creation status: %d, Body: %s", rr.Code, rr.Body.String())
}

func (s *CreateOrgTestSuite) TestCreateOrgWithoutAccountContext() {
	// Create router without account context
	router := tests.NewTestRouter(tests.RouterOptions{
		L:  s.service.L,
		DB: s.service.DB,
		// TestAcc intentionally omitted
	})

	err := s.orgsService.RegisterPublicRoutes(router)
	require.NoError(s.T(), err)

	request := CreateOrgRequest{
		Name: fmt.Sprintf("no-context-org-%s", domains.NewOrgID()[:8]),
	}
	jsonBytes, err := json.Marshal(request)
	require.NoError(s.T(), err)

	req, err := http.NewRequest(http.MethodPost, "/v1/orgs", bytes.NewBuffer(jsonBytes))
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	require.Equal(s.T(), http.StatusForbidden, rr.Code, "should not successfully create org without account context")
	s.T().Logf("Status without account context: %d, Body: %s", rr.Code, rr.Body.String())
}
