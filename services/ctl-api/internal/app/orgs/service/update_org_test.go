package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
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

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	accountshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/accounts/helpers"
	orgshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/helpers"
	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/types"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

// UpdateOrgTestService holds all fx-injected dependencies for update org tests.
type UpdateOrgTestService struct {
	fx.In

	DB              *gorm.DB `name:"psql"`
	CHDB            *gorm.DB `name:"ch"`
	V               *validator.Validate
	L               *zap.Logger
	OrgsHelpers     *orgshelpers.Helpers
	RunnersHelpers  *runnershelpers.Helpers
	AccountsHelpers *accountshelpers.Helpers
	Seeder          *testseed.Seeder
}

// UpdateOrgTestSuite is the testify suite for update org endpoint.
type UpdateOrgTestSuite struct {
	tests.BaseDBTestSuite

	app         *fxtest.App
	service     UpdateOrgTestService
	router      *gin.Engine
	testOrg     *app.Org
	testAcc     *app.Account
	orgsService *service
}

func TestUpdateOrgSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}

	suite.Run(t, new(UpdateOrgTestSuite))
}

func (s *UpdateOrgTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)

	options := append(
		tests.CtlApiFXOptions(s.T()),
		// service under test
		fx.Provide(New),
		fx.Populate(&s.service, &s.orgsService),
	)

	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()

	// Store DB reference for automatic truncation
	s.SetDB(s.service.DB)
}

func (s *UpdateOrgTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()
	s.setupTestData()

	// Create test router with standard middlewares
	s.router = newOrgAdminTestRouter(s.T(), tests.RouterOptions{
		L:       s.service.L,
		DB:      s.service.DB,
		TestOrg: s.testOrg,
		TestAcc: s.testAcc,
	})

	err := s.orgsService.RegisterPublicRoutes(s.router)
	require.NoError(s.T(), err)
}

func (s *UpdateOrgTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *UpdateOrgTestSuite) setupTestData() {
	ctx := context.Background()
	ctx, s.testAcc = s.service.Seeder.EnsureAccount(ctx, s.T())
	_, s.testOrg = s.service.Seeder.EnsureOrg(ctx, s.T())
}

func (s *UpdateOrgTestSuite) makeRequest(method, path string, body interface{}) *httptest.ResponseRecorder {
	var reqBody *bytes.Buffer
	if body != nil {
		jsonBytes, err := json.Marshal(body)
		require.NoError(s.T(), err)
		reqBody = bytes.NewBuffer(jsonBytes)
	} else {
		reqBody = bytes.NewBuffer(nil)
	}

	req, err := http.NewRequest(method, path, reqBody)
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}

