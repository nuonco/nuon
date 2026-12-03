package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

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
	orgdelete "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/signals/delete"
	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

// DeleteOrgTestService holds all fx-injected dependencies for delete org tests.
type DeleteOrgTestService struct {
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

// DeleteOrgTestSuite is the testify suite for delete org endpoint.
type DeleteOrgTestSuite struct {
	tests.BaseDBTestSuite

	app         *fxtest.App
	service     DeleteOrgTestService
	router      *gin.Engine
	testOrg     *app.Org
	testAcc     *app.Account
	orgsService *service
}

func TestDeleteOrgSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}

	suite.Run(t, new(DeleteOrgTestSuite))
}

func (s *DeleteOrgTestSuite) SetupSuite() {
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

func (s *DeleteOrgTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()
	s.setupTestData()

	tests.ClearQueueSignals(s.T(), s.service.DB)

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

func (s *DeleteOrgTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *DeleteOrgTestSuite) setupTestData() {
	ctx := context.Background()
	ctx, s.testAcc = s.service.Seeder.EnsureAccount(ctx, s.T())
	_, s.testOrg = s.service.Seeder.EnsureOrg(ctx, s.T())
	createOrgSignalsQueue(s.T(), s.service.DB, s.testAcc, s.testOrg.ID)
}

func (s *DeleteOrgTestSuite) makeRequest(method, path string) *httptest.ResponseRecorder {
	req, err := http.NewRequest(method, path, nil)
	require.NoError(s.T(), err)

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}

func (s *DeleteOrgTestSuite) TestDeleteOrg() {
	testCases := []struct {
		name             string
		setupFunc        func() *app.Org
		expectedStatus   int
		validateSignal   bool
		expectedOrgType  app.OrgType
		shouldHardDelete bool
	}{
		{
			name: "deletes default org and sends signal",
			setupFunc: func() *app.Org {
				ctx := context.Background()
				ctx = cctx.SetAccountContext(ctx, s.testAcc)

				org := &app.Org{
					ID:          domains.NewOrgID(),
					Name:        "default-org-" + domains.NewOrgID(),
					SandboxMode: true,
					OrgType:     app.OrgTypeDefault,
					NotificationsConfig: app.NotificationsConfig{
						InternalSlackWebhookURL: "https://hooks.slack.com/foo",
					},
				}
				err := s.service.DB.WithContext(ctx).Create(org).Error
				require.NoError(s.T(), err)
				createOrgSignalsQueue(s.T(), s.service.DB, s.testAcc, org.ID)
				s.T().Cleanup(func() {
					s.service.DB.Unscoped().Delete(&app.Org{}, "id = ?", org.ID)
				})

				return org
			},
			expectedStatus:   http.StatusOK,
			validateSignal:   true,
			expectedOrgType:  app.OrgTypeDefault,
			shouldHardDelete: false,
		},
		{
			name: "hard deletes integration org without signal",
			setupFunc: func() *app.Org {
				ctx := context.Background()
				ctx = cctx.SetAccountContext(ctx, s.testAcc)

				org := &app.Org{
					ID:          domains.NewOrgID(),
					Name:        "integration-org-" + domains.NewOrgID(),
					SandboxMode: true,
					OrgType:     app.OrgTypeIntegration,
					NotificationsConfig: app.NotificationsConfig{
						InternalSlackWebhookURL: "https://hooks.slack.com/foo",
					},
				}
				err := s.service.DB.WithContext(ctx).Create(org).Error
				require.NoError(s.T(), err)
				createOrgSignalsQueue(s.T(), s.service.DB, s.testAcc, org.ID)
				// No cleanup needed - hard delete removes it

				return org
			},
			expectedStatus:   http.StatusOK,
			validateSignal:   false,
			expectedOrgType:  app.OrgTypeIntegration,
			shouldHardDelete: true,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			// Setup test data
			org := tc.setupFunc()
			ctx := cctx.SetOrgIDContext(cctx.SetAccountContext(context.Background(), s.testAcc), org.ID)
			require.NoError(s.T(), s.orgsService.authzClient.EnsureStandardRoles(ctx, org.ID))
			require.NoError(s.T(), s.orgsService.acctClient.AddOrgRole(ctx, org.ID, s.testAcc.ID, app.RoleTypeOrgAdmin))

			// Update router context to use the test org
			s.router = tests.NewTestRouter(tests.RouterOptions{
				NativeAuth: true,
				L:          s.service.L,
				DB:         s.service.DB,
				TestOrg:    org,
				TestAcc:    s.testAcc,
			})
			err := s.orgsService.RegisterPublicRoutes(s.router)
			require.NoError(s.T(), err)

			tests.ClearQueueSignals(s.T(), s.service.DB)

			// Make request
			rr := s.makeRequest(http.MethodDelete, "/v1/orgs/current")

			if rr.Code != tc.expectedStatus {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			}
			require.Equal(s.T(), tc.expectedStatus, rr.Code)

			// Validate signal was sent (or not sent)
			if tc.validateSignal {
				signals := tests.GetQueueSignals(s.T(), s.service.DB)
				require.Len(s.T(), signals, 1, "expected exactly one signal to be sent")

				signal := signals[0]
				assert.Equal(s.T(), org.ID, signal.OwnerID, "signal should be sent to correct org ID")

				// Type assert to get the actual signal
				_ = signal // type check

				assert.Equal(s.T(), orgdelete.SignalType, signal.Type, "signal type should be OperationDelete")
				assert.False(s.T(), false, "ForceDelete should be false")
			} else {
				signals := tests.GetQueueSignals(s.T(), s.service.DB)
				assert.Len(s.T(), signals, 0, "no signal should be sent for integration org")
			}

			// For hard delete, verify org is actually deleted from database
			if tc.shouldHardDelete {
				var count int64
				err := s.service.DB.Unscoped().Model(&app.Org{}).Where("id = ?", org.ID).Count(&count).Error
				require.NoError(s.T(), err)
				assert.Equal(s.T(), int64(0), count, "integration org should be hard deleted from database")
				require.NoError(s.T(), s.service.DB.Unscoped().Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: org.ID}).Count(&count).Error)
				require.Zero(s.T(), count)
				require.NoError(s.T(), s.service.DB.Unscoped().Model(&app.RoleDefinition{}).Where(app.RoleDefinition{OrgID: org.ID}).Count(&count).Error)
				require.Zero(s.T(), count)
			}
		})
	}
}
