package activities

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/buildselection"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/validator"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type redeployableBuildsTestSuite struct {
	tests.BaseDBTestSuite

	db     *gorm.DB
	seeder *testseed.Seeder
	acts   *Activities
}

func TestRedeployableBuildsSuite(t *testing.T) {
	tests.SkipIfNotIntegration(t)
	suite.Run(t, new(redeployableBuildsTestSuite))
}

func (s *redeployableBuildsTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()

	cfg, err := tests.LoadDBConfig()
	s.Require().NoError(err)
	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		cfg.DBHost, cfg.DBPort, cfg.DBUser, cfg.DBPassword, cfg.DBName, cfg.DBSSLMode)
	s.db, err = gorm.Open(postgres.Open(dsn), &gorm.Config{})
	s.Require().NoError(err)
	s.seeder = testseed.New(testseed.Params{DB: s.db})
	s.SetDB(s.db)
	s.acts = &Activities{
		db:          s.db,
		v:           validator.New(),
		helpers:     helpers.New(helpers.Params{DB: s.db}),
		appsHelpers: appshelpers.New(appshelpers.Params{DB: s.db}),
	}
}

func (s *redeployableBuildsTestSuite) TearDownSuite() {
	db, err := s.db.DB()
	s.Require().NoError(err)
	s.Require().NoError(db.Close())
}

type redeployFixture struct {
	ctx           context.Context
	appID         string
	cfgID         string
	sandboxCfgID  string
	install       *app.Install
	componentID   string
	icID          string
	cccID         string
	selectedBuild string
	selectedSbx   string
	runID         string
	otherRunID    string
}

func (s *redeployableBuildsTestSuite) fixture(pinned bool) redeployFixture {
	t := s.T()
	ctx, _ := s.seeder.EnsureAccount(context.Background(), t)
	ctx, _ = s.seeder.EnsureOrg(ctx, t)

	a := s.seeder.CreateApp(ctx, t)
	cfg := s.seeder.CreateAppConfig(ctx, t, a.ID)
	install := s.seeder.CreateInstall(ctx, t, a)
	comp := s.seeder.CreateComponent(ctx, t, a.ID, app.ComponentTypeHelmChart)
	ccc := s.seeder.CreateHelmComponentConfigConnection(ctx, t, comp.ID, cfg.ID)
	ic := s.seeder.CreateInstallComponent(ctx, t, install.ID, comp.ID)

	f := redeployFixture{
		ctx: ctx, appID: a.ID, cfgID: cfg.ID, sandboxCfgID: install.AppSandboxConfigID,
		install: install, componentID: comp.ID, icID: ic.ID, cccID: ccc.ID,
	}
	branchID, runID := s.branchRun(f, "main")
	_, f.otherRunID = s.branchRun(f, "other")
	f.runID = runID
	f.selectedBuild = s.componentBuild(f, runID, app.ComponentBuildStatusActive)
	f.selectedSbx = s.sandboxBuild(f, runID, app.AppSandboxBuildStatusActive)

	require.NoError(t, s.db.WithContext(ctx).Model(&app.ComponentConfigConnection{}).
		Where(app.ComponentConfigConnection{ID: ccc.ID}).
		Update("latest_build_id", f.selectedBuild).Error)
	require.NoError(t, s.db.WithContext(ctx).Model(&app.AppConfig{}).
		Where(app.AppConfig{ID: cfg.ID}).
		Updates(map[string]any{
			"builds_pinned":    pinned,
			"builds_locked":    pinned,
			"app_branch_id":    generics.NewNullString(branchID),
			"sandbox_build_id": generics.NewNullString(f.selectedSbx),
		}).Error)
	return f
}

func (s *redeployableBuildsTestSuite) branchRun(f redeployFixture, name string) (branchID, runID string) {
	branch := app.AppBranch{AppID: f.appID, Name: name}
	s.Require().NoError(s.db.WithContext(f.ctx).Create(&branch).Error)
	cfg := app.AppBranchConfig{AppBranchID: branch.ID}
	s.Require().NoError(s.db.WithContext(f.ctx).Create(&cfg).Error)
	run := app.AppBranchRun{AppBranchID: branch.ID, AppBranchConfigID: cfg.ID}
	s.Require().NoError(s.db.WithContext(f.ctx).Create(&run).Error)
	return branch.ID, run.ID
}

func (s *redeployableBuildsTestSuite) componentBuild(f redeployFixture, runID string, status app.ComponentBuildStatus) string {
	bld := s.seeder.CreateComponentBuild(f.ctx, s.T(), f.cccID)
	updates := map[string]any{"status": status}
	if runID != "" {
		updates["app_branch_run_id"] = runID
	}
	s.Require().NoError(s.db.WithContext(f.ctx).Model(&app.ComponentBuild{}).
		Where(app.ComponentBuild{ID: bld.ID}).Updates(updates).Error)
	return bld.ID
}

func (s *redeployableBuildsTestSuite) sandboxBuild(f redeployFixture, runID string, status app.AppSandboxBuildStatus) string {
	bld := app.AppSandboxBuild{AppID: f.appID, AppConfigID: f.cfgID, AppSandboxConfigID: f.sandboxCfgID, Status: status}
	if runID != "" {
		bld.AppBranchRunID = &runID
	}
	s.Require().NoError(s.db.WithContext(f.ctx).Create(&bld).Error)
	return bld.ID
}

