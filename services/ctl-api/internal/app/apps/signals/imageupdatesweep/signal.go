package imageupdatesweep

import (
	"fmt"
	"time"

	"go.temporal.io/sdk/workflow"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app/apps/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/log"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
)

const SignalType signal.SignalType = "app_image_update_sweep"

const maxSweepBranches = 100

type Signal struct {
	AppID string `json:"app_id"`
}

var (
	_ signal.Signal                   = (*Signal)(nil)
	_ signal.SignalWithMaxInFlightAge = (*Signal)(nil)
)

func (s *Signal) Type() signal.SignalType { return SignalType }

func (s *Signal) MaxInFlightAge() time.Duration { return time.Hour }

func (s *Signal) Validate(ctx workflow.Context) error {
	if s.AppID == "" {
		return fmt.Errorf("app_id is required")
	}
	return nil
}

func (s *Signal) Execute(ctx workflow.Context) error {
	l, err := log.WorkflowLogger(ctx)
	if err != nil {
		return fmt.Errorf("unable to get workflow logger: %w", err)
	}
	l = l.With(zap.String("app_id", s.AppID))

	resp, err := activities.AwaitScanAppImageUpdates(ctx, activities.ScanAppImageUpdatesRequest{
		AppID: s.AppID,
	}, &workflow.ActivityOptions{
		StartToCloseTimeout: 10 * time.Minute,
	})
	if err != nil {
		return fmt.Errorf("unable to scan app image updates: %w", err)
	}

	for _, skip := range resp.Skipped {
		l.Warn("image update scan skipped component",
			zap.String("component_config_connection_id", skip.ComponentConfigConnectionID),
			zap.String("component_id", skip.ComponentID),
			zap.String("reason", skip.Reason),
		)
	}

	if len(resp.Branches) > maxSweepBranches {
		l.Warn("image update sweep hit max branches",
			zap.Int("branches", len(resp.Branches)),
			zap.Int("max", maxSweepBranches),
		)
		resp.Branches = resp.Branches[:maxSweepBranches]
	}

	for _, branch := range resp.Branches {
		triggered, err := activities.AwaitTriggerImageUpdateBranchRun(ctx, activities.TriggerImageUpdateBranchRunRequest{
			Branch: branch,
		})
		if err != nil {
			l.Error("unable to trigger app branch run for image updates",
				zap.String("app_branch_id", branch.AppBranchID),
				zap.Int("components", len(branch.Components)),
				zap.String("tag", branch.Components[0].Tag),
				zap.String("digest", branch.Components[0].Digest),
				zap.Error(err),
			)
			continue
		}
		l.Info("triggered app branch run for image updates",
			zap.String("app_branch_id", branch.AppBranchID),
			zap.Int("components", len(branch.Components)),
			zap.String("tag", branch.Components[0].Tag),
			zap.String("digest", branch.Components[0].Digest),
			zap.String("run_id", triggered.RunID),
		)
	}

	l.Info("app image update sweep complete",
		zap.Int("branches", len(resp.Branches)),
		zap.Int("skipped", len(resp.Skipped)),
	)
	return nil
}
