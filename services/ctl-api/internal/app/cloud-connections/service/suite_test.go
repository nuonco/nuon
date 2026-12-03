package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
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
	cloudconnectionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	sharedactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/activities"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type cloudConnectionsTestDeps struct {
	fx.In

	DB          *gorm.DB `name:"psql"`
	L           *zap.Logger
	MW          metrics.Writer
	AcctClient  *account.Client
	AuthzClient *authz.Client
	Service     *service
	Seeder      *testseed.Seeder
}

type CloudConnectionsServiceTestSuite struct {
	tests.BaseDBTestSuite
	app    *fxtest.App
	deps   cloudConnectionsTestDeps
	router *gin.Engine
}

func TestCloudConnectionsServiceSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
	}
	suite.Run(t, new(CloudConnectionsServiceTestSuite))
}

type mockWorkflowRun struct{}

func (*mockWorkflowRun) GetID() string                          { return "mock-workflow-id" }
func (*mockWorkflowRun) GetRunID() string                       { return "mock-run-id" }
func (*mockWorkflowRun) Get(context.Context, interface{}) error { return nil }
func (*mockWorkflowRun) GetWithOptions(context.Context, interface{}, tclient.WorkflowRunGetOptions) error {
	return nil
}

func (s *CloudConnectionsServiceTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)
	mockTC := temporal.NewMockClient(gomock.NewController(s.T()))
	mockTC.EXPECT().ExecuteWorkflowInNamespace(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(&mockWorkflowRun{}, nil).AnyTimes()
	options := append(tests.CtlApiFXOptionsWithMocks(tests.TestOpts{
		T: s.T(), Mocks: &tests.TestMocks{MockTC: mockTC}, CustomValidator: true,
	}), fx.Provide(New), fx.Provide(cloudconnectionshelpers.New), fx.Supply(&sharedactivities.Activities{}), fx.Populate(&s.deps))
	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()
	s.SetDB(s.deps.DB)
}

func (s *CloudConnectionsServiceTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()
	s.router = tests.NewTestRouter(tests.RouterOptions{L: s.deps.L, DB: s.deps.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(s.deps.L).Handler(),
		authmw.New(authmw.Params{L: s.deps.L, DB: s.deps.DB, AcctClient: s.deps.AcctClient, MW: s.deps.MW}).Handler(),
		orgmw.New(orgmw.Params{L: s.deps.L, DB: s.deps.DB, AuthzClient: s.deps.AuthzClient}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	require.NoError(s.T(), s.deps.Service.RegisterPublicRoutes(s.router))
}

func (s *CloudConnectionsServiceTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *CloudConnectionsServiceTestSuite) request(method, path string, body any, bearer, orgID string) *httptest.ResponseRecorder {
	data, err := json.Marshal(body)
	require.NoError(s.T(), err)
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("X-Nuon-Org-ID", orgID)
	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}
