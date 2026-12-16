package listings

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
)

const (
	AutoPublishChangeSetPrefix = "nuon-auto-publish-"
	AutoPublishFailureCode     = "NUON_AUTO_PUBLISH_FAILED"
)

type AutoPublishDeps struct {
	DB      *gorm.DB
	L       *zap.Logger
	Catalog CatalogFactory
	// Stage stages and submits the package of the given config.
	Stage func(ctx context.Context, mp *app.AppAWSMarketplaceConfig) (*StagedPackage, error)
	// FinalAttempt reports whether a failed call will not be retried, so a
	// transient failure is only recorded once retries are exhausted.
	FinalAttempt func(ctx context.Context) bool
}

// AutoPublish stages and submits the Quick Launch package of the app's current
// config when it sets auto_publish_templates, the same way nuon marketplace
// stage --submit does. AWS Marketplace runs one change set per product at a
// time, so it waits while any change set on the product is running, then waits
// for the change set it submitted. ownedChangeSetID is that change set; once it
// finishes, the run is done and does not submit again.
func AutoPublish(ctx context.Context, d AutoPublishDeps, appID, ownedChangeSetID string) (*ReconcileResult, error) {
	mp, err := CurrentConfig(ctx, d.DB, appID)
	if err != nil {
		d.L.Info("skipping aws marketplace template auto publish", zap.String("app_id", appID), zap.Error(err))
		return done()
	}
	if !mp.AutoPublishTemplates || mp.SellerCloudConnectionID == "" || mp.PackageBucketName == "" || mp.SaaSProductID == "" {
		return done()
	}

	running, err := settlePending(ctx, d, mp)
	if err != nil {
		return nil, err
	}
	if running != nil {
		return &ReconcileResult{Next: NextWait, ChangeSetID: ownedChangeSetID}, nil
	}
	if ownedChangeSetID != "" {
		return done()
	}

	staged, err := d.Stage(ctx, mp)
	if awsmarketplace.IsResourceInUse(err) {
		return &ReconcileResult{Next: NextBusy}, nil
	}
	if err != nil {
		permanent := permanentStageError(err)
		if permanent || (d.FinalAttempt != nil && d.FinalAttempt(ctx)) {
			recordAutoPublishFailure(ctx, d, mp, err)
		}
		if permanent {
			return done()
		}
		return nil, err
	}
	submitted, err := PendingProductChangeSet(ctx, d.DB, mp.AppID, mp.SaaSProductID)
	if err != nil {
		return nil, err
	}
	if submitted != nil && submitted.ChangeSetID == staged.ChangeSetID {
		return &ReconcileResult{Next: NextWait, ChangeSetID: staged.ChangeSetID}, nil
	}
	return &ReconcileResult{Next: NextDone, ChangeSetID: staged.ChangeSetID}, nil
}

// settlePending refreshes the newest change set still running on the product
// and returns it if AWS has not finished it.
func settlePending(ctx context.Context, d AutoPublishDeps, mp *app.AppAWSMarketplaceConfig) (*app.AppAWSMarketplaceChangeSet, error) {
	pending, err := PendingProductChangeSet(ctx, d.DB, mp.AppID, mp.SaaSProductID)
	if err != nil || pending == nil {
		return nil, err
	}
	catalog, err := d.Catalog(ctx, mp.OrgID, mp.SellerCloudConnectionID)
	if err != nil {
		return nil, err
	}
	if _, err := RefreshChangeSet(ctx, d.DB, d.L, catalog, pending, 0); err != nil {
		return nil, err
	}
	if pending.Status.Terminal() {
		return nil, nil
	}
	return pending, nil
}

func permanentStageError(err error) bool {
	var userErr stderr.ErrUser
	return errors.As(err, &userErr) || awsmarketplace.IsValidation(err) || awsmarketplace.IsNotFound(err)
}

// recordAutoPublishFailure keeps one failed change set row per config, so the
// listing page shows why its template was not submitted. AWS never saw it, and
// a later failure of the same config replaces the row.
func recordAutoPublishFailure(ctx context.Context, d AutoPublishDeps, mp *app.AppAWSMarketplaceConfig, err error) {
	ctx = context.WithoutCancel(ctx)
	now := time.Now()
	id := AutoPublishChangeSetPrefix + mp.AppConfigID
	reason := err.Error()
	if userErr := (stderr.ErrUser{}); errors.As(err, &userErr) && userErr.Description != "" {
		reason = userErr.Description
	}
	txErr := d.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Unscoped().
			Where(app.AppAWSMarketplaceChangeSet{AppID: mp.AppID, ChangeSetID: id}).
			Delete(&app.AppAWSMarketplaceChangeSet{}).Error; err != nil {
			return err
		}
		return InsertChangeSet(ctx, tx, &app.AppAWSMarketplaceChangeSet{
			CreatedByID:        mp.CreatedByID,
			OrgID:              mp.OrgID,
			AppID:              mp.AppID,
			AppConfigID:        mp.AppConfigID,
			ChangeSetID:        id,
			Name:               id,
			EntityID:           mp.SaaSProductID,
			Kind:               app.AWSMarketplaceChangeSetKindQuickLaunchTemplate,
			Status:             app.AWSMarketplaceChangeSetStatusFailed,
			FailureCode:        AutoPublishFailureCode,
			FailureDescription: fmt.Sprintf("Nuon could not submit the Quick Launch template of app config %s automatically: %s", mp.AppConfigID, reason),
			RefreshedAt:        &now,
			FinishedAt:         &now,
		})
	})
	if txErr != nil {
		d.L.Warn("unable to record aws marketplace auto publish failure", zap.String("app_id", mp.AppID), zap.Error(txErr))
	}
}

// ClearAutoPublishFailures removes the app's auto publish failure rows once a
// template submission succeeds, so they no longer mark the listing as failed.
func ClearAutoPublishFailures(ctx context.Context, db *gorm.DB, appID string) error {
	if err := db.WithContext(ctx).Unscoped().
		Where(app.AppAWSMarketplaceChangeSet{AppID: appID, FailureCode: AutoPublishFailureCode}).
		Delete(&app.AppAWSMarketplaceChangeSet{}).Error; err != nil {
		return fmt.Errorf("unable to clear aws marketplace auto publish failures: %w", err)
	}
	return nil
}
