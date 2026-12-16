package helpers_test

import (
	"context"
	"os"
	"testing"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"

	temporal "github.com/nuonco/nuon/pkg/temporal/client"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type marketplaceLicenseARNDeps struct {
	fx.In

	DB      *gorm.DB `name:"psql"`
	Seed    *testseed.Seeder
	Helpers *installhelpers.Helpers
}

type MarketplaceLicenseARNTestSuite struct {
	tests.BaseDBTestSuite

	app  *fxtest.App
	deps marketplaceLicenseARNDeps
}

func TestMarketplaceLicenseARNSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}
	suite.Run(t, new(MarketplaceLicenseARNTestSuite))
}

func (s *MarketplaceLicenseARNTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()

	ctrl := gomock.NewController(s.T())
	mockTC := temporal.NewMockClient(ctrl)
	mockTC.EXPECT().ExecuteWorkflowInNamespace(
		gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(),
	).Return(&migrateInputsWorkflowRun{}, nil).AnyTimes()

	options := append(tests.CtlApiFXOptionsWithMocks(tests.TestOpts{
		T:     s.T(),
		Mocks: &tests.TestMocks{MockTC: mockTC},
	}), fx.Populate(&s.deps))
	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()
	s.SetDB(s.deps.DB)
}

func (s *MarketplaceLicenseARNTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *MarketplaceLicenseARNTestSuite) createInstall(ctx context.Context, appID, name, licenseARN string) *app.Install {
	install, err := s.deps.Helpers.CreateInstall(ctx, appID, &installhelpers.CreateInstallParams{
		Name:                     name,
		SandboxMode:              true,
		AWSAccount:               &installhelpers.CreateInstallAWSAccountParams{Region: "us-west-2"},
		Inputs:                   map[string]*string{"region": ptrTo("us-west-2")},
		Labels:                   installhelpers.MarketplaceInstallLabels("agmt-acme-"+name, "111122223333", "ACTIVE"),
		AWSMarketplaceLicenseARN: licenseARN,
	})
	s.Require().NoError(err)
	return install
}

func (s *MarketplaceLicenseARNTestSuite) reload(ctx context.Context, id string) app.Install {
	var got app.Install
	s.Require().NoError(s.deps.DB.WithContext(ctx).Where(app.Install{ID: id}).First(&got).Error)
	return got
}

func (s *MarketplaceLicenseARNTestSuite) TestRegistrationStoresLicenseARN() {
	ctx := context.Background()
	ctx, _ = s.deps.Seed.EnsureAccount(ctx, s.T())
	ctx, _ = s.deps.Seed.EnsureOrg(ctx, s.T())
	testApp := s.deps.Seed.CreateApp(ctx, s.T())
	s.deps.Seed.CreateAppConfig(ctx, s.T(), testApp.ID)

	const arn = "arn:aws:license-manager::111122223333:license:l-example"
	install := s.createInstall(ctx, testApp.ID, "license-arn-stored", arn)

	got := s.reload(ctx, install.ID)
	s.Require().NotNil(got.AWSMarketplaceLicenseARN)
	s.Equal(arn, *got.AWSMarketplaceLicenseARN)

	byAgreement, err := s.deps.Helpers.MarketplaceInstallByAgreement(ctx, got.OrgID, "agmt-acme-license-arn-stored")
	s.Require().NoError(err)
	s.Equal(install.ID, byAgreement.ID)
}

func (s *MarketplaceLicenseARNTestSuite) TestMissingLicenseARNStaysNull() {
	ctx := context.Background()
	ctx, _ = s.deps.Seed.EnsureAccount(ctx, s.T())
	ctx, _ = s.deps.Seed.EnsureOrg(ctx, s.T())
	testApp := s.deps.Seed.CreateApp(ctx, s.T())
	s.deps.Seed.CreateAppConfig(ctx, s.T(), testApp.ID)

	install := s.createInstall(ctx, testApp.ID, "license-arn-null", "")
	s.Nil(s.reload(ctx, install.ID).AWSMarketplaceLicenseARN)
}

func (s *MarketplaceLicenseARNTestSuite) TestRecordBackfillsAndIgnoresEmpty() {
	ctx := context.Background()
	ctx, _ = s.deps.Seed.EnsureAccount(ctx, s.T())
	ctx, _ = s.deps.Seed.EnsureOrg(ctx, s.T())
	testApp := s.deps.Seed.CreateApp(ctx, s.T())
	s.deps.Seed.CreateAppConfig(ctx, s.T(), testApp.ID)

	install := s.createInstall(ctx, testApp.ID, "license-arn-backfill", "")
	loaded := s.reload(ctx, install.ID)

	s.Require().NoError(s.deps.Helpers.RecordMarketplaceLicenseARN(ctx, &loaded, ""))
	s.Nil(s.reload(ctx, install.ID).AWSMarketplaceLicenseARN)

	const arn = "arn:aws:license-manager::111122223333:license:l-backfilled"
	s.Require().NoError(s.deps.Helpers.RecordMarketplaceLicenseARN(ctx, &loaded, arn))
	got := s.reload(ctx, install.ID)
	s.Require().NotNil(got.AWSMarketplaceLicenseARN)
	s.Equal(arn, *got.AWSMarketplaceLicenseARN)
}
