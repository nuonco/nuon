package marketplacelisting

import (
	"context"
	"fmt"
	"time"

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
	if appID == "" || appConfigID == "" {
		return fmt.Errorf("app ID and app config ID are required")
	}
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

// queuedSyncFreshness bounds how long a queued sync suppresses later ones. An
// idle queue starts a queued signal within seconds, so one still waiting after
// this long is either stuck or behind a signal polling a slow change set, which
// can take hours. Queueing another sync is safe in both cases: a stuck row no
// longer drops every later sync, and behind a long-running signal at most one
// extra sync queues per interval. A sync past the queue's depth of 10 fails to
// enqueue, which is harmless while that many queued signals each read the
// newest config.
const queuedSyncFreshness = 15 * time.Minute

// Enqueue sends the listing signal to the app's marketplace listing queue,
// which runs one signal at a time. A sync that carries no change set to wait on
// is dropped when one was queued within queuedSyncFreshness and has not
// started, because that signal reads the newest config when it does. A sync
// that arrives while a signal is running queues one follow-up behind it, so
// the newest config is always processed after the running signal finishes.
func Enqueue(ctx context.Context, db *gorm.DB, qc *queueclient.Client, appID, changeSetID string) error {
	if appID == "" {
		return fmt.Errorf("app ID is required")
	}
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
		// Concurrent syncs can both pass this check, and a queued sync older than queuedSyncFreshness never suppresses one; the extra run is harmless because it only submits when the config hash changed.
		queued, err := hasQueuedSync(ctx, db, q.ID, time.Now().Add(-queuedSyncFreshness))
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

func hasQueuedSync(ctx context.Context, db *gorm.DB, queueID string, since time.Time) (bool, error) {
	if queueID == "" {
		return false, fmt.Errorf("queue ID is required")
	}
	var queued []app.QueueSignal
	if err := db.WithContext(ctx).
		Where(app.QueueSignal{QueueID: queueID, Type: SignalType}).
		Where("status->>'status' = ?", string(app.StatusQueued)).
		Where("created_at > ?", since).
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
