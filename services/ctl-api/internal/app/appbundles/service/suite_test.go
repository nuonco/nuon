package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles/transport"
	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type AppBundlesServiceTestDeps struct {
	fx.In

	DB                *gorm.DB `name:"psql"`
	L                 *zap.Logger
	Seeder            *testseed.Seeder
	AppBundlesService *service
	RunnersHelpers    *runnershelpers.Helpers
}

type AppBundlesServiceTestSuite struct {
	tests.BaseDBTestSuite

	app     *fxtest.App
	service AppBundlesServiceTestDeps
	router  *gin.Engine
	ctx     context.Context
	testOrg *app.Org
	testAcc *app.Account
}

func TestAppBundlesServiceSuite(t *testing.T) {
	tests.SkipIfNotIntegration(t)
	suite.Run(t, new(AppBundlesServiceTestSuite))
}

func (s *AppBundlesServiceTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)

	options := append(
		tests.CtlApiFXOptions(s.T()),
		fx.Provide(func() transport.Store { return nil }),
		fx.Provide(New),
		fx.Populate(&s.service),
	)

	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()
	s.SetDB(s.service.DB)
}

func (s *AppBundlesServiceTestSuite) SetupTest() {
	s.BaseDBTestSuite.SetupTest()
	s.setupTestData()

	s.router = tests.NewTestRouter(tests.RouterOptions{
		L:          s.service.L,
		DB:         s.service.DB,
		TestOrg:    s.testOrg,
		TestAcc:    s.testAcc,
		NativeAuth: true,
	})
	require.NoError(s.T(), s.service.AppBundlesService.RegisterPublicRoutes(s.router))
}

func (s *AppBundlesServiceTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *AppBundlesServiceTestSuite) setupTestData() {
	s.ctx = context.Background()
	s.ctx, s.testAcc = s.service.Seeder.EnsureAccount(s.ctx, s.T())
	s.ctx, s.testOrg = s.service.Seeder.EnsureOrg(s.ctx, s.T())

	if s.testOrg.Features == nil {
		s.testOrg.Features = map[string]bool{}
	}
	s.testOrg.Features[string(app.OrgFeatureAWSMarketplace)] = true
	require.NoError(s.T(), s.service.DB.Model(s.testOrg).Select("features").Updates(s.testOrg).Error)
	seedNativeAdmin(s.T(), s.service.DB, s.testAcc, s.testOrg)
}

func seedNativeAdmin(t *testing.T, db *gorm.DB, account *app.Account, org *app.Org) {
	t.Helper()
	ctx := cctx.SetAccountContext(context.Background(), account)
	client := authz.New(authz.Params{DB: db})
	require.NoError(t, client.EnsureStandardRoles(ctx, org.ID))
	role, err := client.StandardRole(ctx, org.ID, roles.OrgAdmin)
	require.NoError(t, err)
	require.NoError(t, db.WithContext(ctx).Create(&app.RoleBinding{
		OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: account.ID, RoleID: role.ID,
		ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer,
	}).Error)
}

func (s *AppBundlesServiceTestSuite) makeRequest(method, path string, body interface{}) *httptest.ResponseRecorder {
	reqBody := bytes.NewBuffer(nil)
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(s.T(), err)
		reqBody = bytes.NewBuffer(raw)
	}

	req, err := http.NewRequest(method, path, reqBody)
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	s.router.ServeHTTP(rr, req)
	return rr
}
