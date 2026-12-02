package syncstatus

import (
	"context"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/routing"
)

type RefreshWorkerParams struct {
	fx.In
	Lifecycle fx.Lifecycle
	DB        *gorm.DB `name:"psql"`
	Installs  *installhelpers.Helpers
	Blob      blobstore.Service
	Logger    *zap.Logger
}

func StartRefreshWorker(p RefreshWorkerParams) {
	s := New(p.DB, p.Installs, p.Blob, p.Logger)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	p.Lifecycle.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				defer close(done)
				s.runRefreshWorker(ctx)
			}()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			cancel()
			select {
			case <-done:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
}

func (s *Helpers) runRefreshWorker(ctx context.Context) {
	for ctx.Err() == nil {
		worked, err := s.refreshNext(ctx)
		if err != nil && ctx.Err() == nil {
			s.l.Warn("unable to claim install drift refresh", zap.Error(err))
		}
		if worked {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (s *Helpers) refreshNext(ctx context.Context) (bool, error) {
	ctx = routing.WithoutReplica(ctx)
	var installID string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL lock_timeout = '1s'").Error; err != nil {
			return err
		}
		var candidates []string
		if err := tx.Raw(`SELECT s.install_id
			FROM install_drift_sources_view_v1 s
			LEFT JOIN install_drift_refreshes r ON r.install_id = s.install_id
			WHERE s.source_version IS DISTINCT FROM r.observed_version
				AND COALESCE(r.next_attempt_at, '-infinity') <= now()
			ORDER BY COALESCE(r.next_attempt_at, '-infinity'), s.install_id
			LIMIT 1`).Scan(&candidates).Error; err != nil || len(candidates) == 0 {
			return err
		}
		return tx.Raw(`INSERT INTO install_drift_refreshes AS r (install_id, next_attempt_at)
			VALUES (?, now() + interval '5 minutes')
			ON CONFLICT (install_id) DO UPDATE SET next_attempt_at = EXCLUDED.next_attempt_at
			WHERE r.next_attempt_at <= now()
			RETURNING r.install_id`, candidates[0]).Scan(&installID).Error
	})
	if err != nil || installID == "" {
		return false, err
	}

	refreshCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	version, err := s.RefreshObservations(refreshCtx, installID)
	cancel()

	updates := map[string]any{"next_attempt_at": gorm.Expr("now()"), "attempts": 0}
	switch {
	case err != nil:
		s.l.Warn("unable to refresh install drift observations", zap.String("install_id", installID), zap.Error(err))
		updates["attempts"] = gorm.Expr("attempts + 1")
		updates["next_attempt_at"] = gorm.Expr("now() + least(interval '30 seconds' * power(2, least(attempts, 6)), interval '30 minutes')")
	case version != "":
		updates["observed_version"] = version
	}
	releaseCtx, release := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer release()
	return true, s.db.WithContext(releaseCtx).Model(&app.InstallDriftRefresh{}).
		Where(app.InstallDriftRefresh{InstallID: installID}).Updates(updates).Error
}
