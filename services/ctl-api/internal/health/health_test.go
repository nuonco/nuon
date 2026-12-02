package health

import (
	"context"
	"encoding/json"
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
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.temporal.io/sdk/client"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	temporalclient "github.com/nuonco/nuon/pkg/temporal/client"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

// TestService holds all fx-injected dependencies for health endpoint tests.
type TestService struct {
	fx.In

	DB     *gorm.DB `name:"psql"`
	CHDB   *gorm.DB `name:"ch"`
	V      *validator.Validate
	L      *zap.Logger
	Health *Service
}

// HealthTestSuite is the testify suite for health endpoints.
type HealthTestSuite struct {
	tests.BaseDBTestSuite

	app                *fxtest.App
	service            TestService
	router             *gin.Engine
	mockCtrl           *gomock.Controller
	mockTemporalClient *temporalclient.MockClient
}

func TestHealthSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}

	suite.Run(t, new(HealthTestSuite))
}

func (s *HealthTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)

	// Create mock controller and temporal client
	s.mockCtrl = gomock.NewController(s.T())
	s.mockTemporalClient = temporalclient.NewMockClient(s.mockCtrl)

	// Set up expectation for CheckHealth - can be called multiple times in tests
	s.mockTemporalClient.EXPECT().
		CheckHealth(gomock.Any(), gomock.Any()).
		Return(&client.CheckHealthResponse{}, nil).
		AnyTimes()

	options := append(
		tests.CtlApiFXOptionsWithMocks(tests.TestOpts{
			T: s.T(),
			Mocks: &tests.TestMocks{
				MockTC: s.mockTemporalClient,
			},
			CustomValidator: false,
		}),
		// service under test
		fx.Provide(New),
		fx.Provide(func() metric.MeterProvider { return noop.NewMeterProvider() }),
		fx.Populate(&s.service),
	)

	s.app = fxtest.New(s.T(), options...)

	s.app.RequireStart()

	// Store DB reference for automatic truncation
	s.SetDB(s.service.DB)

	// Create test router and register routes
	s.router = gin.New()
	err := s.service.Health.RegisterPublicRoutes(s.router)
	require.NoError(s.T(), err)
}

func (s *HealthTestSuite) TearDownSuite() {
	s.app.RequireStop()
	s.mockCtrl.Finish()
}

func (s *HealthTestSuite) makeRequest(method, path string) *httptest.ResponseRecorder {
	req, err := http.NewRequest(method, path, nil)
	require.NoError(s.T(), err)

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}

func (s *HealthTestSuite) TestLivezReturnsOK() {
	rr := s.makeRequest(http.MethodGet, "/livez")

	require.Equal(s.T(), http.StatusOK, rr.Code)

	var response map[string]any
	err := json.Unmarshal(rr.Body.Bytes(), &response)
	require.NoError(s.T(), err)

	status, ok := response["status"].(string)
	require.True(s.T(), ok, "response should have status field")
	require.Equal(s.T(), "ok", status)
}

