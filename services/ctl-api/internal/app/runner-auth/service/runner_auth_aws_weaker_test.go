package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type weakerAuthSuite struct {
	tests.BaseDBTestSuite
	app  *fxtest.App
	deps struct {
		fx.In
		DB      *gorm.DB `name:"psql"`
		Seeder  *testseed.Seeder
		Service *service
	}
}

func TestWeakerAWSAuthSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
	}
	suite.Run(t, new(weakerAuthSuite))
}

func (s *weakerAuthSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	gin.SetMode(gin.TestMode)
	s.app = fxtest.New(s.T(), append(
		tests.CtlApiFXOptionsWithMocks(tests.TestOpts{T: s.T(), CustomValidator: true}),
		fx.Provide(New),
		fx.Populate(&s.deps),
	)...)
	s.app.RequireStart()
	s.SetDB(s.deps.DB)
}

func (s *weakerAuthSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *weakerAuthSuite) TestRefusal() {
	for name, tc := range map[string]struct {
		method  app.RunnerAWSAuthMethod
		flag    bool
		refused bool
	}{
		"bound with flag":     {app.RunnerAWSAuthMethodSTSBound, true, true},
		"vendor with flag":    {app.RunnerAWSAuthMethodSTSVendor, true, false},
		"bound without flag":  {app.RunnerAWSAuthMethodSTSBound, false, false},
		"plain sts with flag": {app.RunnerAWSAuthMethodSTS, true, false},
		"iid with flag":       {app.RunnerAWSAuthMethodIID, true, false},
	} {
		s.Run(name, func() {
			ctx, _ := s.deps.Seeder.EnsureAccount(context.Background(), s.T())
			org := s.deps.Seeder.CreateOrg(ctx, s.T())
			org.Features = map[string]bool{string(app.OrgFeatureRunnerRefuseWeakerAuth): tc.flag}
			require.NoError(s.T(), s.deps.DB.WithContext(ctx).Model(org).Select("Features").Updates(org).Error)

			gctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			gctx.Request = httptest.NewRequest(http.MethodPost, "/v1/runner-auth/aws-iid", nil)
			runner := &app.Runner{OrgID: org.ID, RunnerGroup: app.RunnerGroup{
				Settings: app.RunnerGroupSettings{AWSAuthMethod: tc.method},
			}}

			require.Equal(s.T(), tc.refused, s.deps.Service.refuseWeakerAWSAuth(gctx, map[string]string{}, runner))
			require.Equal(s.T(), tc.refused, gctx.IsAborted())
		})
	}
}
