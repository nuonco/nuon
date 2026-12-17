package listings

import (
	"context"
	"fmt"
	"slices"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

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
	// URLs are the plane's own pages. Reconcile applies the app's overrides.
	URLs awsmarketplace.DeliveryURLs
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
	d.URLs = DeliveryURLs(d.URLs, mp)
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
		if err := poll(ctx, d, catalog, pending); err != nil {
			return nil, err
		}
		if !pending.Status.Terminal() {
			if publish {
				return done()
			}
			return &ReconcileResult{Next: NextWait, ChangeSetID: pending.ChangeSetID}, nil
		}
	}

	stop, err := settleFinished(ctx, d.DB, catalog, listing)
	if err != nil || stop {
		return &ReconcileResult{Next: NextDone}, err
	}
	if stop, err := ownedFailed(ctx, d.DB, appID, ownedChangeSetID); err != nil || stop {
		return &ReconcileResult{Next: NextDone}, err
	}

	if listing.SaaSProductID == "" {
		running, err := settleCreate(ctx, d.DB, d.L, catalog, listing, 0)
		if err != nil {
			return nil, err
		}
		if running {
			return &ReconcileResult{Next: NextWait, ChangeSetID: listing.CreateChangeSetID}, nil
		}
		if listing.SaaSProductID == "" {
			return done()
		}
	}

	other, err := PendingProductChangeSet(ctx, d.DB, appID, listing.SaaSProductID)
	if err != nil {
		return nil, err
	}
	if other != nil {
		if _, err := RefreshChangeSet(ctx, d.DB, d.L, catalog, other, 0); err != nil {
			return nil, err
		}
		if !other.Status.Terminal() {
			return &ReconcileResult{Next: NextWait, ChangeSetID: ownedChangeSetID}, nil
		}
	}

	return steady(ctx, d, catalog, listing, mp.Listing)
}

func abandoned(cs *app.AppAWSMarketplaceChangeSet) bool {
	last := cs.CreatedAt
	if cs.WorkerPolledAt != nil {
		last = *cs.WorkerPolledAt
	}
	return time.Since(last) > abandonedAfter
}

func poll(ctx context.Context, d ReconcileDeps, catalog awsmarketplace.CatalogClient, cs *app.AppAWSMarketplaceChangeSet) error {
	if _, err := RefreshChangeSet(ctx, d.DB, d.L, catalog, cs, 0); err != nil {
		return err
	}
	now := time.Now()
	if err := d.DB.WithContext(ctx).Model(cs).Update("worker_polled_at", now).Error; err != nil {
		return fmt.Errorf("unable to record poll of change set %s: %w", cs.ChangeSetID, err)
	}
	cs.WorkerPolledAt = &now
	return nil
}

// ownedFailed reports whether the change set the caller waits on failed. The
// failure may already have been settled by an API read, and the reconcile
// must not resubmit the same changes right away.
func ownedFailed(ctx context.Context, db *gorm.DB, appID, ownedChangeSetID string) (bool, error) {
	if ownedChangeSetID == "" {
		return false, nil
	}
	var cs app.AppAWSMarketplaceChangeSet
	res := db.WithContext(ctx).
		Select("status").
		Where(app.AppAWSMarketplaceChangeSet{AppID: appID, ChangeSetID: ownedChangeSetID}).
		Limit(1).
		Find(&cs)
	if res.Error != nil {
		return false, fmt.Errorf("unable to get change set %s: %w", ownedChangeSetID, res.Error)
	}
	return cs.Status == app.AWSMarketplaceChangeSetStatusFailed || cs.Status == app.AWSMarketplaceChangeSetStatusCancelled, nil
}

// SettleCreate finishes a listing whose create change set ended while nobody
// was watching it. The change set is read from AWS at most once per
// minInterval.
func SettleCreate(ctx context.Context, db *gorm.DB, l *zap.Logger, catalog awsmarketplace.CatalogClient, listing *app.AppAWSMarketplaceListing, minInterval time.Duration) error {
	_, err := settleCreate(ctx, db, l, catalog, listing, minInterval)
	return err
}

