package helpers

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cronutil"
	emitterclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/emitter/client"
	queuesignal "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
)

const (
	AppImageUpdateSweepEmitter = "app-image-update-sweep"
	ImageUpdateSweepSignalType = "app_image_update_sweep"
	ImageUpdateSweepSchedule   = "0 * * * *"
)

func (h *Helpers) ensureAppImageUpdateSweep(ctx context.Context, appID, queueID string) error {
	var existing app.QueueEmitter
	err := h.db.WithContext(ctx).
		Where(app.QueueEmitter{QueueID: queueID, Name: AppImageUpdateSweepEmitter}).
		First(&existing).Error
	if err == nil {
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("unable to check %s emitter: %w", AppImageUpdateSweepEmitter, err)
	}

	if _, err := h.emitterClient.CreateEmitter(ctx, &emitterclient.CreateEmitterRequest{
		QueueID:         queueID,
		Name:            AppImageUpdateSweepEmitter,
		Description:     "Hourly image update sweep over app branch update_policy components",
		Mode:            app.QueueEmitterModeCron,
		CronSchedule:    ImageUpdateSweepSchedule,
		JitterWindow:    cronutil.MaxJitterWindow,
		SignalExpiresIn: time.Hour,
		SignalType:      ImageUpdateSweepSignalType,
		SignalTemplate:  queuesignal.NewRaw(ImageUpdateSweepSignalType, map[string]any{"app_id": appID}),
	}); err != nil {
		return fmt.Errorf("unable to create %s emitter: %w", AppImageUpdateSweepEmitter, err)
	}

	return nil
}
