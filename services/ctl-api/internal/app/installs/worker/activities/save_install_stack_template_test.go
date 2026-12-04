package activities

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

const (
	perInstallQuickLinkURL = "https://us-east-1.console.aws.amazon.com/cloudformation/home?region=us-east-1#/stacks/quickcreate?templateUrl=https://templates.example.com/templates/per-install.json&stackName=acme"
	sharedTemplateURL      = "https://templates.example.com/templates/astacme.json"
	sharedQuickLinkURL     = "https://us-east-1.console.aws.amazon.com/cloudformation/home?region=us-east-1#/stacks/quickcreate?templateUrl=" + sharedTemplateURL + "&stackName=acme&param_InstallID=inlacme"
)

type saveInstallStackTemplateTestSuite struct {
	tests.BaseDBTestSuite

	db     *gorm.DB
	seeder *testseed.Seeder
}

func TestSaveInstallStackTemplateSuite(t *testing.T) {
	tests.SkipIfNotIntegration(t)
	suite.Run(t, new(saveInstallStackTemplateTestSuite))
}

func (s *saveInstallStackTemplateTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()

	cfg, err := tests.LoadDBConfig()
	require.NoError(s.T(), err)
	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		cfg.DBHost, cfg.DBPort, cfg.DBUser, cfg.DBPassword, cfg.DBName, cfg.DBSSLMode)
	s.db, err = gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(s.T(), err)
	s.seeder = testseed.New(testseed.Params{DB: s.db})
	s.SetDB(s.db)
}

func (s *saveInstallStackTemplateTestSuite) TearDownSuite() {
	db, err := s.db.DB()
	require.NoError(s.T(), err)
	require.NoError(s.T(), db.Close())
}

func (s *saveInstallStackTemplateTestSuite) seedVersion() (context.Context, *app.InstallStackVersion) {
	t := s.T()
	ctx, _ := s.seeder.EnsureAccount(context.Background(), t)
	ctx, _ = s.seeder.EnsureOrg(ctx, t)
	a := s.seeder.CreateApp(ctx, t)
	cfg := s.seeder.CreateAppConfig(ctx, t, a.ID)
	install := s.seeder.CreateInstall(ctx, t, a)
	version := s.seeder.CreateInstallStackVersion(ctx, t, install.ID, install.InstallStack.ID, cfg.ID)
	require.NoError(t, s.db.WithContext(ctx).Model(version).Update("quick_link_url", perInstallQuickLinkURL).Error)
	return ctx, version
}

func (s *saveInstallStackTemplateTestSuite) reload(ctx context.Context, id string) app.InstallStackVersion {
	var got app.InstallStackVersion
	require.NoError(s.T(), s.db.WithContext(ctx).First(&got, "id = ?", id).Error)
	return got
}

func (s *saveInstallStackTemplateTestSuite) TestSharedTemplatePersistsTemplateAndQuickLinkURL() {
	ctx, version := s.seedVersion()

	acts := &Activities{db: s.db}
	require.NoError(s.T(), acts.SaveInstallStackVersionTemplate(ctx, &SaveInstallStackVersionTemplateRequest{
		ID:                 version.ID,
		Template:           []byte("{}"),
		Checksum:           "shared-checksum",
		AppStackTemplateID: "astacme",
		ParameterValues:    map[string]string{"InstallID": "inlacme"},
		TemplateURL:        sharedTemplateURL,
		QuickLinkURL:       sharedQuickLinkURL,
	}))

	got := s.reload(ctx, version.ID)
	s.Equal(sharedTemplateURL, got.TemplateURL)
	s.Equal(sharedQuickLinkURL, got.QuickLinkURL)
}

func (s *saveInstallStackTemplateTestSuite) TestPerInstallKeepsQuickLinkURL() {
	ctx, version := s.seedVersion()

	acts := &Activities{db: s.db}
	require.NoError(s.T(), acts.SaveInstallStackVersionTemplate(ctx, &SaveInstallStackVersionTemplateRequest{
		ID:       version.ID,
		Template: []byte("{}"),
		Checksum: "per-install-checksum",
	}))

	s.Equal(perInstallQuickLinkURL, s.reload(ctx, version.ID).QuickLinkURL)
}
