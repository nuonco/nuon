// Integration tests: run with INTEGRATION=true against the migrated test database.
//
// External test package on purpose: the shared tests package reaches
// internal/pkg/authz, so an in-package test would be an import cycle.
package authz_test

import (
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type authzIntegrationDeps struct {
	fx.In

	DB     *gorm.DB `name:"psql"`
	Client *authz.Client
	Seeder *testseed.Seeder
}

type AuthzIntegrationTestSuite struct {
	tests.BaseDBTestSuite

	fxApp *fxtest.App
	deps  authzIntegrationDeps
}

func TestAuthzIntegrationSuite(t *testing.T) {
	tests.SkipIfNotIntegration(t)
	suite.Run(t, new(AuthzIntegrationTestSuite))
}

func (s *AuthzIntegrationTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()

	options := append(
		tests.CtlApiFXOptions(s.T()),
		fx.Populate(&s.deps),
	)
	s.fxApp = fxtest.New(s.T(), options...)
	s.fxApp.RequireStart()
	s.SetDB(s.deps.DB)
}

func (s *AuthzIntegrationTestSuite) TearDownSuite() {
	s.fxApp.RequireStop()
}
