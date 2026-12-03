package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	tclient "go.temporal.io/sdk/client"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	temporal "github.com/nuonco/nuon/pkg/temporal/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	componenthelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/components/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

// mockWorkflowRun implements tclient.WorkflowRun for mock return values.
type mockWorkflowRun struct{}

func (m *mockWorkflowRun) GetID() string    { return "mock-workflow-id" }
func (m *mockWorkflowRun) GetRunID() string { return "mock-run-id" }
func (m *mockWorkflowRun) Get(ctx context.Context, valuePtr interface{}) error {
	return nil
}
func (m *mockWorkflowRun) GetWithOptions(ctx context.Context, valuePtr interface{}, options tclient.WorkflowRunGetOptions) error {
	return nil
}

// ComponentsTestDeps holds all fx-injected dependencies for components service tests.
type ComponentsTestDeps struct {
	fx.In

	DB     *gorm.DB `name:"psql"`
	CHDB   *gorm.DB `name:"ch"`
	V      *validator.Validate
	L      *zap.Logger
	MW     metrics.Writer
	Seeder *testseed.Seeder
	CH     *componenthelpers.Helpers
}

// ComponentsServiceTestSuite is the shared testify suite for all components service endpoint tests.
type ComponentsServiceTestSuite struct {
	tests.BaseDBTestSuite

	fxApp             *fxtest.App
	deps              ComponentsTestDeps
	componentsService *service
	router            *gin.Engine
	ctx               context.Context
	testOrg           *app.Org
	testAcc           *app.Account
	testApp           *app.App
	testAppConfig     *app.AppConfig
	mockTC            *temporal.MockClient
}

func TestComponentsServiceSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}

	suite.Run(t, new(ComponentsServiceTestSuite))
}

func (s *ComponentsServiceTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)

	// Create mock clients for testing
	ctrl := gomock.NewController(s.T())
	s.mockTC = temporal.NewMockClient(ctrl)

	// Queue creation is a side effect of component creation — allow it in all tests.
	s.mockTC.EXPECT().ExecuteWorkflowInNamespace(
		gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(),
	).Return(&mockWorkflowRun{}, nil).AnyTimes()

	options := append(
		tests.CtlApiFXOptionsWithMocks(tests.TestOpts{
			T: s.T(),
			Mocks: &tests.TestMocks{
				MockTC: s.mockTC,
			},
			CustomValidator: true,
		}),
		// Service under test
		fx.Provide(New),
		fx.Populate(&s.deps, &s.componentsService),
	)

	s.fxApp = fxtest.New(s.T(), options...)
	s.fxApp.RequireStart()

	// Store DB reference for automatic truncation
	s.SetDB(s.deps.DB)
}

func (s *ComponentsServiceTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()

	// Reset mock before each test

	s.setupTestData()

	// Create test router with standard middlewares
	s.router = tests.NewTestRouter(tests.RouterOptions{
		NativeAuth: true,
		L:          s.deps.L,
		DB:         s.deps.DB,
		TestOrg:    s.testOrg,
		TestAcc:    s.testAcc,
	})

	err := s.componentsService.RegisterPublicRoutes(s.router)
	require.NoError(s.T(), err)
}

func (s *ComponentsServiceTestSuite) TearDownSuite() {
	s.fxApp.RequireStop()
}

func (s *ComponentsServiceTestSuite) setupTestData() {
	s.ctx = context.Background()
	s.ctx, s.testAcc = s.deps.Seeder.EnsureAccount(s.ctx, s.T())
	s.ctx, s.testOrg = s.deps.Seeder.EnsureOrg(s.ctx, s.T())
	client := authz.New(authz.Params{DB: s.deps.DB})
	require.NoError(s.T(), client.EnsureStandardRoles(s.ctx, s.testOrg.ID))
	role, err := client.StandardRole(s.ctx, s.testOrg.ID, roles.OrgAdmin)
	require.NoError(s.T(), err)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&app.RoleBinding{OrgID: s.testOrg.ID,
		PrincipalType: app.BindingPrincipalAccount, PrincipalID: s.testAcc.ID, RoleID: role.ID,
		ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer}).Error)
	s.testApp = s.deps.Seeder.CreateApp(s.ctx, s.T())
	s.testAppConfig = s.deps.Seeder.CreateAppConfig(s.ctx, s.T(), s.testApp.ID)
	for _, ccc := range s.testAppConfig.ComponentConfigConnections {
		s.ensureComponentQueues(ccc.ComponentID)
	}
	tests.ClearQueueSignals(s.T(), s.deps.DB)
}

func (s *ComponentsServiceTestSuite) createComponent(appID string, typ app.ComponentType) *app.Component {
	cmp := s.deps.Seeder.CreateComponent(s.ctx, s.T(), appID, typ)
	s.ensureComponentQueues(cmp.ID)
	tests.ClearQueueSignals(s.T(), s.deps.DB)
	return cmp
}

func (s *ComponentsServiceTestSuite) ensureComponentQueues(componentID string) {
	_, err := s.deps.CH.EnsureComponentQueues(s.ctx, componentID)
	require.NoError(s.T(), err)
}

// makeRequest sends an HTTP request through the test router and returns the recorder.
// Pass nil for body on requests that have no body (GET, no-body POST).
func (s *ComponentsServiceTestSuite) makeRequest(method, path string, body interface{}) *httptest.ResponseRecorder {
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

// makeRawRequest sends a raw string body through the test router, bypassing json.Marshal.
// Useful for testing malformed JSON.
func (s *ComponentsServiceTestSuite) makeRawRequest(method, path string, rawBody string) *httptest.ResponseRecorder {
	req, err := http.NewRequest(method, path, bytes.NewBufferString(rawBody))
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}

// getSeededComponent returns the first seeded component of the given type from testAppConfig.
func (s *ComponentsServiceTestSuite) getSeededComponent(componentType app.ComponentType) *app.Component {
	for _, ccc := range s.testAppConfig.ComponentConfigConnections {
		var cmp app.Component
		res := s.deps.DB.First(&cmp, "id = ?", ccc.ComponentID)
		if res.Error == nil && cmp.Type == componentType {
			return &cmp
		}
	}
	s.T().Fatalf("no seeded component of type %s", componentType)
	return nil
}

// getSeededConfigConnection returns the ComponentConfigConnection for the given component ID.
func (s *ComponentsServiceTestSuite) getSeededConfigConnection(componentID string) *app.ComponentConfigConnection {
	for _, ccc := range s.testAppConfig.ComponentConfigConnections {
		if ccc.ComponentID == componentID {
			return &ccc
		}
	}
	s.T().Fatalf("no seeded config connection for component %s", componentID)
	return nil
}
