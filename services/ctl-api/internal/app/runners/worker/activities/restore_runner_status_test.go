package activities

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type restoreRunnerStatusSuite struct {
	tests.BaseDBTestSuite
	app  *fxtest.App
	deps struct {
		fx.In
		DB     *gorm.DB `name:"psql"`
		Seeder *testseed.Seeder
		Acts   *Activities
	}
}

func TestRestoreRunnerStatusSuite(t *testing.T) {
	if os.Getenv("INTEGRATION") != "true" {
		t.Skip("INTEGRATION is not set, skipping")
	}
	suite.Run(t, new(restoreRunnerStatusSuite))
}

func (s *restoreRunnerStatusSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	s.app = fxtest.New(s.T(), append(
		tests.CtlApiFXOptionsWithMocks(tests.TestOpts{T: s.T(), CustomValidator: true}),
		fx.Provide(New, statusactivities.New),
		fx.Populate(&s.deps),
	)...)
	s.app.RequireStart()
	s.SetDB(s.deps.DB)
}

func (s *restoreRunnerStatusSuite) TearDownSuite() {
	s.app.RequireStop()
}

func (s *restoreRunnerStatusSuite) process(ctx context.Context, runnerID string, typ app.RunnerProcessType, status app.RunnerProcessStatus, age time.Duration) *app.RunnerProcess {
	p := &app.RunnerProcess{
		RunnerID: runnerID, Type: typ, CreatedAt: time.Now().Add(-age),
		CompositeStatus: app.NewCompositeStatus(ctx, app.Status(status)),
	}
	require.NoError(s.T(), s.deps.DB.WithContext(ctx).Create(p).Error)
	return p
}

func (s *restoreRunnerStatusSuite) TestProcessRecovery() {
	for name, tc := range map[string]struct {
		typ    app.RunnerProcessType
		runner app.RunnerStatus
		newer  app.RunnerProcessStatus
		want   app.RunnerStatus
	}{
		"install process restores the runner": {app.RunnerProcessTypeInstall, app.RunnerStatusOffline, "", app.RunnerStatusActive},
		"management process does not":         {app.RunnerProcessTypeMng, app.RunnerStatusOffline, "", app.RunnerStatusOffline},
		"disabled runner stays disabled":      {app.RunnerProcessTypeInstall, app.RunnerStatusDisabled, "", app.RunnerStatusDisabled},
		"replaced process does not":           {app.RunnerProcessTypeInstall, app.RunnerStatusOffline, app.RunnerProcessStatusOffline, app.RunnerStatusOffline},
	} {
		for _, batch := range []bool{false, true} {
			path := " per process"
			if batch {
				path = " batch"
			}
			s.Run(name+path, func() {
				ctx, _ := s.deps.Seeder.EnsureAccount(context.Background(), s.T())
				ctx, _ = s.deps.Seeder.EnsureOrg(ctx, s.T())
				group := &app.RunnerGroup{Type: app.RunnerGroupTypeInstall, OwnerType: "installs", OwnerID: "inl-restore"}
				require.NoError(s.T(), s.deps.DB.WithContext(ctx).Create(group).Error)
				v2 := app.NewCompositeStatus(ctx, app.Status(tc.runner))
				v2.Metadata = map[string]any{app.RunnerOfflineTSMetadataKey: time.Now().Unix()}
				runner := &app.Runner{RunnerGroupID: group.ID, Name: "default", Status: tc.runner, StatusV2: v2}
				require.NoError(s.T(), s.deps.DB.WithContext(ctx).Create(runner).Error)
				p := s.process(ctx, runner.ID, tc.typ, app.RunnerProcessStatusOffline, time.Hour)
				if tc.newer != "" {
					s.process(ctx, runner.ID, tc.typ, tc.newer, time.Minute)
				}

				if batch {
					_, ok := s.deps.Acts.handleBatchProcessActive(ctx, p, time.Now(), &BatchProcessHealthchecksResponse{})
					require.True(s.T(), ok)
				} else {
					_, err := s.deps.Acts.UpdateRunnerProcessStatus(ctx, UpdateRunnerProcessStatusRequest{
						ProcessID: p.ID, Status: app.RunnerProcessStatusActive, StatusDescription: "heartbeat received",
					})
					require.NoError(s.T(), err)
				}

				var got app.Runner
				require.NoError(s.T(), s.deps.DB.WithContext(ctx).First(&got, "id = ?", runner.ID).Error)
				require.Equal(s.T(), tc.want, got.Status)
				require.Equal(s.T(), app.Status(tc.want), got.StatusV2.Status)
				if tc.want == app.RunnerStatusActive {
					require.NotContains(s.T(), got.StatusV2.Metadata, app.RunnerOfflineTSMetadataKey)
				}
			})
		}
	}
}
