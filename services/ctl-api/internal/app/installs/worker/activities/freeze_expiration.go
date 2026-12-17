package activities

import (
	"context"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
)

func StartFreezeExpiration(lc fx.Lifecycle, a *Activities) {
	h := syncstatus.New(a.db, a.helpers, a.blobSvc, a.l)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				defer close(done)
				ticker := time.NewTicker(15 * time.Second)
				defer ticker.Stop()
				for {
					if err := h.ExpireFreezes(ctx); err != nil && ctx.Err() == nil {
						a.l.Error("expire reconcile freezes", zap.Error(err))
					}
					select {
					case <-ctx.Done():
						return
					case <-ticker.C:
					}
				}
			}()
			return nil
		},
		OnStop: func(stop context.Context) error {
			cancel()
			select {
			case <-done:
				return nil
			case <-stop.Done():
				return stop.Err()
			}
		},
	})
}
