package listings

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
)

type Next string

const (
	NextDone Next = "done"
	NextWait Next = "wait"
	NextBusy Next = "busy"
)

// A reconcile that stops refreshing its change set for this long has died, and
// the next one takes the change set over.
const abandonedAfter = 5 * time.Minute

type CatalogFactory func(ctx context.Context, orgID, connectionID string) (awsmarketplace.CatalogClient, error)

type ReconcileDeps struct {
	DB      *gorm.DB
	L       *zap.Logger
	Catalog CatalogFactory
	URLs    awsmarketplace.DeliveryURLs
}

type ReconcileResult struct {
	Next        Next   `json:"next"`
	ChangeSetID string `json:"change_set_id,omitempty"`
}

func done() (*ReconcileResult, error) { return &ReconcileResult{Next: NextDone}, nil }

// Reconcile makes one idempotent pass over the app's managed listing: it settles
// the change set in flight, then submits at most one change set for whatever
// still differs from config. ownedChangeSetID is the change set the caller is
// waiting on; a fresh change set owned by another caller is left alone.
func Reconcile(ctx context.Context, d ReconcileDeps, appID, ownedChangeSetID string) (*ReconcileResult, error) {
	listing, err := Get(ctx, d.DB, appID)
	if err != nil {
		return nil, err
	}
	if listing == nil {
		return done()
	}
	mp, err := LatestSellerConfig(ctx, d.DB, appID)
	if err != nil {
		d.L.Info("skipping aws marketplace listing reconcile", zap.String("app_id", appID), zap.Error(err))
		return done()
	}
	catalog, err := d.Catalog(ctx, listing.OrgID, mp.SellerCloudConnectionID)
	if err != nil {
		return nil, err
	}

	pending, err := PendingListingChangeSet(ctx, d.DB, appID)
	if err != nil {
		return nil, err
	}
	if pending != nil {
		publish := pending.Kind == app.AWSMarketplaceChangeSetKindListingPublish
		if !publish && pending.ChangeSetID != ownedChangeSetID && !abandoned(pending) {
			return done()
		}
		live, err := RefreshChangeSet(ctx, d.DB, d.L, catalog, pending, 0)
		if err != nil {
			return nil, err
		}
		if !pending.Status.Terminal() {
			if publish {
				return done()
			}
			return &ReconcileResult{Next: NextWait, ChangeSetID: pending.ChangeSetID}, nil
		}
		stop, err := settle(ctx, d, catalog, listing, pending, live)
		if err != nil || stop {
			return &ReconcileResult{Next: NextDone}, err
		}
	}

	if listing.SaaSProductID == "" {
		if err := SettleCreate(ctx, d.DB, d.L, catalog, listing); err != nil {
			return nil, err
		}
		if listing.SaaSProductID == "" {
			return done()
		}
	}

	return steady(ctx, d, catalog, listing, mp.Listing)
}

func abandoned(cs *app.AppAWSMarketplaceChangeSet) bool {
	last := cs.CreatedAt
	if cs.RefreshedAt != nil {
		last = *cs.RefreshedAt
	}
	return time.Since(last) > abandonedAfter
}

