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
	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	tclient "go.temporal.io/sdk/client"

	"github.com/nuonco/nuon/pkg/metrics"
	temporal "github.com/nuonco/nuon/pkg/temporal/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	cloudconnectionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	runbookshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runbooks/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	sharedactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/activities"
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

// InstallsTestDeps holds all fx-injected dependencies for installs service tests.
type InstallsTestDeps struct {
	fx.In

	DB        *gorm.DB `name:"psql"`
	CHDB      *gorm.DB `name:"ch"`
	V         *validator.Validate
	L         *zap.Logger
	MW        metrics.Writer
	Seeder    *testseed.Seeder
	CCHelpers *cloudconnectionshelpers.Helpers
	Runbooks  *runbookshelpers.Helpers
}

// InstallsServiceTestSuite is the shared testify suite for all installs service endpoint tests.
type InstallsServiceTestSuite struct {
	tests.BaseDBTestSuite

	fxApp           *fxtest.App
	deps            InstallsTestDeps
	installsService *service
	router          *gin.Engine
	ctx             context.Context
	testOrg         *app.Org
	testAcc         *app.Account
	testApp         *app.App
	testAppConfig   *app.AppConfig
	ctrl            *gomock.Controller
	mockTC          *temporal.MockClient
}

func TestInstallsServiceSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}

	suite.Run(t, new(InstallsServiceTestSuite))
}

func (s *InstallsServiceTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)

	// Create mock clients for testing
	s.ctrl = gomock.NewController(s.T())
	s.mockTC = temporal.NewMockClient(s.ctrl)

	options := append(
		tests.CtlApiFXOptionsWithMocks(tests.TestOpts{
			T: s.T(),
			Mocks: &tests.TestMocks{
				MockTC: s.mockTC,
			},
			CustomValidator: true,
		}),
		fx.Provide(New),
		fx.Provide(cloudconnectionshelpers.New),
		fx.Supply(&sharedactivities.Activities{}),
		fx.Populate(&s.deps, &s.installsService),
	)

	s.fxApp = fxtest.New(s.T(), options...)
	s.fxApp.RequireStart()

	// Store DB reference for automatic truncation
	s.SetDB(s.deps.DB)
}

func (s *InstallsServiceTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()
	s.setupTestData()
	tests.ClearQueueSignals(s.T(), s.deps.DB)

	// Create test router with standard middlewares
	s.router = tests.NewTestRouter(tests.RouterOptions{
		L:       s.deps.L,
		DB:      s.deps.DB,
		TestOrg: s.testOrg,
		TestAcc: s.testAcc,
	})
	// Supply native authority alongside the existing fixture identity while the
	// install family still contains legacy routes. Bearer tests use real middleware.
	s.router.Use(func(ctx *gin.Context) {
		cctx.SetTokenIDGinContext(ctx, "test_token")
		authority, err := authz.New(authz.Params{DB: s.deps.DB}).LoadAuthority(ctx.Request.Context(), authz.Identity{
			AccountID: s.testAcc.ID, CredentialID: "test_token", OrgID: s.testOrg.ID,
		})
		require.NoError(s.T(), err)
		ctx.Request = ctx.Request.WithContext(authz.WithAuthority(ctx.Request.Context(), authority))
		ctx.Next()
	})

	err := s.installsService.RegisterPublicRoutes(s.router)
	require.NoError(s.T(), err)
}

func (s *InstallsServiceTestSuite) TearDownTest() {
	s.ctrl.Finish()
}

func (s *InstallsServiceTestSuite) TearDownSuite() {
	s.fxApp.RequireStop()
}

// expectQueueCreation sets up the mock expectation for queue creation via temporal.
// Call this before any operation that creates an install via the API.
func (s *InstallsServiceTestSuite) expectQueueCreation() {
	s.mockTC.EXPECT().ExecuteWorkflowInNamespace(
		gomock.Any(), // ctx
		gomock.Any(), // namespace
		gomock.Any(), // options
		gomock.Any(), // workflow
		gomock.Any(), // args
	).Return(&mockWorkflowRun{}, nil).AnyTimes()
}