// settleCreate reports running while the create change set has not finished.
func settleCreate(ctx context.Context, db *gorm.DB, l *zap.Logger, catalog awsmarketplace.CatalogClient, listing *app.AppAWSMarketplaceListing, minInterval time.Duration) (bool, error) {
	if listing.SaaSProductID != "" || listing.CreateChangeSetID == "" || listing.Status == app.AWSMarketplaceListingStatusFailed {
		return false, nil
	}
	cs, err := createChangeSet(ctx, db, listing)
	if err != nil {
		return false, err
	}
	if _, err := RefreshChangeSet(ctx, db, l, catalog, cs, minInterval); err != nil {
		return false, err
	}
	if !cs.Status.Terminal() {
		return true, nil
	}
	return false, SettleFinished(ctx, db, catalog, listing)
}

// createChangeSet returns the listing's create change set, recording it when
// the create request stopped before it could.
func createChangeSet(ctx context.Context, db *gorm.DB, listing *app.AppAWSMarketplaceListing) (*app.AppAWSMarketplaceChangeSet, error) {
	find := func() (*app.AppAWSMarketplaceChangeSet, error) {
		var cs app.AppAWSMarketplaceChangeSet
		res := db.WithContext(ctx).
			Where(app.AppAWSMarketplaceChangeSet{AppID: listing.AppID, ChangeSetID: listing.CreateChangeSetID}).
			Limit(1).
			Find(&cs)
		if res.Error != nil {
			return nil, fmt.Errorf("unable to get create change set: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return nil, nil
		}
		return &cs, nil
	}
	cs, err := find()
	if err != nil || cs != nil {
		return cs, err
	}
	if err := InsertChangeSet(ctx, db, &app.AppAWSMarketplaceChangeSet{
		CreatedByID: listing.CreatedByID,
		OrgID:       listing.OrgID,
		AppID:       listing.AppID,
		ChangeSetID: listing.CreateChangeSetID,
		Name:        CreateChangeSetPrefix + listing.AppID,
		EntityID:    listing.ID,
		Kind:        app.AWSMarketplaceChangeSetKindListingCreate,
	}); err != nil {
		return nil, err
	}
	if cs, err = find(); err != nil {
		return nil, err
	}
	if cs == nil {
		return nil, fmt.Errorf("create change set %s was not recorded", listing.CreateChangeSetID)
	}
	return cs, nil
}

// SettleFinished records on the listing the outcome of listing change sets
// that finished without being settled, whoever saw them finish.
func SettleFinished(ctx context.Context, db *gorm.DB, catalog awsmarketplace.CatalogClient, listing *app.AppAWSMarketplaceListing) error {
	_, err := settleFinished(ctx, db, catalog, listing)
	return err
}

var (
	listingChangeSetKinds = []app.AWSMarketplaceChangeSetKind{
		app.AWSMarketplaceChangeSetKindListingCreate,
		app.AWSMarketplaceChangeSetKindListingUpdate,
		app.AWSMarketplaceChangeSetKindListingPublish,
	}
	terminalChangeSetStatuses = []app.AWSMarketplaceChangeSetStatus{
		app.AWSMarketplaceChangeSetStatusSucceeded,
		app.AWSMarketplaceChangeSetStatusFailed,
		app.AWSMarketplaceChangeSetStatusCancelled,
	}
)

func unsettledChangeSets(ctx context.Context, db *gorm.DB, appID string) *gorm.DB {
	return db.WithContext(ctx).
		Model(&app.AppAWSMarketplaceChangeSet{}).
		Where(app.AppAWSMarketplaceChangeSet{AppID: appID}).
		Where("kind IN ?", listingChangeSetKinds).
		Where("status IN ?", terminalChangeSetStatuses).
		Where("settled_at IS NULL")
}

// settleFinished settles every finished, unsettled listing change set under a
// lock on the listing, so each is settled once. Older succeeded updates are
// applied in order so the listing ends on the newest applied values, and only
// the newest change set decides the listing status. It reports stop when the
// reconcile should not go on to submit more changes.
//
// AWS is read before the lock is taken, so no request to AWS holds the row
// lock.
func settleFinished(ctx context.Context, db *gorm.DB, catalog awsmarketplace.CatalogClient, listing *app.AppAWSMarketplaceListing) (bool, error) {
	var count int64
	if err := unsettledChangeSets(ctx, db, listing.AppID).Count(&count).Error; err != nil {
		return false, fmt.Errorf("unable to count unsettled change sets: %w", err)
	}
	if count == 0 {
		return false, nil
	}
	created, err := describeUnsettledCreate(ctx, db, catalog, listing)
	if err != nil {
		return false, err
	}

	stop := false
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where(app.AppAWSMarketplaceListing{ID: listing.ID}).
			First(listing).Error; err != nil {
			return fmt.Errorf("unable to lock aws marketplace listing: %w", err)
		}
		var sets []app.AppAWSMarketplaceChangeSet
		if err := unsettledChangeSets(ctx, tx, listing.AppID).Order("created_at ASC, id ASC").Find(&sets).Error; err != nil {
			return fmt.Errorf("unable to get unsettled change sets: %w", err)
		}
		if len(sets) == 0 {
			return nil
		}
		var newest app.AppAWSMarketplaceChangeSet
		if err := tx.Select("id").
			Where(app.AppAWSMarketplaceChangeSet{AppID: listing.AppID}).
			Where("kind IN ?", listingChangeSetKinds).
			Order("created_at DESC, id DESC").
			First(&newest).Error; err != nil {
			return fmt.Errorf("unable to get newest listing change set: %w", err)
		}

		ids := make([]string, 0, len(sets))
		for _, cs := range sets {
			ids = append(ids, cs.ID)
		}
		if err := tx.Model(&app.AppAWSMarketplaceChangeSet{}).
			Where("id IN ?", ids).
			Where("settled_at IS NULL").
			Update("settled_at", time.Now()).Error; err != nil {
			return fmt.Errorf("unable to mark change sets settled: %w", err)
		}

		last := len(sets) - 1
		for i := range sets[:last] {
			if sets[i].Kind == app.AWSMarketplaceChangeSetKindListingUpdate && sets[i].Status == app.AWSMarketplaceChangeSetStatusSucceeded {
				if err := applyListingValues(ctx, tx, listing, &sets[i]); err != nil {
					return err
				}
			}
		}
		var err error
		stop, err = settle(ctx, tx, listing, &sets[last], sets[last].ID == newest.ID, created)
		return err
	})
	return stop, err
}