// SettleCreate finishes a listing whose create change set ended while nobody
// was watching it.
func SettleCreate(ctx context.Context, db *gorm.DB, l *zap.Logger, catalog awsmarketplace.CatalogClient, listing *app.AppAWSMarketplaceListing) error {
	if listing.SaaSProductID != "" || listing.CreateChangeSetID == "" || listing.Status == app.AWSMarketplaceListingStatusFailed {
		return nil
	}
	var cs app.AppAWSMarketplaceChangeSet
	res := db.WithContext(ctx).Where(app.AppAWSMarketplaceChangeSet{AppID: listing.AppID, ChangeSetID: listing.CreateChangeSetID}).Limit(1).Find(&cs)
	if res.Error != nil {
		return fmt.Errorf("unable to get create change set: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil
	}
	live, err := RefreshChangeSet(ctx, db, l, catalog, &cs, 0)
	if err != nil {
		return err
	}
	switch cs.Status {
	case app.AWSMarketplaceChangeSetStatusSucceeded:
		if live == nil {
			if live, err = catalog.DescribeChangeSet(ctx, cs.ChangeSetID); err != nil {
				return err
			}
		}
		return completeCreate(ctx, db, catalog, listing, &cs, live)
	case app.AWSMarketplaceChangeSetStatusFailed, app.AWSMarketplaceChangeSetStatusCancelled:
		return SetStatus(ctx, db, listing, app.AWSMarketplaceListingStatusFailed, failureDescription(&cs))
	}
	return nil
}

// SettlePublish records the outcome of a publish change set AWS finished
// reviewing.
func SettlePublish(ctx context.Context, db *gorm.DB, listing *app.AppAWSMarketplaceListing, cs *app.AppAWSMarketplaceChangeSet) error {
	if cs.Kind != app.AWSMarketplaceChangeSetKindListingPublish || !cs.Status.Terminal() || listing.Status != app.AWSMarketplaceListingStatusAwaitingReview {
		return nil
	}
	listing.PublishRequested = false
	if cs.Status == app.AWSMarketplaceChangeSetStatusSucceeded {
		return SetStatus(ctx, db, listing, app.AWSMarketplaceListingStatusPublic, "")
	}
	return SetStatus(ctx, db, listing, app.AWSMarketplaceListingStatusFailed, failureDescription(cs))
}

func completeCreate(ctx context.Context, db *gorm.DB, catalog awsmarketplace.CatalogClient, listing *app.AppAWSMarketplaceListing, cs *app.AppAWSMarketplaceChangeSet, live *awsmarketplace.ChangeSet) error {
	if err := CompleteCreate(ctx, db, catalog, listing, live); err != nil {
		return err
	}
	return db.WithContext(ctx).Model(cs).Update("entity_id", listing.SaaSProductID).Error
}

// settle records the outcome of a finished change set. It reports stop when the
// reconcile should not go on to submit more changes.
func settle(ctx context.Context, d ReconcileDeps, catalog awsmarketplace.CatalogClient, listing *app.AppAWSMarketplaceListing, cs *app.AppAWSMarketplaceChangeSet, live *awsmarketplace.ChangeSet) (bool, error) {
	succeeded := cs.Status == app.AWSMarketplaceChangeSetStatusSucceeded
	switch cs.Kind {
	case app.AWSMarketplaceChangeSetKindListingCreate:
		if succeeded {
			return false, completeCreate(ctx, d.DB, catalog, listing, cs, live)
		}
		return true, SetStatus(ctx, d.DB, listing, app.AWSMarketplaceListingStatusFailed, failureDescription(cs))
	case app.AWSMarketplaceChangeSetKindListingUpdate:
		if succeeded {
			return false, nil
		}
		listing.AppliedLogoURL, listing.AppliedEULA = "", ""
		return true, SetStatus(ctx, d.DB, listing, app.AWSMarketplaceListingStatusFailed, failureDescription(cs))
	case app.AWSMarketplaceChangeSetKindListingPublish:
		if succeeded {
			return false, nil
		}
		listing.PublishRequested = false
		return true, SetStatus(ctx, d.DB, listing, app.AWSMarketplaceListingStatusFailed, failureDescription(cs))
	}
	return false, nil
}

func steady(ctx context.Context, d ReconcileDeps, catalog awsmarketplace.CatalogClient, listing *app.AppAWSMarketplaceListing, desired *config.AWSMarketplaceListingConfig) (*ReconcileResult, error) {
	product, revision, err := catalog.DescribeEntityRevision(ctx, listing.SaaSProductID)
	if err != nil {
		return nil, err
	}
	ApplyDeliveryOptions(listing, product)
	if err := Backfill(ctx, d.DB, listing); err != nil {
		return nil, err
	}
	visibility := awsmarketplace.ProductVisibility(product)
	if desired == nil {
		return settled(ctx, d, listing, visibility)
	}

	if _, changes := awsmarketplace.ListingDeliveryChanges(listing.SaaSProductID, desired, product, d.URLs); len(changes) > 0 {
		return submit(ctx, d, catalog, listing, app.AWSMarketplaceChangeSetKindListingUpdate, revision, changes)
	}

	var offer map[string]any
	if listing.OfferID != "" {
		if offer, err = catalog.DescribeEntity(ctx, listing.OfferID); err != nil {
			return nil, err
		}
	}
	applied := awsmarketplace.AppliedListing{LogoURL: listing.AppliedLogoURL, EULA: listing.AppliedEULA, Allowlist: listing.AppliedAllowlist}
	if _, changes := awsmarketplace.ListingContentChanges(listing.SaaSProductID, listing.OfferID, desired, product, offer, applied); len(changes) > 0 {
		listing.AppliedLogoURL, listing.AppliedEULA = desired.LogoURL, EULAOrStandard(desired.EULA)
		listing.AppliedAllowlist = desired.Allowlist
		return submit(ctx, d, catalog, listing, app.AWSMarketplaceChangeSetKindListingUpdate, revision, changes)
	}

	if listing.PublishRequested && desired.Visibility == config.AWSMarketplaceListingVisibilityPublic && visibility != awsmarketplace.ProductVisibilityPublic {
		changes := awsmarketplace.PublishListingChanges(listing.SaaSProductID, listing.QuickLaunchDeliveryOptionID)
		return submit(ctx, d, catalog, listing, app.AWSMarketplaceChangeSetKindListingPublish, revision, changes)
	}
	return settled(ctx, d, listing, visibility)
}

func settled(ctx context.Context, d ReconcileDeps, listing *app.AppAWSMarketplaceListing, visibility string) (*ReconcileResult, error) {
	status := app.AWSMarketplaceListingStatusLimited
	if visibility == awsmarketplace.ProductVisibilityPublic {
		status = app.AWSMarketplaceListingStatusPublic
		listing.PublishRequested = false
	}
	if err := SetStatus(ctx, d.DB, listing, status, ""); err != nil {
		return nil, err
	}
	return done()
}

func submit(ctx context.Context, d ReconcileDeps, catalog awsmarketplace.CatalogClient, listing *app.AppAWSMarketplaceListing, kind app.AWSMarketplaceChangeSetKind, revision string, changes []awsmarketplace.Change) (*ReconcileResult, error) {
	namePrefix, tokenPrefix, status := UpdateChangeSetPrefix, UpdateTokenPrefix, app.AWSMarketplaceListingStatusUpdating
	if kind == app.AWSMarketplaceChangeSetKindListingPublish {
		namePrefix, tokenPrefix, status = PublishChangeSetPrefix, PublishTokenPrefix, app.AWSMarketplaceListingStatusAwaitingReview
	}
	token := awsmarketplace.ChangeSetRequestToken(tokenPrefix, revision, changes)
	name := namePrefix + token[len(tokenPrefix):len(tokenPrefix)+12]
	id, err := catalog.StartChangeSet(ctx, name, token, changes)
	switch {
	case awsmarketplace.IsResourceInUse(err):
		return &ReconcileResult{Next: NextBusy}, nil
	case awsmarketplace.IsValidation(err):
		listing.AppliedLogoURL, listing.AppliedEULA = "", ""
		return &ReconcileResult{Next: NextDone}, SetStatus(ctx, d.DB, listing, app.AWSMarketplaceListingStatusFailed, err.Error())
	case err != nil:
		return nil, err
	}
	RecordChangeSet(ctx, d.DB, d.L, &app.AppAWSMarketplaceChangeSet{
		CreatedByID:    listing.CreatedByID,
		OrgID:          listing.OrgID,
		AppID:          listing.AppID,
		ChangeSetID:    id,
		Name:           name,
		EntityID:       listing.SaaSProductID,
		Kind:           kind,
		FulfillmentURL: d.URLs.FulfillmentURL,
		LaunchURL:      d.URLs.LaunchURL,
	})
	if err := SetStatus(ctx, d.DB, listing, status, ""); err != nil {
		return nil, err
	}
	// AWS reviews a publish request for days; nothing waits on it, and the
	// listing endpoint picks up the outcome.
	if kind == app.AWSMarketplaceChangeSetKindListingPublish {
		return done()
	}
	return &ReconcileResult{Next: NextWait, ChangeSetID: id}, nil
}

func failureDescription(cs *app.AppAWSMarketplaceChangeSet) string {
	desc := fmt.Sprintf("AWS Marketplace rejected change set %s.", cs.ChangeSetID)
	if len(cs.Findings) > 0 {
		return desc + " " + cs.Findings[0].Message
	}
	if cs.FailureDescription != "" {
		return desc + " " + cs.FailureDescription
	}
	return desc
}

func EULAOrStandard(eula string) string {
	if eula == "" {
		return awsmarketplace.StandardEULA
	}
	return eula
}
