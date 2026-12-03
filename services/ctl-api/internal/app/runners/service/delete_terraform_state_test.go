package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type DeleteTerraformStateTestService struct {
	fx.In
	DB             *gorm.DB `name:"psql"`
	CHDB           *gorm.DB `name:"ch"`
	V              *validator.Validate
	L              *zap.Logger
	Seeder         *testseed.Seeder
	RunnersService *service
}

type DeleteTerraformStateTestSuite struct {
	tests.BaseDBTestSuite
	app         *fxtest.App
	service     DeleteTerraformStateTestService
	router      *gin.Engine
	workspaceID string
}

func TestDeleteTerraformStateSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}
	suite.Run(t, new(DeleteTerraformStateTestSuite))
}

func (s *DeleteTerraformStateTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)

	options := append(
		tests.CtlApiFXOptions(s.T()),
		testDependencyOptions(),
		fx.Provide(New),
		fx.Populate(&s.service),
	)

	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()
	s.SetDB(s.service.DB)
}

func (s *DeleteTerraformStateTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()

	ctx, acc := s.service.Seeder.EnsureAccount(context.Background(), s.T())
	org := s.service.Seeder.CreateOrg(ctx, s.T())
	workspace := app.TerraformWorkspace{OrgID: org.ID, OwnerID: org.ID, OwnerType: "orgs"}
	require.NoError(s.T(), s.service.DB.WithContext(ctx).Create(&workspace).Error)
	s.workspaceID = workspace.ID

	// Create router with runner routes (DELETE endpoint is only registered here)
	s.router = nativePublicTestRouter(s.T(), tests.RouterOptions{
		L:       s.service.L,
		DB:      s.service.DB,
		TestOrg: org,
		TestAcc: withOrgAccess(acc, org),
	})
	err := s.service.RunnersService.RegisterRunnerRoutes(s.router)
	require.NoError(s.T(), err)
}

func (s *DeleteTerraformStateTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *DeleteTerraformStateTestSuite) makeRequest(method, path string) *httptest.ResponseRecorder {
	req, err := http.NewRequest(method, path, nil)
	require.NoError(s.T(), err)

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}

func (s *DeleteTerraformStateTestSuite) TestDeleteTerraformState() {
	testCases := map[string]struct {
		query        string
		expectedCode int
	}{
		"authorized no-op":  {"?workspace_id=" + s.workspaceID, http.StatusOK},
		"missing workspace": {"", http.StatusBadRequest},
		"unknown workspace": {"?workspace_id=" + domains.NewTerraformWorkspaceID(), http.StatusNotFound},
	}

	for name, tc := range testCases {
		s.Run(name, func() {
			rr := s.makeRequest("DELETE", "/v1/terraform-backend"+tc.query)

			if rr.Code != tc.expectedCode {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
			}
			require.Equal(s.T(), tc.expectedCode, rr.Code)
		})
	}
}