func (s *HealthTestSuite) TestReadyzReturnsValidResponse() {
	tx := s.service.DB.Begin()
	require.NoError(s.T(), tx.Error)
	defer tx.Rollback()
	s.service.Health.db = tx
	defer func() { s.service.Health.db = s.service.DB }()

	for name, status := range map[string]migrations.MigrationStatus{
		"missing": "", "in progress": migrations.MigrationStatusInProgress, "failed": migrations.MigrationStatusError,
	} {
		s.Run(name, func() {
			if status != "" {
				require.NoError(s.T(), tx.Where(migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Assign(migrations.MigrationModel{Status: status}).FirstOrCreate(&migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Error)
			} else {
				require.NoError(s.T(), tx.Unscoped().Where(migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Delete(&migrations.MigrationModel{}).Error)
			}
			rr := s.makeRequest(http.MethodGet, "/readyz")
			require.Equal(s.T(), http.StatusServiceUnavailable, rr.Code)
			require.JSONEq(s.T(), `{"status":"not_ready","degraded":["native_rbac_cutover"]}`, rr.Body.String())
			workerResponse := httptest.NewRecorder()
			(&WorkerHealthcheckServer{db: tx}).readyzHandler(workerResponse, httptest.NewRequest(http.MethodGet, "/readyz", nil))
			require.Equal(s.T(), http.StatusServiceUnavailable, workerResponse.Code)
			require.JSONEq(s.T(), rr.Body.String(), workerResponse.Body.String())
		})
	}
	require.NoError(s.T(), tx.Where(migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Assign(migrations.MigrationModel{Status: migrations.MigrationStatusApplied}).FirstOrCreate(&migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Error)
	rr := s.makeRequest(http.MethodGet, "/readyz")
	workerResponse := httptest.NewRecorder()
	(&WorkerHealthcheckServer{db: tx}).readyzHandler(workerResponse, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	require.Equal(s.T(), http.StatusOK, workerResponse.Code)
	require.JSONEq(s.T(), `{"status":"ok"}`, workerResponse.Body.String())

	// Should return 200 OK or 207 Multi-Status (degraded)
	require.Contains(s.T(), []int{http.StatusOK, http.StatusMultiStatus}, rr.Code)

	var response map[string]any
	err := json.Unmarshal(rr.Body.Bytes(), &response)
	require.NoError(s.T(), err)

	// Response should have status field
	status, ok := response["status"].(string)
	require.True(s.T(), ok, "response should have status field")
	require.Contains(s.T(), []string{"ok", "degraded"}, status)

	// Response should have degraded array
	_, ok = response["degraded"].([]any)
	require.True(s.T(), ok, "response should have degraded field")
}

func (s *HealthTestSuite) TestNativeCutoverAdmission() {
	for name, tc := range map[string]struct {
		status              migrations.MigrationStatus
		databaseUnavailable bool
	}{
		"missing":              {},
		"in progress":          {status: migrations.MigrationStatusInProgress},
		"failed":               {status: migrations.MigrationStatusError},
		"complete":             {status: migrations.MigrationStatusApplied},
		"database unavailable": {databaseUnavailable: true},
	} {
		s.Run(name, func() {
			t := s.T()
			tx := s.service.DB.Begin()
			require.NoError(t, tx.Error)
			defer tx.Rollback()
			if tc.status == "" {
				require.NoError(t, tx.Unscoped().Where(migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Delete(&migrations.MigrationModel{}).Error)
			} else {
				require.NoError(t, tx.Where(migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Assign(migrations.MigrationModel{Status: tc.status}).FirstOrCreate(&migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Error)
			}
			if tc.databaseUnavailable {
				require.NoError(t, tx.Rollback().Error)
				response := httptest.NewRecorder()
				(&WorkerHealthcheckServer{db: tx}).readyzHandler(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
				require.Equal(t, http.StatusServiceUnavailable, response.Code)
			}
			for surface, constructor := range map[string]func(api.Params) (*api.API, error){
				"public": api.NewPublicAPI,
				"runner": api.NewRunnerAPI,
				"stack":  api.NewStackAPI,
			} {
				t.Run(surface, func(t *testing.T) {
					lc := fxtest.NewLifecycle(t)
					_, err := constructor(api.Params{LC: lc, DB: tx, L: zap.NewNop(), Cfg: &internal.Config{
						HTTPPort: "0", RunnerHTTPPort: "0", StackHTTPPort: "0", GracefulShutdownTimeout: time.Second,
					}})
					require.NoError(t, err)
					err = lc.Start(context.Background())
					if tc.status == migrations.MigrationStatusApplied {
						require.NoError(t, err)
						require.NoError(t, lc.Stop(context.Background()))
					} else {
						require.ErrorContains(t, err, "native RBAC cutover is not complete")
					}
				})
			}
		})
	}
}

func (s *HealthTestSuite) TestVersionReturnsVersionInfo() {
	rr := s.makeRequest(http.MethodGet, "/version")

	require.Equal(s.T(), http.StatusOK, rr.Code)

	var response map[string]any
	err := json.Unmarshal(rr.Body.Bytes(), &response)
	require.NoError(s.T(), err)

	// Should have version field
	_, ok := response["version"]
	require.True(s.T(), ok, "response should have version field")

	// Should have git_ref field
	_, ok = response["git_ref"]
	require.True(s.T(), ok, "response should have git_ref field")

	_, ok = response["server_side_sync_min_cli_version"]
	require.True(s.T(), ok, "response should have server_side_sync_min_cli_version field")
}
