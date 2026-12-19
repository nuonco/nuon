package activities

import (
	"context"

	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/routing"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

// Jobs wait on the runner status, which the runner health check only refreshes every 15 minutes.
func (a *Activities) restoreRunnerStatus(ctx context.Context, p *app.RunnerProcess) {
	if p.Type != app.RunnerProcessTypeInstall {
		return
	}

	ctx = routing.WithoutReplica(ctx)
	presence, err := a.activeProcessPresence(ctx, []string{p.RunnerID})
	if err != nil {
		a.l.Warn("unable to check runner processes", zap.String("runner_id", p.RunnerID), zap.Error(err))
		return
	}
	if !presence[p.RunnerID].HasActiveInstall {
		return
	}

	if _, err := a.statusActivities.TransitionRunnerStatus(ctx, statusactivities.TransitionRunnerStatusRequest{
		RunnerID:          p.RunnerID,
		Status:            app.RunnerStatusActive,
		StatusDescription: "runner healthy",
		OnlyIfStatus:      generics.ToPtr(app.RunnerStatusOffline),
		Metadata:          map[string]any{app.RunnerOfflineTSMetadataKey: nil},
	}); err != nil {
		a.l.Warn("unable to restore runner status", zap.String("runner_id", p.RunnerID), zap.Error(err))
	}
}
