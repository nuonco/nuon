package activities

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/config/syncer/installs"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/features"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type syncPlanDeps struct {
	fx.In
	DB       *gorm.DB `name:"psql"`
	Seed     *testseed.Seeder
	Features *features.Features
}

type syncPlanTestSuite struct {
	tests.BaseDBTestSuite
	app  *fxtest.App
	deps syncPlanDeps
	acts *Activities
}

func TestGetAppBranchInstallConfigSyncPlanSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
	}
	suite.Run(t, new(syncPlanTestSuite))
}

func (s *syncPlanTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	opts := tests.CtlApiFXOptionsWithMocks(tests.TestOpts{T: s.T(), CustomValidator: true})
	s.app = fxtest.New(s.T(), append(opts, fx.Populate(&s.deps))...)
	s.app.RequireStart()
	s.SetDB(s.deps.DB)
	s.acts = &Activities{db: s.deps.DB, features: s.deps.Features}
}

func (s *syncPlanTestSuite) TearDownSuite() {
	if s.app != nil {
		s.app.RequireStop()
	}
}

type syncPlanFixture struct {
	ctx         context.Context
	org         *app.Org
	app         *app.App
	install     *app.Install
	newConfigID string
}

func (s *syncPlanTestSuite) setLatestCommit(sha string, calls *int) {
	old := latestInstallsCommitSHA
	s.T().Cleanup(func() { latestInstallsCommitSHA = old })
	latestInstallsCommitSHA = func(context.Context, *Activities, *app.ConnectedGithubVCSConfig, *app.PublicGitVCSConfig) (string, error) {
		if calls != nil {
			*calls++
		}
		return sha, nil
	}
}

// fixture creates an install plus a new app config. managed is the managed_by metadata value (empty means
// unmanaged), flag toggles the org feature, and intermediate is the installs block of the new app config.
func (s *syncPlanTestSuite) fixture(managed string, flag bool, intermediate *config.InstallsConfig) *syncPlanFixture {
	ctx, _ := s.deps.Seed.EnsureAccount(context.Background(), s.T())
	ctx, org := s.deps.Seed.EnsureOrg(ctx, s.T())
	a := s.deps.Seed.CreateApp(ctx, s.T())
	cfg := s.deps.Seed.CreateBareAppConfig(ctx, s.T(), a.ID)
	s.deps.Seed.CreateAppSandboxConfig(ctx, s.T(), a.ID, cfg.ID)
	s.deps.Seed.CreateAppRunnerConfig(ctx, s.T(), a.ID, cfg.ID)
	inst := s.deps.Seed.CreateInstall(ctx, s.T(), a)

	if managed != "" {
		md := pgtype.Hstore{"managed_by": &managed}
		s.Require().NoError(s.deps.DB.WithContext(ctx).Model(&app.Install{}).Where("id = ?", inst.ID).Update("metadata", md).Error)
	}
	s.Require().NoError(s.deps.DB.WithContext(ctx).Model(&app.Org{}).Where("id = ?", org.ID).
		Update("features", map[string]bool{string(app.OrgFeatureAppInstallSyncing): flag}).Error)

	newCfg := &app.AppConfig{
		AppID: a.ID, Status: app.AppConfigStatusActive, CLIVersion: "development",
		StatusV2: app.NewCompositeStatus(ctx, app.Status(app.AppConfigStatusActive)),
	}
	if intermediate != nil {
		bs, err := json.Marshal(&config.AppConfig{InstallsConfig: intermediate})
		s.Require().NoError(err)
		newCfg.IntermediateConfig = &blobstore.Blob{}
		newCfg.IntermediateConfig.Set(string(bs))
	}
	s.Require().NoError(s.deps.DB.WithContext(ctx).Create(newCfg).Error)
	s.Require().NoError(s.deps.DB.WithContext(ctx).Create(&app.PublicGitVCSConfig{Repo: "acme/installs", Branch: "main", Directory: "installs", OrgID: org.ID}).Error)
	return &syncPlanFixture{ctx: ctx, org: org, app: a, install: inst, newConfigID: newCfg.ID}
}

func (s *syncPlanTestSuite) run(f *syncPlanFixture, runID string) *GetAppBranchInstallConfigSyncPlanOutput {
	out, err := s.acts.GetAppBranchInstallConfigSyncPlan(f.ctx, &GetAppBranchInstallConfigSyncPlanInput{
		InstallID: f.install.ID, NewAppConfigID: f.newConfigID, AppBranchRunID: runID,
	})
	s.Require().NoError(err)
	s.Require().NotNil(out)
	return out
}

var acmePublicRepo = &config.InstallsConfig{PublicRepo: &config.PublicRepoConfig{Repo: "acme/installs", Directory: "installs", Branch: "main"}}

// connectBranch creates an app branch and an active connection from the fixture install to it.
func (s *syncPlanTestSuite) connectBranch(f *syncPlanFixture) *app.AppBranch {
	branch := &app.AppBranch{AppID: f.app.ID, Name: "conn-" + f.install.ID}
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(branch).Error)
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(&app.InstallAppBranchConnection{
		InstallID: f.install.ID, AppBranchID: branch.ID, Active: true, ActivatedAt: time.Now(),
	}).Error)
	return branch
}

func (s *syncPlanTestSuite) TestNotManaged() {
	f := s.fixture("", true, acmePublicRepo)
	out := s.run(f, "")
	s.False(out.Enabled)
	s.Equal("not_managed", out.SkipReason)
}

func (s *syncPlanTestSuite) TestManagedByCLIValue() {
	s.setLatestCommit("abc123", nil)
	f := s.fixture(installs.ManagedByCLIInstallConfig, true, acmePublicRepo)
	out := s.run(f, "")
	s.True(out.Enabled)
	s.Empty(out.SkipReason)
}

