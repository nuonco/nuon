package buildselection_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/buildselection"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type buildSelectionPinLockDeps struct {
	fx.In

	DB   *gorm.DB `name:"psql"`
	Seed *testseed.Seeder
}

type BuildSelectionPinLockTestSuite struct {
	tests.BaseDBTestSuite

	app  *fxtest.App
	deps buildSelectionPinLockDeps
}

func TestBuildSelectionPinLockSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
		return
	}
	suite.Run(t, new(BuildSelectionPinLockTestSuite))
}

func (s *BuildSelectionPinLockTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()

	options := append(tests.CtlApiFXOptions(s.T()), fx.Populate(&s.deps))
	s.app = fxtest.New(s.T(), options...)
	s.app.RequireStart()
	s.SetDB(s.deps.DB)
}

func (s *BuildSelectionPinLockTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

// createAppBranchRun persists the minimal AppBranch/AppBranchConfig/AppBranchRun
// chain an AppStackTemplate's AppBranchRunID foreign key requires.
func (s *BuildSelectionPinLockTestSuite) createAppBranchRun(ctx context.Context, testApp *app.App, appConfigID string) *app.AppBranchRun {
	branch := &app.AppBranch{AppID: testApp.ID, Name: "main"}
	s.Require().NoError(s.deps.DB.WithContext(ctx).Create(branch).Error)
	branchConfig := &app.AppBranchConfig{AppBranchID: branch.ID}
	s.Require().NoError(s.deps.DB.WithContext(ctx).Create(branchConfig).Error)
	run := &app.AppBranchRun{
		AppBranchID:       branch.ID,
		AppBranchConfigID: branchConfig.ID,
		RunType:           app.AppBranchRunTypeGit,
		Status:            "running",
		AppConfigID:       appConfigID,
	}
	s.Require().NoError(s.deps.DB.WithContext(ctx).Create(run).Error)
	return run
}

// pinnedAWSAppConfigReadyToLock creates a pinned AppConfig with no components
// (so FreezeInTx's per-component validation is a no-op) and an active
// sandbox build, whose runner config is AWS, matching the "AWS config" cases
// in the plan's pin-and-lock table. It does not create an AppStackTemplate
// row: today's FreezeInTx would otherwise lock it unconditionally once the
// sandbox validates, which is exactly the behavior under test.
func (s *BuildSelectionPinLockTestSuite) pinnedAWSAppConfigReadyToLock(ctx context.Context, testApp *app.App) *app.AppConfig {
	cfg := s.deps.Seed.CreateBareAppConfig(ctx, s.T(), testApp.ID)
	sandboxCfg := s.deps.Seed.CreateAppSandboxConfig(ctx, s.T(), testApp.ID, cfg.ID)
	s.deps.Seed.CreateAppRunnerConfig(ctx, s.T(), testApp.ID, cfg.ID)

	sandboxBuild := &app.AppSandboxBuild{
		AppID:              testApp.ID,
		AppConfigID:        cfg.ID,
		AppSandboxConfigID: sandboxCfg.ID,
		Status:             app.AppSandboxBuildStatusActive,
		StatusDescription:  "active",
	}
	s.Require().NoError(s.deps.DB.WithContext(ctx).Create(sandboxBuild).Error)

	s.Require().NoError(s.deps.DB.WithContext(ctx).
		Model(&app.AppConfig{}).
		Where(app.AppConfig{ID: cfg.ID}).
		Updates(map[string]any{"builds_pinned": true, "sandbox_build_id": sandboxBuild.ID}).Error)
	cfg.BuildsPinned = true
	return cfg
}

// TestFreezeInTxOnAWSConfigWithNoTemplateAndNoSkipReasonIsRefused covers the
// plan's row: "FreezeInTx on an AWS config with no template and no skip
// reason | Lock is refused". Today FreezeInTx has no notion of
// AppStackTemplate at all, so it locks unconditionally once the sandbox
// validates -- this must fail until FreezeInTx requires a template or a
// recorded skip reason for an AWS app config before locking.
func (s *BuildSelectionPinLockTestSuite) TestFreezeInTxOnAWSConfigWithNoTemplateAndNoSkipReasonIsRefused() {
	ctx := context.Background()
	ctx, _ = s.deps.Seed.EnsureAccount(ctx, s.T())
	ctx, _ = s.deps.Seed.EnsureOrg(ctx, s.T())
	testApp := s.deps.Seed.CreateApp(ctx, s.T())
	cfg := s.pinnedAWSAppConfigReadyToLock(ctx, testApp)

	err := buildselection.FreezeInTx(ctx, s.deps.DB, cfg.ID, buildselection.RequireStackTemplate())
	s.Require().Error(err, "freezing an AWS config with no stack template and no skip reason must be refused")

	var reloaded app.AppConfig
	s.Require().NoError(s.deps.DB.WithContext(ctx).Unscoped().Where(app.AppConfig{ID: cfg.ID}).First(&reloaded).Error)
	s.False(reloaded.BuildsLocked, "config must not lock when the AWS stack template is missing")
}

// TestFreezeInTxLocksWithATemplateOrARecordedSkipReason covers the plan's row:
// "FreezeInTx with a template, or with a recorded skip reason | Config
// locks". NOTE: under today's stub FreezeInTx (which has no stack-template
// awareness at all) this case already locks unconditionally, so each subtest
// may pass before the real check is implemented. It is still required by the
// plan, and guards that adding the new check does not regress the success
// path once a template or skip reason exists.
func (s *BuildSelectionPinLockTestSuite) TestFreezeInTxLocksWithATemplateOrARecordedSkipReason() {
	ctx := context.Background()
	ctx, _ = s.deps.Seed.EnsureAccount(ctx, s.T())
	ctx, _ = s.deps.Seed.EnsureOrg(ctx, s.T())

	s.Run("template present", func() {
		testApp := s.deps.Seed.CreateApp(ctx, s.T())
		cfg := s.pinnedAWSAppConfigReadyToLock(ctx, testApp)
		run := s.createAppBranchRun(ctx, testApp, cfg.ID)

		tmpl := &app.AppStackTemplate{
			AppID:          testApp.ID,
			AppConfigID:    cfg.ID,
			AppBranchRunID: run.ID,
			Platform:       app.CloudPlatformAWS,
			Status:         app.NewCompositeStatus(ctx, app.StatusSuccess),
			Contents:       []byte(`{"Resources":{}}`),
			Checksum:       "deadbeef",
		}
		s.Require().NoError(s.deps.DB.WithContext(ctx).Create(tmpl).Error)
		s.Require().NoError(s.deps.DB.WithContext(ctx).
			Model(&app.AppConfig{}).
			Where(app.AppConfig{ID: cfg.ID}).
			Update("stack_template_id", tmpl.ID).Error)

		err := buildselection.FreezeInTx(ctx, s.deps.DB, cfg.ID, buildselection.RequireStackTemplate())
		s.Require().NoError(err)

		var reloaded app.AppConfig
		s.Require().NoError(s.deps.DB.WithContext(ctx).Where(app.AppConfig{ID: cfg.ID}).First(&reloaded).Error)
		s.True(reloaded.BuildsLocked)
	})

	s.Run("skip reason recorded", func() {
		testApp := s.deps.Seed.CreateApp(ctx, s.T())
		cfg := s.pinnedAWSAppConfigReadyToLock(ctx, testApp)
		run := s.createAppBranchRun(ctx, testApp, cfg.ID)

		tmpl := &app.AppStackTemplate{
			AppID:          testApp.ID,
			AppConfigID:    cfg.ID,
			AppBranchRunID: run.ID,
			Platform:       app.CloudPlatformAWS,
			Status:         app.NewCompositeStatus(ctx, app.AppStackTemplateStatusSkipped),
			SkipReason:     "runner nested template predates v0.4.0",
		}
		s.Require().NoError(s.deps.DB.WithContext(ctx).Create(tmpl).Error)
		s.Require().NoError(s.deps.DB.WithContext(ctx).
			Model(&app.AppConfig{}).
			Where(app.AppConfig{ID: cfg.ID}).
			Update("stack_template_id", tmpl.ID).Error)

		err := buildselection.FreezeInTx(ctx, s.deps.DB, cfg.ID, buildselection.RequireStackTemplate())
		s.Require().NoError(err)

		var reloaded app.AppConfig
		s.Require().NoError(s.deps.DB.WithContext(ctx).Where(app.AppConfig{ID: cfg.ID}).First(&reloaded).Error)
		s.True(reloaded.BuildsLocked)
	})
}

// TestFreezeInTxOnRunnerTypeWithNoStackLocksWithoutTemplate covers the plan's
// row: "FreezeInTx on a runner type with no stack | Config locks without a
// template". A local runner has no CloudFormation/ARM stack at all, so no
// AppStackTemplate is ever created for it, and locking must not require one.
func (s *BuildSelectionPinLockTestSuite) TestFreezeInTxOnRunnerTypeWithNoStackLocksWithoutTemplate() {
	ctx := context.Background()
	ctx, _ = s.deps.Seed.EnsureAccount(ctx, s.T())
	ctx, _ = s.deps.Seed.EnsureOrg(ctx, s.T())
	testApp := s.deps.Seed.CreateApp(ctx, s.T())

	cfg := s.deps.Seed.CreateBareAppConfig(ctx, s.T(), testApp.ID)
	sandboxCfg := s.deps.Seed.CreateAppSandboxConfig(ctx, s.T(), testApp.ID, cfg.ID)
	s.Require().NoError(s.deps.DB.WithContext(ctx).Create(&app.AppRunnerConfig{
		AppID:       testApp.ID,
		AppConfigID: cfg.ID,
		Type:        app.AppRunnerTypeLocal,
	}).Error)

	sandboxBuild := &app.AppSandboxBuild{
		AppID:              testApp.ID,
		AppConfigID:        cfg.ID,
		AppSandboxConfigID: sandboxCfg.ID,
		Status:             app.AppSandboxBuildStatusActive,
		StatusDescription:  "active",
	}
	s.Require().NoError(s.deps.DB.WithContext(ctx).Create(sandboxBuild).Error)

	s.Require().NoError(s.deps.DB.WithContext(ctx).
		Model(&app.AppConfig{}).
		Where(app.AppConfig{ID: cfg.ID}).
		Updates(map[string]any{"builds_pinned": true, "sandbox_build_id": sandboxBuild.ID}).Error)

	err := buildselection.FreezeInTx(ctx, s.deps.DB, cfg.ID, buildselection.RequireStackTemplate())
	s.Require().NoError(err)

	var reloaded app.AppConfig
	s.Require().NoError(s.deps.DB.WithContext(ctx).Where(app.AppConfig{ID: cfg.ID}).First(&reloaded).Error)
	s.True(reloaded.BuildsLocked)
	s.False(reloaded.StackTemplateID.Valid, "a local runner config must lock with no stack template at all")
}

// TestFreezeInTxWithoutRequireStackTemplateLocksAWSConfigWithNoTemplate covers
// the plan's guard: FreezeInTx WITHOUT buildselection.RequireStackTemplate()
// must keep locking an AWS app config that has no stack template at all,
// exactly as it does today. This passes before and after the real
// RequireStackTemplate enforcement is implemented, since it never opts in.
func (s *BuildSelectionPinLockTestSuite) TestFreezeInTxWithoutRequireStackTemplateLocksAWSConfigWithNoTemplate() {
	ctx := context.Background()
	ctx, _ = s.deps.Seed.EnsureAccount(ctx, s.T())
	ctx, _ = s.deps.Seed.EnsureOrg(ctx, s.T())
	testApp := s.deps.Seed.CreateApp(ctx, s.T())
	cfg := s.pinnedAWSAppConfigReadyToLock(ctx, testApp)

	err := buildselection.FreezeInTx(ctx, s.deps.DB, cfg.ID)
	s.Require().NoError(err, "freezing an AWS config with no stack template must lock when RequireStackTemplate is not passed")

	var reloaded app.AppConfig
	s.Require().NoError(s.deps.DB.WithContext(ctx).Where(app.AppConfig{ID: cfg.ID}).First(&reloaded).Error)
	s.True(reloaded.BuildsLocked)
	s.False(reloaded.StackTemplateID.Valid, "no stack template is required when RequireStackTemplate is not passed")
}

// TestWithMutableConfigRejectsChangingStackTemplateIDAfterLock covers the
// plan's row: "Change StackTemplateID after lock | Rejected by
// WithMutableConfig". WithMutableConfig already refuses any mutation once
// BuildsLocked is set, so this guards existing behavior continuing to cover
// the new StackTemplateID field, rather than adding a new code path.
func (s *BuildSelectionPinLockTestSuite) TestWithMutableConfigRejectsChangingStackTemplateIDAfterLock() {
	ctx := context.Background()
	ctx, _ = s.deps.Seed.EnsureAccount(ctx, s.T())
	ctx, _ = s.deps.Seed.EnsureOrg(ctx, s.T())
	testApp := s.deps.Seed.CreateApp(ctx, s.T())
	cfg := s.pinnedAWSAppConfigReadyToLock(ctx, testApp)
	run := s.createAppBranchRun(ctx, testApp, cfg.ID)

	tmpl := &app.AppStackTemplate{
		AppID:          testApp.ID,
		AppConfigID:    cfg.ID,
		AppBranchRunID: run.ID,
		Platform:       app.CloudPlatformAWS,
		Status:         app.NewCompositeStatus(ctx, app.StatusSuccess),
		Contents:       []byte(`{"Resources":{}}`),
	}
	s.Require().NoError(s.deps.DB.WithContext(ctx).Create(tmpl).Error)
	s.Require().NoError(s.deps.DB.WithContext(ctx).
		Model(&app.AppConfig{}).
		Where(app.AppConfig{ID: cfg.ID}).
		Updates(map[string]any{"stack_template_id": tmpl.ID, "builds_locked": true}).Error)

	otherTmpl := &app.AppStackTemplate{
		AppID:          testApp.ID,
		AppConfigID:    cfg.ID,
		AppBranchRunID: run.ID,
		Platform:       app.CloudPlatformAWS,
		Status:         app.NewCompositeStatus(ctx, app.StatusSuccess),
		Contents:       []byte(`{"Resources":{}}`),
	}
	s.Require().NoError(s.deps.DB.WithContext(ctx).Create(otherTmpl).Error)

	err := buildselection.WithMutableConfig(ctx, s.deps.DB, cfg.ID, func(tx *gorm.DB, mutCfg *app.AppConfig) error {
		return tx.Model(&app.AppConfig{}).Where(app.AppConfig{ID: mutCfg.ID}).
			Update("stack_template_id", otherTmpl.ID).Error
	})
	s.Require().Error(err, "a locked app config must reject changing StackTemplateID")

	var reloaded app.AppConfig
	s.Require().NoError(s.deps.DB.WithContext(ctx).Where(app.AppConfig{ID: cfg.ID}).First(&reloaded).Error)
	s.Equal(tmpl.ID, reloaded.StackTemplateID.String, "StackTemplateID must be unchanged after the rejected mutation")
}