// describeUnsettledCreate reads from AWS what the listing's create change set
// made, when it succeeded and has not been settled.
func describeUnsettledCreate(ctx context.Context, db *gorm.DB, catalog awsmarketplace.CatalogClient, listing *app.AppAWSMarketplaceListing) (*createdListing, error) {
	if listing.SaaSProductID != "" || listing.CreateChangeSetID == "" {
		return nil, nil
	}
	var cs app.AppAWSMarketplaceChangeSet
	res := unsettledChangeSets(ctx, db, listing.AppID).
		Where(app.AppAWSMarketplaceChangeSet{
			ChangeSetID: listing.CreateChangeSetID,
			Kind:        app.AWSMarketplaceChangeSetKindListingCreate,
			Status:      app.AWSMarketplaceChangeSetStatusSucceeded,
		}).
		Limit(1).
		Find(&cs)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to get create change set: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return describeCreated(ctx, catalog, cs.ChangeSetID)
}

func completeCreate(ctx context.Context, db *gorm.DB, listing *app.AppAWSMarketplaceListing, cs *app.AppAWSMarketplaceChangeSet, created *createdListing) error {
	if err := applyCreated(ctx, db, listing, created); err != nil {
		return err
	}
	return db.WithContext(ctx).Model(cs).Update("entity_id", listing.SaaSProductID).Error
}