func (s *UpdateOrgTestSuite) TestUpdateOrg() {
	// Generate unique names for each test case to avoid cross-run collisions
	updatedName := fmt.Sprintf("updated-name-%s", domains.NewOrgID()[:8])
	originalName := fmt.Sprintf("original-name-%s", domains.NewOrgID()[:8])
	updatedCurrentOrg := fmt.Sprintf("updated-current-org-%s", domains.NewOrgID()[:8])
	specialCharsName := fmt.Sprintf("Test Org - Production (%s)", domains.NewOrgID()[:8])
	unicodeName := fmt.Sprintf("Org 🚀 %s", domains.NewOrgID()[:8])

	testCases := []struct {
		name           string
		setupFunc      func() *app.Org
		requestBody    interface{}
		expectedStatus int
		validateFunc   func(*app.Org)
	}{
		{
			name: "successfully updates org name",
			setupFunc: func() *app.Org {
				ctx := context.Background()
				ctx = cctx.SetAccountContext(ctx, s.testAcc)

				org := &app.Org{
					ID:          domains.NewOrgID(),
					Name:        originalName,
					SandboxMode: true,
					NotificationsConfig: app.NotificationsConfig{
						InternalSlackWebhookURL: "https://hooks.slack.com/foo",
					},
				}
				err := s.service.DB.WithContext(ctx).Create(org).Error
				require.NoError(s.T(), err)
				s.T().Cleanup(func() {
					s.service.DB.Unscoped().Delete(&app.Org{}, "id = ?", org.ID)
				})

				return org
			},
			requestBody: UpdateOrgRequest{
				Name: updatedName,
			},
			expectedStatus: http.StatusOK,
			validateFunc: func(org *app.Org) {
				// Verify database state
				var dbOrg app.Org
				err := s.service.DB.First(&dbOrg, "id = ?", org.ID).Error
				require.NoError(s.T(), err)
				assert.Equal(s.T(), updatedName, dbOrg.Name)
			},
		},
		{
			name: "validation error when name is empty",
			setupFunc: func() *app.Org {
				return s.testOrg
			},
			requestBody: UpdateOrgRequest{
				Name: "",
			},
			expectedStatus: http.StatusBadRequest,
			validateFunc: func(org *app.Org) {
				// Verify org was NOT updated in database
				var dbOrg app.Org
				err := s.service.DB.First(&dbOrg, "id = ?", s.testOrg.ID).Error
				require.NoError(s.T(), err)
				assert.Equal(s.T(), s.testOrg.Name, dbOrg.Name, "org name should not have changed")
			},
		},
		{
			name: "validation error when name is missing",
			setupFunc: func() *app.Org {
				return s.testOrg
			},
			requestBody: map[string]interface{}{
				// name field intentionally omitted
			},
			expectedStatus: http.StatusBadRequest,
			validateFunc: func(org *app.Org) {
				// Verify org was NOT updated in database
				var dbOrg app.Org
				err := s.service.DB.First(&dbOrg, "id = ?", s.testOrg.ID).Error
				require.NoError(s.T(), err)
				assert.Equal(s.T(), s.testOrg.Name, dbOrg.Name, "org name should not have changed")
			},
		},
		{
			name: "only updates current org not other orgs",
			setupFunc: func() *app.Org {
				ctx := context.Background()
				ctx = cctx.SetAccountContext(ctx, s.testAcc)

				// Create a second org
				otherOrgID := domains.NewOrgID()
				otherOrg := &app.Org{
					ID:          otherOrgID,
					Name:        fmt.Sprintf("other-org-%s", otherOrgID),
					SandboxMode: true,
					NotificationsConfig: app.NotificationsConfig{
						InternalSlackWebhookURL: "https://hooks.slack.com/bar",
					},
				}
				err := s.service.DB.WithContext(ctx).Create(otherOrg).Error
				require.NoError(s.T(), err)
				s.T().Cleanup(func() {
					s.service.DB.Unscoped().Delete(&app.Org{}, "id = ?", otherOrg.ID)
				})

				return s.testOrg
			},
			requestBody: UpdateOrgRequest{
				Name: updatedCurrentOrg,
			},
			expectedStatus: http.StatusOK,
			validateFunc: func(org *app.Org) {
				// Verify current org was updated
				var currentOrg app.Org
				err := s.service.DB.First(&currentOrg, "id = ?", s.testOrg.ID).Error
				require.NoError(s.T(), err)
				assert.Equal(s.T(), updatedCurrentOrg, currentOrg.Name)

				// Verify other org was NOT updated (still has its original name)
				var otherOrg app.Org
				err = s.service.DB.Where("name LIKE ?", "other-org-%").First(&otherOrg).Error
				require.NoError(s.T(), err)
				assert.Contains(s.T(), otherOrg.Name, "other-org-", "other org should not be affected")
			},
		},
		{
			name: "updates name with special characters",
			setupFunc: func() *app.Org {
				return s.testOrg
			},
			requestBody: UpdateOrgRequest{
				Name: specialCharsName,
			},
			expectedStatus: http.StatusOK,
			validateFunc: func(org *app.Org) {
				// Verify database state (special characters preserved)
				var dbOrg app.Org
				err := s.service.DB.First(&dbOrg, "id = ?", org.ID).Error
				require.NoError(s.T(), err)
				assert.Equal(s.T(), specialCharsName, dbOrg.Name)
			},
		},
		{
			name: "updates name with unicode characters",
			setupFunc: func() *app.Org {
				return s.testOrg
			},
			requestBody: UpdateOrgRequest{
				Name: unicodeName,
			},
			expectedStatus: http.StatusOK,
			validateFunc: func(org *app.Org) {
				// Verify database state (unicode characters preserved)
				var dbOrg app.Org
				err := s.service.DB.First(&dbOrg, "id = ?", org.ID).Error
				require.NoError(s.T(), err)
				assert.Equal(s.T(), unicodeName, dbOrg.Name)
			},
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			// Setup test data
			org := tc.setupFunc()

			// Always recreate router with correct org context for this test case
			s.router = newOrgAdminTestRouter(s.T(), tests.RouterOptions{
				L:       s.service.L,
				DB:      s.service.DB,
				TestOrg: org,
				TestAcc: s.testAcc,
			})
			err := s.orgsService.RegisterPublicRoutes(s.router)
			require.NoError(s.T(), err)

			// Make request
			rr := s.makeRequest(http.MethodPatch, "/v1/orgs/current", tc.requestBody)

			if rr.Code != tc.expectedStatus {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			}
			require.Equal(s.T(), tc.expectedStatus, rr.Code)

			// Parse response for successful updates
			if tc.expectedStatus == http.StatusOK {
				var response app.Org
				err := json.Unmarshal(rr.Body.Bytes(), &response)
				if err != nil {
					s.T().Logf("Unmarshal error. Body: %s", rr.Body.String())
				}
				require.NoError(s.T(), err)

				// Run validation function
				if tc.validateFunc != nil {
					tc.validateFunc(&response)
				}
			} else if tc.validateFunc != nil {
				// Run validation for non-success cases (verify no changes)
				tc.validateFunc(nil)
			}
		})
	}
}