func (s *syncPlanTestSuite) TestManagedByGitValue() {
	s.setLatestCommit("abc123", nil)
	f := s.fixture(installs.ManagedByGitInstallConfig, true, acmePublicRepo)
	out := s.run(f, "")
	s.True(out.Enabled)
	s.Empty(out.SkipReason)
}

func (s *syncPlanTestSuite) TestFlagOff() {
	f := s.fixture(installs.ManagedByCLIInstallConfig, false, acmePublicRepo)
	out := s.run(f, "")
	s.False(out.Enabled)
	s.Equal("feature_off", out.SkipReason)
}

func (s *syncPlanTestSuite) TestTableRepo() {
	s.setLatestCommit("abc123", nil)
	// the new app config points elsewhere, the table row must win
	f := s.fixture(installs.ManagedByCLIInstallConfig, true, &config.InstallsConfig{PublicRepo: &config.PublicRepoConfig{Repo: "acme/other", Directory: "x", Branch: "dev"}})
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(&app.AppInstallsConfig{
		AppID: f.app.ID, VCSType: "public", Repo: "acme/installs", Branch: "main", Directory: "installs", Source: "config",
	}).Error)
	s.connectBranch(f)
	out := s.run(f, "")
	s.True(out.Enabled)
	s.Equal("acme/installs", out.Repo)
	s.Equal("main", out.Branch)
	s.Equal("installs", out.InstallsDir)
	s.Equal("public", out.VCSType)
}

func (s *syncPlanTestSuite) TestFallbackToNewAppConfig() {
	s.setLatestCommit("abc123", nil)
	f := s.fixture(installs.ManagedByCLIInstallConfig, true, &config.InstallsConfig{PublicRepo: &config.PublicRepoConfig{Repo: "acme/installs", Branch: "main"}})
	s.connectBranch(f)
	out := s.run(f, "")
	s.True(out.Enabled)
	s.Equal("acme/installs", out.Repo)
	s.Equal("main", out.Branch)
	s.Equal(".", out.InstallsDir)
	s.Equal("public", out.VCSType)
}

func (s *syncPlanTestSuite) TestNoInstallsRepo() {
	f := s.fixture(installs.ManagedByCLIInstallConfig, true, nil)
	out := s.run(f, "")
	s.False(out.Enabled)
	s.Equal("no_installs_repo", out.SkipReason)
}

func (s *syncPlanTestSuite) TestMissingRunFallsBackToInstallBranch() {
	s.setLatestCommit("abc123", nil)
	f := s.fixture(installs.ManagedByCLIInstallConfig, true, acmePublicRepo)
	branch := s.connectBranch(f)
	out := s.run(f, "missing-run-id")
	s.True(out.Enabled)
	s.Equal(branch.ID, out.AppBranchID)
	s.Equal("latest", out.CommitSource)
}

func (s *syncPlanTestSuite) TestNoAppBranch() {
	s.setLatestCommit("abc123", nil)
	f := s.fixture(installs.ManagedByCLIInstallConfig, true, acmePublicRepo)
	out := s.run(f, "")
	s.False(out.Enabled)
	s.Equal("no_app_branch", out.SkipReason)
}

func (s *syncPlanTestSuite) TestPublicRepoWithoutVCSConfigRow() {
	s.setLatestCommit("abc123", nil)
	f := s.fixture(installs.ManagedByCLIInstallConfig, true, &config.InstallsConfig{PublicRepo: &config.PublicRepoConfig{Repo: "acme/missing", Branch: "main"}})
	s.connectBranch(f)
	out := s.run(f, "")
	s.False(out.Enabled)
	s.Equal("no_installs_repo", out.SkipReason)
}

func (s *syncPlanTestSuite) branchRun(f *syncPlanFixture, repo, sha string) *app.AppBranchRun {
	branch := &app.AppBranch{AppID: f.app.ID, Name: "main-" + f.install.ID}
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(branch).Error)
	bc := &app.AppBranchConfig{
		AppBranchID:        branch.ID,
		PublicGitVCSConfig: &app.PublicGitVCSConfig{Repo: repo, Directory: ".", Branch: "main"},
	}
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(bc).Error)
	run := &app.AppBranchRun{
		AppBranchID: branch.ID, AppBranchConfigID: bc.ID, Status: "pending",
		VCSConnectionCommit: &app.VCSConnectionCommit{SHA: sha},
	}
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(run).Error)
	return run
}

func (s *syncPlanTestSuite) TestSameRepoUsesRunCommit() {
	calls := 0
	s.setLatestCommit("latest999", &calls)
	f := s.fixture(installs.ManagedByCLIInstallConfig, true, acmePublicRepo)
	run := s.branchRun(f, "Acme/Installs", "runsha111")
	out := s.run(f, run.ID)
	s.True(out.Enabled)
	s.Equal("runsha111", out.CommitSHA)
	s.Equal("app_branch_run", out.CommitSource)
	s.Equal(run.AppBranchID, out.AppBranchID)
	s.Zero(calls)
}

func (s *syncPlanTestSuite) TestOtherRepoLatestCommit() {
	calls := 0
	s.setLatestCommit("latest999", &calls)
	f := s.fixture(installs.ManagedByCLIInstallConfig, true, acmePublicRepo)
	run := s.branchRun(f, "acme/app", "runsha111")
	out := s.run(f, run.ID)
	s.True(out.Enabled)
	s.Equal("latest999", out.CommitSHA)
	s.Equal("latest", out.CommitSource)
	s.Equal(1, calls)
}