func (s *redeployableBuildsTestSuite) apply(f redeployFixture, buildID, sandboxBuildID string) {
	now := time.Now()
	deploy := s.seeder.CreateInstallDeploy(f.ctx, s.T(), f.icID, buildID)
	s.Require().NoError(s.db.WithContext(f.ctx).Model(&app.InstallDeploy{}).
		Where(app.InstallDeploy{ID: deploy.ID}).Update("applied_at", now).Error)
	s.Require().NoError(s.db.WithContext(f.ctx).Create(&app.InstallSandboxRun{
		InstallID:          f.install.ID,
		InstallSandboxID:   &f.install.InstallSandbox.ID,
		AppSandboxConfigID: f.sandboxCfgID,
		AppSandboxBuildID:  sandboxBuildID,
		RunType:            app.SandboxRunTypeProvision,
		Status:             app.SandboxRunStatusActive,
		AppliedAt:          &now,
	}).Error)
}

func (s *redeployableBuildsTestSuite) redeployable(f redeployFixture) map[string]string {
	ids, err := s.acts.GetRedeployableBuildIDs(f.ctx, GetRedeployableBuildIDsRequest{InstallID: f.install.ID, AppConfigID: f.cfgID})
	s.Require().NoError(err)
	return ids
}

func (s *redeployableBuildsTestSuite) createDeploy(f redeployFixture, buildID string) (*app.InstallDeploy, error) {
	return s.acts.CreateInstallDeploy(f.ctx, CreateInstallDeployRequest{
		InstallID: f.install.ID, ComponentID: f.componentID, BuildID: buildID, Type: app.InstallDeployTypeApply,
	})
}

func (s *redeployableBuildsTestSuite) reprovision(f redeployFixture, buildID string) string {
	flw := s.seeder.CreateWorkflow(f.ctx, s.T(), f.install.ID, app.WorkflowTypeInputUpdate)
	run, err := s.acts.CreateSandboxRun(f.ctx, CreateSandboxRunRequest{
		InstallID: f.install.ID, RunType: app.SandboxRunTypeReprovision, WorkflowID: flw.ID, AppSandboxBuildID: buildID,
	})
	s.Require().NoError(err)
	build, err := s.acts.GetLatestActiveSandboxBuild(f.ctx, GetLatestActiveSandboxBuildRequest{AppConfigID: f.cfgID, SandboxRunID: run.ID})
	s.Require().NoError(err)
	return build.ID
}

func (s *redeployableBuildsTestSuite) TestOnBranchBuildsAreRedeployed() {
	f := s.fixture(true)
	build := s.componentBuild(f, f.runID, app.ComponentBuildStatusActive)
	sandbox := s.sandboxBuild(f, f.runID, app.AppSandboxBuildStatusActive)
	s.apply(f, build, sandbox)

	ids := s.redeployable(f)
	s.Require().Equal(map[string]string{f.componentID: build, "sandbox": sandbox}, ids)

	deploy, err := s.createDeploy(f, ids[f.componentID])
	s.Require().NoError(err)
	s.Require().Equal(build, deploy.ComponentBuildID)
	s.Require().Equal(sandbox, s.reprovision(f, ids["sandbox"]))
}

func (s *redeployableBuildsTestSuite) TestDisallowedBuildsFallBackToSelected() {
	for name, tc := range map[string]struct {
		onBranch      func(redeployFixture) string
		buildStatus   app.ComponentBuildStatus
		sandboxStatus app.AppSandboxBuildStatus
		rejected      bool
	}{
		"other branch":  {func(f redeployFixture) string { return f.otherRunID }, app.ComponentBuildStatusActive, app.AppSandboxBuildStatusActive, true},
		"no branch run": {func(redeployFixture) string { return "" }, app.ComponentBuildStatusActive, app.AppSandboxBuildStatusActive, true},
		"not active":    {func(f redeployFixture) string { return f.runID }, app.ComponentBuildStatusError, app.AppSandboxBuildStatusError, false},
	} {
		s.Run(name, func() {
			f := s.fixture(true)
			build := s.componentBuild(f, tc.onBranch(f), tc.buildStatus)
			s.apply(f, build, s.sandboxBuild(f, tc.onBranch(f), tc.sandboxStatus))

			if tc.rejected {
				_, err := s.createDeploy(f, build)
				s.Require().ErrorIs(err, buildselection.ErrBuildNotAllowed)
			}

			ids := s.redeployable(f)
			s.Require().Empty(ids)

			selected, err := s.acts.GetComponentBuildForConfigConnection(f.ctx, GetComponentBuildForConfigConnectionRequest{ComponentConfigConnectionID: f.cccID})
			s.Require().NoError(err)
			s.Require().Equal(f.selectedBuild, selected.ID)
			_, err = s.createDeploy(f, selected.ID)
			s.Require().NoError(err)
			s.Require().Equal(f.selectedSbx, s.reprovision(f, ids["sandbox"]))
		})
	}
}

func (s *redeployableBuildsTestSuite) TestUnpinnedConfigKeepsAppliedBuilds() {
	f := s.fixture(false)
	build := s.componentBuild(f, "", app.ComponentBuildStatusActive)
	sandbox := s.sandboxBuild(f, "", app.AppSandboxBuildStatusActive)
	s.apply(f, build, sandbox)

	s.Require().Equal(map[string]string{f.componentID: build, "sandbox": sandbox}, s.redeployable(f))
}