func (s *UpdateOrgTestSuite) TestUpdateOrgInvalidJSON() {
	// Test with malformed JSON
	reqBody := bytes.NewBufferString(`{"name": "test", invalid json}`)

	req, err := http.NewRequest(http.MethodPatch, "/v1/orgs/current", reqBody)
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	require.Equal(s.T(), http.StatusBadRequest, rr.Code)

	// Verify org was NOT updated in database
	var dbOrg app.Org
	err = s.service.DB.First(&dbOrg, "id = ?", s.testOrg.ID).Error
	require.NoError(s.T(), err)
	assert.Equal(s.T(), s.testOrg.Name, dbOrg.Name, "org name should not have changed")
}

func (s *UpdateOrgTestSuite) TestUpdateOrgNonExistentOrg() {
	// Create a non-existent org ID for context
	nonExistentOrg := &app.Org{
		ID:          domains.NewOrgID(),
		Name:        "non-existent",
		SandboxMode: true,
	}

	// Create router with non-existent org context
	router := tests.NewTestRouter(tests.RouterOptions{
		NativeAuth: true,
		L:          s.service.L,
		DB:         s.service.DB,
		TestOrg:    nonExistentOrg,
		TestAcc:    s.testAcc,
	})
	err := s.orgsService.RegisterPublicRoutes(router)
	require.NoError(s.T(), err)

	// Try to update non-existent org
	reqBody := UpdateOrgRequest{
		Name: "updated-name",
	}
	jsonBytes, err := json.Marshal(reqBody)
	require.NoError(s.T(), err)

	req, err := http.NewRequest(http.MethodPatch, "/v1/orgs/current", bytes.NewBuffer(jsonBytes))
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	require.Equal(s.T(), http.StatusNotFound, rr.Code)
}

func (s *UpdateOrgTestSuite) TestUpdateOrgWhitespaceHandling() {
	suffix := domains.NewOrgID()[:8]
	testCases := []struct {
		name           string
		orgName        string
		expectedStatus int
		expectedName   string
	}{
		{
			name:           "preserves leading whitespace",
			orgName:        fmt.Sprintf("  leading-space-%s", suffix),
			expectedStatus: http.StatusOK,
			expectedName:   fmt.Sprintf("  leading-space-%s", suffix),
		},
		{
			name:           "preserves trailing whitespace",
			orgName:        fmt.Sprintf("trailing-space-%s  ", suffix),
			expectedStatus: http.StatusOK,
			expectedName:   fmt.Sprintf("trailing-space-%s  ", suffix),
		},
		{
			name:           "preserves internal whitespace",
			orgName:        fmt.Sprintf("name   with   spaces-%s", suffix),
			expectedStatus: http.StatusOK,
			expectedName:   fmt.Sprintf("name   with   spaces-%s", suffix),
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			req := UpdateOrgRequest{
				Name: tc.orgName,
			}
			rr := s.makeRequest(http.MethodPatch, "/v1/orgs/current", req)

			if rr.Code != tc.expectedStatus {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			}
			require.Equal(s.T(), tc.expectedStatus, rr.Code)

			if tc.expectedStatus == http.StatusOK {
				var response app.Org
				err := json.Unmarshal(rr.Body.Bytes(), &response)
				require.NoError(s.T(), err)
				assert.Equal(s.T(), tc.expectedName, response.Name)

				// Verify database state
				var dbOrg app.Org
				err = s.service.DB.First(&dbOrg, "id = ?", s.testOrg.ID).Error
				require.NoError(s.T(), err)
				assert.Equal(s.T(), tc.expectedName, dbOrg.Name)
			}
		})
	}
}

