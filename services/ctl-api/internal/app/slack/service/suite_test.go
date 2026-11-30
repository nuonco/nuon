package service

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/apisurface"
	authmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/auth"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/global"
	orgmw "github.com/nuonco/nuon/services/ctl-api/internal/middlewares/org"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/slack/statejwt"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type slackTestDeps struct {
	fx.In
	DB          *gorm.DB `name:"psql"`
	L           *zap.Logger
	MW          metrics.Writer
	AcctClient  *account.Client
	AuthzClient *authz.Client
	Service     *service
	Seeder      *testseed.Seeder
}

type SlackServiceTestSuite struct {
	tests.BaseDBTestSuite
	app  *fxtest.App
	deps slackTestDeps
	svc  *service
}

func TestSlackServiceSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
	}
	suite.Run(t, new(SlackServiceTestSuite))
}

func (s *SlackServiceTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)
	options := append(tests.CtlApiFXOptions(s.T()), fx.Provide(New),
		fx.Provide(func() (*statejwt.Encoder, error) { return statejwt.New("acme-test-state-secret") }), fx.Populate(&s.deps))
	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()
	s.SetDB(s.deps.DB)
}

func (s *SlackServiceTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()
	svc := *s.deps.Service
	svc.cfg = &internal.Config{SlackClientID: "acme-client", SlackClientSecret: "acme-secret",
		SlackOAuthRedirectURL: "https://api.example.com/slack/oauth/callback", AppURL: "https://app.example.com", SlackSigningSecret: "acme-signing-secret"}
	s.svc = &svc
}

func (s *SlackServiceTestSuite) TearDownSuite() { s.app.RequireStop() }

func (s *SlackServiceTestSuite) router(svc *service) *gin.Engine {
	router := tests.NewTestRouter(tests.RouterOptions{L: s.deps.L, DB: s.deps.DB, AdditionalMiddlewares: []gin.HandlerFunc{
		global.New(s.deps.L).Handler(),
		authmw.New(authmw.Params{L: s.deps.L, DB: s.deps.DB, AcctClient: s.deps.AcctClient, MW: s.deps.MW}).Handler(),
		orgmw.New(orgmw.Params{L: s.deps.L, DB: s.deps.DB, AuthzClient: s.deps.AuthzClient}).Handler(),
		apisurface.New(apisurface.Params{}).Handler(permissions.APICtl),
	}})
	require.NoError(s.T(), svc.RegisterPublicRoutes(router))
	return router
}

func (s *SlackServiceTestSuite) request(router *gin.Engine, method, path string, body any, bearer, orgID string) *httptest.ResponseRecorder {
	data, err := json.Marshal(body)
	require.NoError(s.T(), err)
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("X-Nuon-Org-ID", orgID)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	return rr
}