func (s *InstallsServiceTestSuite) setupTestData() {
	s.ctx = context.Background()
	s.ctx, s.testAcc = s.deps.Seeder.EnsureAccount(s.ctx, s.T())
	s.ctx, s.testOrg = s.deps.Seeder.EnsureOrg(s.ctx, s.T())
	require.NoError(s.T(), authz.New(authz.Params{DB: s.deps.DB}).EnsureStandardRoles(s.ctx, s.testOrg.ID))
	role, err := authz.New(authz.Params{DB: s.deps.DB}).StandardRole(s.ctx, s.testOrg.ID, roles.OrgAdmin)
	require.NoError(s.T(), err)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&app.RoleBinding{
		OrgID: s.testOrg.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: s.testAcc.ID,
		RoleID: role.ID, ScopeKind: permissions.KindOrg, ScopeID: s.testOrg.ID, Source: app.BindingSourceCustomer,
	}).Error)
	seedOrgQueues(s.T(), s.deps.DB, s.testOrg)
	s.testApp = s.deps.Seeder.CreateApp(s.ctx, s.T())
	s.testAppConfig = s.deps.Seeder.CreateAppConfig(s.ctx, s.T(), s.testApp.ID)
}

func (s *InstallsServiceTestSuite) createTestInstall() *app.Install {
	install := s.deps.Seeder.CreateInstall(s.ctx, s.T(), s.testApp)
	seedInstallQueues(s.T(), s.deps.DB, install)
	return install
}

func (s *InstallsServiceTestSuite) workflowMCPContext() context.Context {
	account := *s.testAcc
	account.Authority = &permissions.AccountPermissions{
		Sources: map[string]permissions.PermissionSource{
			s.testOrg.ID: {Permission: permissions.PermissionAll},
		},
	}
	return cctx.SetAccountContext(s.ctx, &account)
}

func (s *InstallsServiceTestSuite) connectInstallToBranch(install *app.Install, branch *app.AppBranch) {
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&app.InstallAppBranchConnection{
		InstallID:   install.ID,
		AppBranchID: branch.ID,
		Active:      true,
	}).Error)
}

func (s *InstallsServiceTestSuite) createTestInstallWithActiveRunner() *app.Install {
	install := s.createTestInstall()
	group := &app.RunnerGroup{
		OwnerID:   install.ID,
		OwnerType: "installs",
		Type:      app.RunnerGroupTypeInstall,
		Platform:  app.AppRunnerTypeAWS,
	}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(group).Error)
	runner := &app.Runner{
		RunnerGroupID:     group.ID,
		Name:              "runner-" + install.ID,
		DisplayName:       "runner",
		Status:            app.RunnerStatusActive,
		StatusDescription: "active",
	}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(runner).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&app.RunnerProcess{
		RunnerID: runner.ID,
		Type:     app.RunnerProcessTypeInstall,
		CompositeStatus: app.CompositeStatus{
			Status: app.Status(app.RunnerProcessStatusActive),
		},
	}).Error)
	return install
}

// makeRequest sends an HTTP request through the test router and returns the recorder.
// Pass nil for body on requests that have no body (GET, no-body POST).
func (s *InstallsServiceTestSuite) makeRequest(method, path string, body interface{}) *httptest.ResponseRecorder {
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
func (s *InstallsServiceTestSuite) makeRawRequest(method, path string, rawBody string) *httptest.ResponseRecorder {
	req, err := http.NewRequest(method, path, bytes.NewBufferString(rawBody))
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}

type testInstallWithWorkflow struct {
	Install    *app.Install
	WorkflowID string
}

func (s *InstallsServiceTestSuite) createTestInstallViaAPI() testInstallWithWorkflow {
	s.expectQueueCreation()

	body := CreateInstallV2Request{
		AppID: s.testApp.ID,
		CreateInstallParams: helpers.CreateInstallParams{
			Name:       fmt.Sprintf("api-install-%d", time.Now().UnixNano()),
			AWSAccount: &helpers.CreateInstallAWSAccountParams{Region: "us-west-2"},
		},
	}

	rr := s.makeRequest(http.MethodPost, "/v1/installs", body)
	require.Equal(s.T(), http.StatusCreated, rr.Code, "body: %s", rr.Body.String())

	var install app.Install
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &install))

	workflowID := ""
	if install.WorkflowID != nil {
		workflowID = *install.WorkflowID
	}

	return testInstallWithWorkflow{
		Install:    &install,
		WorkflowID: workflowID,
	}
}