// settle records the outcome of a finished change set. A failure marks the
// listing failed only while the listing still shows the change set in flight
// and no listing change set started after it. It reports stop when the
// reconcile should not go on to submit more changes.
func settle(ctx context.Context, db *gorm.DB, listing *app.AppAWSMarketplaceListing, cs *app.AppAWSMarketplaceChangeSet, newest bool, created *createdListing) (bool, error) {
	succeeded := cs.Status == app.AWSMarketplaceChangeSetStatusSucceeded
	switch cs.Kind {
	case app.AWSMarketplaceChangeSetKindListingCreate:
		if listing.SaaSProductID != "" || cs.ChangeSetID != listing.CreateChangeSetID {
			return false, nil
		}
		if succeeded {
			if created == nil || created.changeSetID != cs.ChangeSetID {
				return false, fmt.Errorf("listing %s changed while settling create change set %s, settle again", listing.ID, cs.ChangeSetID)
			}
			return false, completeCreate(ctx, db, listing, cs, created)
		}
		return true, SetStatus(ctx, db, listing, app.AWSMarketplaceListingStatusFailed, failureDescription(cs))
	case app.AWSMarketplaceChangeSetKindListingUpdate:
		if succeeded {
			return false, applyListingValues(ctx, db, listing, cs)
		}
		if !newest || listing.Status != app.AWSMarketplaceListingStatusUpdating {
			return false, nil
		}
		return true, SetStatus(ctx, db, listing, app.AWSMarketplaceListingStatusFailed, failureDescription(cs))
	case app.AWSMarketplaceChangeSetKindListingPublish:
		if !newest || listing.Status != app.AWSMarketplaceListingStatusAwaitingReview {
			return false, nil
		}
		listing.PublishRequested = false
		if succeeded {
			return false, SetStatus(ctx, db, listing, app.AWSMarketplaceListingStatusPublic, "")
		}
		return true, SetStatus(ctx, db, listing, app.AWSMarketplaceListingStatusFailed, failureDescription(cs))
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
	if listing.QuickLaunchDeliveryOptionID != "" {
		if _, _, err := SyncRevisions(ctx, d.DB, RevisionScope{
			OrgID:            listing.OrgID,
			AppID:            listing.AppID,
			CreatedByID:      listing.CreatedByID,
			ProductID:        listing.SaaSProductID,
			DeliveryOptionID: listing.QuickLaunchDeliveryOptionID,
		}, product); err != nil {
			d.L.Warn("unable to sync aws marketplace template revisions", zap.String("app_id", listing.AppID), zap.Error(err))
		}
	}
	visibility := awsmarketplace.ProductVisibility(product)
	if desired == nil {
		return settled(ctx, d, listing, visibility)
	}

	if _, changes := awsmarketplace.ListingDeliveryChanges(listing.SaaSProductID, desired, product, d.URLs); len(changes) > 0 {
		return submit(ctx, d, catalog, listing, app.AWSMarketplaceChangeSetKindListingUpdate, revision, changes, nil)
	}

	var offer map[string]any
	if listing.OfferID != "" {
		if offer, err = catalog.DescribeEntity(ctx, listing.OfferID); err != nil {
			return nil, err
		}
	}
	applied := awsmarketplace.AppliedListing{LogoURL: listing.AppliedLogoURL, EULA: listing.AppliedEULA, Allowlist: listing.AppliedAllowlist}
	if _, changes := awsmarketplace.ListingContentChanges(listing.SaaSProductID, listing.OfferID, desired, product, offer, applied); len(changes) > 0 {
		submitted := &awsmarketplace.AppliedListing{LogoURL: desired.LogoURL, EULA: EULAOrStandard(desired.EULA), Allowlist: desired.Allowlist}
		return submit(ctx, d, catalog, listing, app.AWSMarketplaceChangeSetKindListingUpdate, revision, changes, submitted)
	}

	if listing.PublishRequested && desired.Visibility == config.AWSMarketplaceListingVisibilityPublic && visibility != awsmarketplace.ProductVisibilityPublic {
		changes := awsmarketplace.PublishListingChanges(listing.SaaSProductID, listing.QuickLaunchDeliveryOptionID)
		return submit(ctx, d, catalog, listing, app.AWSMarketplaceChangeSetKindListingPublish, revision, changes, nil)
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

func submit(ctx context.Context, d ReconcileDeps, catalog awsmarketplace.CatalogClient, listing *app.AppAWSMarketplaceListing, kind app.AWSMarketplaceChangeSetKind, revision string, changes []awsmarketplace.Change, submitted *awsmarketplace.AppliedListing) (*ReconcileResult, error) {
	namePrefix, tokenPrefix, status := UpdateChangeSetPrefix, UpdateTokenPrefix, app.AWSMarketplaceListingStatusUpdating
	if kind == app.AWSMarketplaceChangeSetKindListingPublish {
		namePrefix, tokenPrefix, status = PublishChangeSetPrefix, PublishTokenPrefix, app.AWSMarketplaceListingStatusAwaitingReview
	}
	revision, err := RetryRevision(ctx, d.DB, listing.AppID, listing.SaaSProductID, revision)
	if err != nil {
		return nil, err
	}
	token := awsmarketplace.ChangeSetRequestToken(tokenPrefix, revision, changes)
	name := namePrefix + token[len(tokenPrefix):len(tokenPrefix)+12]
	id, err := catalog.StartChangeSet(ctx, name, token, changes)
	switch {
	case awsmarketplace.IsResourceInUse(err):
		return &ReconcileResult{Next: NextBusy}, nil
	case awsmarketplace.IsValidation(err):
		return &ReconcileResult{Next: NextDone}, SetStatus(ctx, d.DB, listing, app.AWSMarketplaceListingStatusFailed, err.Error())
	case err != nil:
		return nil, err
	}
	now := time.Now()
	cs := &app.AppAWSMarketplaceChangeSet{
		WorkerPolledAt: &now,
		CreatedByID:    listing.CreatedByID,
		OrgID:          listing.OrgID,
		AppID:          listing.AppID,
		ChangeSetID:    id,
		Name:           name,
		EntityID:       listing.SaaSProductID,
		Kind:           kind,
		FulfillmentURL: d.URLs.FulfillmentURL,
		LaunchURL:      d.URLs.LaunchURL,
	}
	if submitted != nil {
		cs.AppliedLogoURL, cs.AppliedEULA, cs.AppliedAllowlist = submitted.LogoURL, submitted.EULA, submitted.Allowlist
	}
	RecordChangeSet(ctx, d.DB, d.L, cs)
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

// applyListingValues records what a succeeded listing update submitted. The
// allowlist keeps every account Nuon ever applied, so an account removed from
// config is still recognized if AWS leaves it on the product.
func applyListingValues(ctx context.Context, db *gorm.DB, listing *app.AppAWSMarketplaceListing, cs *app.AppAWSMarketplaceChangeSet) error {
	if cs.AppliedEULA == "" {
		return nil
	}
	listing.AppliedLogoURL, listing.AppliedEULA = cs.AppliedLogoURL, cs.AppliedEULA
	allowlist := append(append([]string{}, listing.AppliedAllowlist...), cs.AppliedAllowlist...)
	slices.Sort(allowlist)
	listing.AppliedAllowlist = slices.Compact(allowlist)
	return Save(ctx, db, listing)
}

// RetryRevision mixes the entity's latest failed or cancelled change set into
// the revision used for request tokens. A failed change set does not advance
// the entity revision, so a retry would otherwise reuse its token and AWS would
// return the failed change set again.
func RetryRevision(ctx context.Context, db *gorm.DB, appID, entityID, revision string) (string, error) {
	var cs app.AppAWSMarketplaceChangeSet
	res := db.WithContext(ctx).
		Select("change_set_id").
		Where(app.AppAWSMarketplaceChangeSet{AppID: appID, EntityID: entityID}).
		Where("status IN ?", []app.AWSMarketplaceChangeSetStatus{app.AWSMarketplaceChangeSetStatusFailed, app.AWSMarketplaceChangeSetStatusCancelled}).
		Order("created_at DESC, id DESC").
		Limit(1).
		Find(&cs)
	if res.Error != nil {
		return "", fmt.Errorf("unable to get the latest failed change set: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return revision, nil
	}
	return revision + "\x00" + cs.ChangeSetID, nil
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
