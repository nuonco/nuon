package marketplacelisting

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
)

// EnqueueIfManaged reconciles the listing after a sync, when Nuon manages a
// listing for the app or the synced config publishes its template
// automatically. Previews of unmerged pull requests never touch the live
// listing, and neither do branches other than the one that owns it.
func EnqueueIfManaged(ctx context.Context, db *gorm.DB, qc *queueclient.Client, appID, appConfigID string) error {
	preview, err := listings.IsPreviewConfig(ctx, db, appConfigID)
	if err != nil || preview {
		return err
	}
	drives, err := listings.DrivesListing(ctx, db, appID, appConfigID)
	if err != nil || !drives {
		return err
	}
	listing, err := listings.Get(ctx, db, appID)
	if err != nil {
		return err
	}
	if listing == nil {
		autoPublish, err := autoPublishesTemplates(ctx, db, appConfigID)
		if err != nil || !autoPublish {
			return err
		}
	}
	return Enqueue(ctx, db, qc, appID, "")
}

func autoPublishesTemplates(ctx context.Context, db *gorm.DB, appConfigID string) (bool, error) {
	var count int64
	if err := db.WithContext(ctx).
		Model(&app.AppAWSMarketplaceConfig{}).
		Where(app.AppAWSMarketplaceConfig{AppConfigID: appConfigID, AutoPublishTemplates: true}).
		Count(&count).Error; err != nil {
		return false, fmt.Errorf("unable to get aws marketplace config: %w", err)
	}
	return count > 0, nil
}

// Enqueue sends the listing signal to the app's marketplace listing queue,
// which runs one signal at a time. A sync that carries no change set to wait on
// is dropped when one is already queued, because that signal has not started
// and reads the newest config when it does. A sync that arrives while a signal
// is running queues one follow-up behind it, so the newest config is always
// processed after the running signal finishes.
func Enqueue(ctx context.Context, db *gorm.DB, qc *queueclient.Client, appID, changeSetID string) error {
	spec, ok := queuenames.SpecByName(queuenames.OwnerApps, queuenames.AppMarketplaceListingQueueName)
	if !ok {
		return fmt.Errorf("app queue %q is not registered", queuenames.AppMarketplaceListingQueueName)
	}
	q, err := qc.Create(ctx, &queueclient.CreateQueueRequest{
		OwnerID:         appID,
		OwnerType:       queuenames.OwnerApps,
		Namespace:       "apps",
		Name:            spec.Name,
		MaxInFlight:     spec.MaxInFlight,
		MaxDepth:        spec.MaxDepth,
		SkipRestartHint: true,
	})
	if err != nil {
		return fmt.Errorf("unable to get app queue: %w", err)
	}
	if changeSetID == "" {
		queued, err := hasQueuedSync(ctx, db, q.ID)
		if err != nil || queued {
			return err
		}
	}
	if _, err := qc.EnqueueSignal(ctx, &queueclient.EnqueueSignalRequest{
		QueueID: q.ID,
		Signal:  &Signal{AppID: appID, ChangeSetID: changeSetID},
	}); err != nil {
		return fmt.Errorf("unable to enqueue %s signal: %w", SignalType, err)
	}
	return nil
}

func hasQueuedSync(ctx context.Context, db *gorm.DB, queueID string) (bool, error) {
	var queued []app.QueueSignal
	if err := db.WithContext(ctx).
		Where(app.QueueSignal{QueueID: queueID, Type: SignalType}).
		Where("status->>'status' = ?", string(app.StatusQueued)).
		Find(&queued).Error; err != nil {
		return false, fmt.Errorf("unable to list queued %s signals: %w", SignalType, err)
	}
	for _, qs := range queued {
		if sig, ok := qs.Signal.Signal.(*Signal); ok && sig.ChangeSetID == "" {
			return true, nil
		}
	}
	return false, nil
}