func (s *InstallsServiceTestSuite) getSeededComponent(componentType app.ComponentType) *app.Component {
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

// Pins an install into one of the states install.go's AfterQuery resolves from.
type cloudPlatformTestCase struct {
	name                  string
	setup                 func() *app.Install
	expectedCloudPlatform app.CloudPlatform
	expectedRunnerType    app.AppRunnerType
}

// testseed's CreateAppRunnerConfig always creates an "aws" one.
func (s *InstallsServiceTestSuite) createAppRunnerConfig(appConfigID string, runnerType app.AppRunnerType) *app.AppRunnerConfig {
	runner := &app.AppRunnerConfig{
		AppID:       s.testApp.ID,
		AppConfigID: appConfigID,
		Type:        runnerType,
	}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(runner).Error)
	return runner
}

// Mirrors the bulk install rewrite in internal/pkg/config/syncer/runner/sync.go.
func (s *InstallsServiceTestSuite) pinInstallConfig(installID, appConfigID, appRunnerConfigID string) {
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).
		Model(&app.Install{}).
		Where(app.Install{ID: installID}).
		Updates(map[string]any{
			"app_config_id":        appConfigID,
			"app_runner_config_id": appRunnerConfigID,
		}).Error)
}

// The three fixture states shared by every install-read endpoint.
func (s *InstallsServiceTestSuite) cloudPlatformResolutionTestCases() []cloudPlatformTestCase {
	return []cloudPlatformTestCase{
		{
			name: "pinned app config runner wins over stale app_runner_config_id FK",
			setup: func() *app.Install {
				azureCfg := s.deps.Seeder.CreateBareAppConfig(s.ctx, s.T(), s.testApp.ID)
				s.createAppRunnerConfig(azureCfg.ID, app.AppRunnerTypeAzure)

				// What a later sync creates, then repoints every install at.
				staleCfg := s.deps.Seeder.CreateBareAppConfig(s.ctx, s.T(), s.testApp.ID)
				awsRunner := s.createAppRunnerConfig(staleCfg.ID, app.AppRunnerTypeAWS)

				install := s.deps.Seeder.CreateInstall(s.ctx, s.T(), s.testApp)
				seedInstallQueues(s.T(), s.deps.DB, install)
				s.pinInstallConfig(install.ID, azureCfg.ID, awsRunner.ID)
				return install
			},
			expectedCloudPlatform: app.CloudPlatformAzure,
			expectedRunnerType:    app.AppRunnerTypeAzure,
		},
		{
			name: "falls back to app_runner_config_id FK when pinned config has no runner config",
			setup: func() *app.Install {
				noRunnerCfg := s.deps.Seeder.CreateBareAppConfig(s.ctx, s.T(), s.testApp.ID)
				azureRunner := s.createAppRunnerConfig(s.testAppConfig.ID, app.AppRunnerTypeAzure)

				install := s.deps.Seeder.CreateInstall(s.ctx, s.T(), s.testApp)
				seedInstallQueues(s.T(), s.deps.DB, install)
				s.pinInstallConfig(install.ID, noRunnerCfg.ID, azureRunner.ID)
				return install
			},
			expectedCloudPlatform: app.CloudPlatformAzure,
			expectedRunnerType:    app.AppRunnerTypeAzure,
		},
		{
			name: "unknown when neither pinned runner config nor FK resolve",
			setup: func() *app.Install {
				noRunnerCfg := s.deps.Seeder.CreateBareAppConfig(s.ctx, s.T(), s.testApp.ID)

				// Soft-deleted satisfies the FK but Preload excludes it.
				danglingRunner := s.createAppRunnerConfig(s.testAppConfig.ID, app.AppRunnerTypeAWS)
				require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Delete(danglingRunner).Error)

				install := s.deps.Seeder.CreateInstall(s.ctx, s.T(), s.testApp)
				seedInstallQueues(s.T(), s.deps.DB, install)
				s.pinInstallConfig(install.ID, noRunnerCfg.ID, danglingRunner.ID)
				return install
			},
			expectedCloudPlatform: app.CloudPlatformUnknown,
			expectedRunnerType:    app.AppRunnerTypeUnknown,
		},
	}
}

func findInstallByID(installs []app.Install, id string) *app.Install {
	for i := range installs {
		if installs[i].ID == id {
			return &installs[i]
		}
	}
	return nil
}
