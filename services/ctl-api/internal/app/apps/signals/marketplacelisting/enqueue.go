package marketplacelisting

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
)

// EnqueueIfManaged reconciles the listing after a sync, when Nuon manages a
// listing for the app. Previews of unmerged pull requests never touch the live
// listing.
func EnqueueIfManaged(ctx context.Context, db *gorm.DB, qc *queueclient.Client, appID, appConfigID string) error {
	preview, err := listings.IsPreviewConfig(ctx, db, appConfigID)
	if err != nil || preview {
		return err
	}
	listing, err := listings.Get(ctx, db, appID)
	if err != nil || listing == nil {
		return err
	}
	return Enqueue(ctx, qc, appID, "")
}

func Enqueue(ctx context.Context, qc *queueclient.Client, appID, changeSetID string) error {
	q, err := qc.GetQueueByOwnerAndName(ctx, appID, "apps", queuenames.AppSignalsQueueName)
	if err != nil {
		return fmt.Errorf("unable to get app queue: %w", err)
	}
	if _, err := qc.EnqueueSignal(ctx, &queueclient.EnqueueSignalRequest{
		QueueID: q.ID,
		Signal:  &Signal{AppID: appID, ChangeSetID: changeSetID},
	}); err != nil {
		return fmt.Errorf("unable to enqueue %s signal: %w", SignalType, err)
	}
	return nil
}