func (s *UpdateOrgTestSuite) TestNativeOrgCapabilities() {
	router := orgBearerRouter(s.T(), s.orgsService)
	renamed := "acme-" + domains.NewOrgID()
	for name, tc := range map[string]struct {
		operation permissions.OperationID
		method    string
		path      string
		body      string
	}{
		"inspect":          {permissions.OrgInspect, http.MethodGet, "/v1/orgs/current", ""},
		"rename":           {permissions.OrgUpdate, http.MethodPatch, "/v1/orgs/current", fmt.Sprintf(`{"name":%q}`, renamed)},
		"telemetry":        {permissions.OrgTelemetryUpdate, http.MethodPatch, "/v1/orgs/current/telemetry", `{"enabled":false}`},
		"feature catalog":  {permissions.OrgFeaturesRead, http.MethodGet, "/v1/orgs/features", ""},
		"enabled features": {permissions.OrgFeaturesRead, http.MethodGet, "/v1/orgs/current/features", ""},
		"update features":  {permissions.OrgFeaturesUpdate, http.MethodPatch, "/v1/orgs/current/features", `{"features":{"notebooks":true}}`},
		"stats":            {permissions.OrgStatsRead, http.MethodGet, "/v1/orgs/current/stats", ""},
		"delete":           {permissions.OrgDelete, http.MethodDelete, "/v1/orgs/current", ""},
	} {
		s.Run(name, func() {
			for variant, allowed := range map[string]bool{"matching capability": true, "different capability": false} {
				s.Run(variant, func() {
					t := s.T()
					ctx, caller := s.service.Seeder.EnsureAccount(t.Context(), t)
					ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
					createOrgSignalsQueue(t, s.service.DB, caller, org.ID)
					features := map[string]bool{string(app.OrgFeatureUserManagedFeatures): true, string(app.OrgFeatureNotebooks): false}
					require.NoError(t, s.service.DB.Model(org).Updates(map[string]interface{}{"features": types.StringBoolMap(features), "telemetry_enabled": true}).Error)
					op := permissions.OrgMembersRead
					if allowed {
						op = tc.operation
					}
					role := app.RoleDefinition{OrgID: org.ID, Title: "Acme org capability", Description: "One organization capability",
						Permissions: []permissions.PermissionRef{op.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
					require.NoError(t, s.service.DB.WithContext(ctx).Create(&role).Error)
					require.NoError(t, s.service.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount,
						PrincipalID: caller.ID, RoleID: role.ID, ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}).Error)
					token := s.service.Seeder.CreateToken(ctx, t, caller, time.Now().Add(time.Hour))
					beforeSignals := len(tests.GetQueueSignals(t, s.service.DB))
					req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
					req.Header.Set("Authorization", "Bearer "+token.Token)
					req.Header.Set("X-Nuon-Org-ID", org.ID)
					req.Header.Set("Content-Type", "application/json")
					rr := httptest.NewRecorder()
					router.ServeHTTP(rr, req)
					status := http.StatusForbidden
					if allowed {
						status = http.StatusOK
					}
					require.Equal(t, status, rr.Code, rr.Body.String())
					var stored app.Org
					require.NoError(t, s.service.DB.Where(app.Org{ID: org.ID}).Take(&stored).Error)
					wantName := org.Name
					if allowed && name == "rename" {
						wantName = renamed
					}
					require.Equal(t, wantName, stored.Name)
					require.Equal(t, !(allowed && name == "telemetry"), stored.Telemetry.Enabled)
					require.Equal(t, allowed && name == "update features", stored.Features[string(app.OrgFeatureNotebooks)])
					wantSignals := beforeSignals
					if allowed && name == "delete" {
						wantSignals++
					}
					require.Len(t, tests.GetQueueSignals(t, s.service.DB), wantSignals)
					if allowed && name == "inspect" {
						var response app.Org
						require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
						require.Equal(t, org.ID, response.ID)
					}
				})
			}
		})
	}
}
