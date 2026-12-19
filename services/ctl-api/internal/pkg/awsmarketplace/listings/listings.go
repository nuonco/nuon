package listings

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

const (
	CreateChangeSetPrefix  = "nuon-listing-create-"
	UpdateChangeSetPrefix  = "nuon-listing-update-"
	PublishChangeSetPrefix = "nuon-listing-publish-"

	CreateTokenPrefix  = "nuon-new-"
	UpdateTokenPrefix  = "nuon-lst-"
	PublishTokenPrefix = "nuon-pub-"
)

const namesOtherListingBranchSQL = `app_configs.app_branch_id IS NOT NULL AND EXISTS (
	SELECT 1 FROM app_aws_marketplace_configs claim
	WHERE claim.app_config_id = app_configs.id
		AND claim.deleted_at = 0
		AND claim.listing_branch IS NOT NULL
		AND claim.listing_branch != ''
		AND claim.listing_branch IS DISTINCT FROM (
			SELECT branch.name FROM app_branches branch
			WHERE branch.id = app_configs.app_branch_id AND branch.deleted_at = 0
		)
)`

func Get(ctx context.Context, db *gorm.DB, appID string) (*app.AppAWSMarketplaceListing, error) {
	var listing app.AppAWSMarketplaceListing
	res := db.WithContext(ctx).Where(app.AppAWSMarketplaceListing{AppID: appID}).Limit(1).Find(&listing)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to get aws marketplace listing: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &listing, nil
}

// CurrentConfig returns the aws_marketplace config that drives the app's
// listing. Previews of unmerged pull requests never count.
//
// A branch owns the listing when the newest config on that branch sets
// aws_marketplace.listing_branch to the branch's own name. The owning branch's
// newest config drives the listing, so a branch that syncs more recently cannot
// take it over, and naming another branch only points at that branch's own
// claim. When no branch owns the listing, the latest synced config drives it,
// except a config that names a listing branch other than its own, which never
// does. When that latest config dropped aws_marketplace the app has none, even
// if an older one had it.
func CurrentConfig(ctx context.Context, db *gorm.DB, appID string) (*app.AppAWSMarketplaceConfig, error) {
	owned, err := listingBranchConfig(ctx, db, appID)
	if err != nil {
		return nil, err
	}
	if owned != nil {
		return owned, nil
	}
	var appCfg app.AppConfig
	if err := db.WithContext(ctx).
		Scopes(scopes.WithDisableViews).
		Where(app.AppConfig{AppID: appID, Status: app.AppConfigStatusActive}).
		Where("labels->>'source' IS NULL OR labels->>'source' != ?", string(app.AppBranchRunTypeGitPreview)).
		Where("NOT (" + namesOtherListingBranchSQL + ")").
		Order("created_at DESC, id DESC").
		First(&appCfg).Error; err != nil {
		return nil, fmt.Errorf("unable to get latest app config for app %s: %w", appID, err)
	}
	var cfg app.AppAWSMarketplaceConfig
	if err := db.WithContext(ctx).
		Where(app.AppAWSMarketplaceConfig{AppID: appID, AppConfigID: appCfg.ID}).
		First(&cfg).Error; err != nil {
		return nil, fmt.Errorf("app config %s has no aws_marketplace config: %w", appCfg.ID, err)
	}
	return &cfg, nil
}

func listingBranchConfig(ctx context.Context, db *gorm.DB, appID string) (*app.AppAWSMarketplaceConfig, error) {
	newestPerBranch := db.Model(&app.AppConfig{}).
		Select("DISTINCT ON (app_branch_id) id").
		Where(app.AppConfig{AppID: appID, Status: app.AppConfigStatusActive}).
		Where("app_branch_id IS NOT NULL").
		Where("labels->>'source' IS NULL OR labels->>'source' != ?", string(app.AppBranchRunTypeGitPreview)).
		Order("app_branch_id, created_at DESC, id DESC")

	var cfgs []app.AppAWSMarketplaceConfig
	if err := db.WithContext(ctx).
		Joins("JOIN app_configs ON app_configs.id = app_aws_marketplace_configs.app_config_id AND app_configs.deleted_at = 0").
		Joins("JOIN app_branches ON app_branches.id = app_configs.app_branch_id AND app_branches.deleted_at = 0").
		Where(app.AppAWSMarketplaceConfig{AppID: appID}).
		Where("app_aws_marketplace_configs.listing_branch = app_branches.name").
		Where("app_configs.id IN (?)", newestPerBranch).
		Order("app_configs.created_at DESC, app_configs.id DESC").
		Limit(1).
		Find(&cfgs).Error; err != nil {
		return nil, fmt.Errorf("unable to get listing branch config for app %s: %w", appID, err)
	}
	if len(cfgs) == 0 {
		return nil, nil
	}
	return &cfgs[0], nil
}

// DrivesListing reports whether a synced config should trigger a listing
// reconcile: only the owning branch's newest config when a branch owns the
// listing, otherwise any config except one that names another branch as the
// listing branch.
func DrivesListing(ctx context.Context, db *gorm.DB, appID, appConfigID string) (bool, error) {
	owned, err := listingBranchConfig(ctx, db, appID)
	if err != nil {
		return false, err
	}
	if owned != nil {
		return owned.AppConfigID == appConfigID, nil
	}
	var namesOther int64
	if err := db.WithContext(ctx).
		Scopes(scopes.WithDisableViews).
		Model(&app.AppConfig{}).
		Where(app.AppConfig{ID: appConfigID, AppID: appID}).
		Where(namesOtherListingBranchSQL).
		Count(&namesOther).Error; err != nil {
		return false, fmt.Errorf("unable to check listing branch of app config %s: %w", appConfigID, err)
	}
	return namesOther == 0, nil
}

func IsPreviewConfig(ctx context.Context, db *gorm.DB, appConfigID string) (bool, error) {
	var appCfg app.AppConfig
	if err := db.WithContext(ctx).Select("id", "labels").Where(app.AppConfig{ID: appConfigID}).First(&appCfg).Error; err != nil {
		return false, fmt.Errorf("unable to get app config %s: %w", appConfigID, err)
	}
	return appCfg.Labels["source"] == string(app.AppBranchRunTypeGitPreview), nil
}

// LatestSellerConfig returns the app's current aws_marketplace config when it has
// a seller connection, whether or not it has a SaaS product yet.
func LatestSellerConfig(ctx context.Context, db *gorm.DB, appID string) (*app.AppAWSMarketplaceConfig, error) {
	cfg, err := CurrentConfig(ctx, db, appID)
	if err != nil {
		return nil, err
	}
	if cfg.SellerCloudConnectionID == "" {
		return nil, fmt.Errorf("app %s has no aws_marketplace config with a seller_cloud_connection_id: %w", appID, gorm.ErrRecordNotFound)
	}
	return cfg, nil
}

func RecordChangeSet(ctx context.Context, db *gorm.DB, l *zap.Logger, cs *app.AppAWSMarketplaceChangeSet) {
	if err := InsertChangeSet(ctx, db, cs); err != nil {
		l.Warn("unable to record aws marketplace change set",
			zap.String("change_set_id", cs.ChangeSetID),
			zap.String("app_id", cs.AppID),
			zap.Error(err))
	}
}

func InsertChangeSet(ctx context.Context, db *gorm.DB, cs *app.AppAWSMarketplaceChangeSet) error {
	if cs.Status == "" {
		cs.Status = app.AWSMarketplaceChangeSetStatusPreparing
	}
	if err := db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(cs).Error; err != nil {
		return fmt.Errorf("unable to record aws marketplace change set %s: %w", cs.ChangeSetID, err)
	}
	return nil
}

// PendingListingChangeSet returns the newest listing change set AWS has not
// finished, if any.
func PendingListingChangeSet(ctx context.Context, db *gorm.DB, appID string) (*app.AppAWSMarketplaceChangeSet, error) {
	var cs app.AppAWSMarketplaceChangeSet
	res := db.WithContext(ctx).
		Where(app.AppAWSMarketplaceChangeSet{AppID: appID}).
		Where("kind IN ?", []app.AWSMarketplaceChangeSetKind{
			app.AWSMarketplaceChangeSetKindListingCreate,
			app.AWSMarketplaceChangeSetKindListingUpdate,
			app.AWSMarketplaceChangeSetKindListingPublish,
		}).
		Where("status NOT IN ?", []app.AWSMarketplaceChangeSetStatus{
			app.AWSMarketplaceChangeSetStatusSucceeded,
			app.AWSMarketplaceChangeSetStatusFailed,
			app.AWSMarketplaceChangeSetStatusCancelled,
		}).
		Order("created_at DESC, id DESC").
		Limit(1).
		Find(&cs)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to get pending listing change set: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &cs, nil
}

// PendingProductChangeSet returns the newest change set of any kind on the
// product that AWS has not finished. AWS Marketplace runs one change set per
// product at a time, so starting another while it runs fails.
func PendingProductChangeSet(ctx context.Context, db *gorm.DB, appID, productID string) (*app.AppAWSMarketplaceChangeSet, error) {
	if productID == "" {
		return nil, nil
	}
	var cs app.AppAWSMarketplaceChangeSet
	res := db.WithContext(ctx).
		Where(app.AppAWSMarketplaceChangeSet{AppID: appID, EntityID: productID}).
		Where("status NOT IN ?", terminalChangeSetStatuses).
		Order("created_at DESC, id DESC").
		Limit(1).
		Find(&cs)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to get pending change set of product %s: %w", productID, res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &cs, nil
}

// RefreshChangeSet reads the change set from AWS and stores its status. It skips
// change sets that are finished or were read within minInterval, and returns the
// live change set when it read one.
func RefreshChangeSet(ctx context.Context, db *gorm.DB, l *zap.Logger, catalog awsmarketplace.CatalogClient, cs *app.AppAWSMarketplaceChangeSet, minInterval time.Duration) (*awsmarketplace.ChangeSet, error) {
	if cs.Status.Terminal() || (minInterval > 0 && cs.RefreshedAt != nil && time.Since(*cs.RefreshedAt) < minInterval) {
		return nil, nil
	}
	live, err := catalog.DescribeChangeSet(ctx, cs.ChangeSetID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	updates := app.AppAWSMarketplaceChangeSet{
		Status:             app.AWSMarketplaceChangeSetStatusFromAWS(live.Status),
		FailureCode:        live.FailureCode,
		FailureDescription: live.FailureDescription,
		RefreshedAt:        &now,
	}
	if updates.Status.Terminal() {
		updates.FinishedAt = &now
		if cs.Kind == app.AWSMarketplaceChangeSetKindContainerVersion {
			fields := map[string]any{"marketplace_scan_failed": true}
			if updates.Status == app.AWSMarketplaceChangeSetStatusSucceeded {
				fields = map[string]any{
					"marketplace_repository":         gorm.Expr("marketplace_pending_repository"),
					"marketplace_digest":             gorm.Expr("COALESCE(NULLIF(marketplace_digest, ''), source_digest)"),
					"marketplace_pending_repository": nil,
					"marketplace_change_set_id":      nil,
					"marketplace_scan_failed":        false,
				}
			}
			if err := db.WithContext(ctx).Model(&app.ComponentBuild{}).
				Where(app.ComponentBuild{OrgID: cs.OrgID, MarketplaceChangeSetID: cs.ChangeSetID}).
				Where("marketplace_pending_repository IS NOT NULL").Updates(fields).Error; err != nil {
				return nil, fmt.Errorf("unable to settle image builds for %s: %w", cs.ChangeSetID, err)
			}
			if updates.Status == app.AWSMarketplaceChangeSetStatusSucceeded {
				fields["marketplace_digest"] = gorm.Expr("marketplace_digest")
			}
			if err := db.WithContext(ctx).Model(&app.AppSandboxBuild{}).
				Where(app.AppSandboxBuild{OrgID: cs.OrgID, MarketplaceChangeSetID: cs.ChangeSetID}).
				Where("marketplace_pending_repository IS NOT NULL").Updates(fields).Error; err != nil {
				return nil, fmt.Errorf("unable to settle sandbox build for %s: %w", cs.ChangeSetID, err)
			}
		}
	}
	if updates.Status == app.AWSMarketplaceChangeSetStatusFailed {
		updates.Findings, updates.ReportURL = Findings(ctx, l, live.ErrorDetails)
	}
	if err := db.WithContext(ctx).Model(cs).Updates(updates).Error; err != nil {
		return nil, fmt.Errorf("unable to update change set %s: %w", cs.ChangeSetID, err)
	}
	cs.Status, cs.FailureCode, cs.FailureDescription, cs.RefreshedAt, cs.FinishedAt = updates.Status, updates.FailureCode, updates.FailureDescription, updates.RefreshedAt, updates.FinishedAt
	if updates.Findings != nil {
		cs.Findings, cs.ReportURL = updates.Findings, updates.ReportURL
	}
	return live, nil
}

func Findings(ctx context.Context, l *zap.Logger, details []awsmarketplace.ErrorDetail) (app.AWSMarketplaceFindings, string) {
	findings := app.AWSMarketplaceFindings{}
	reportURL := ""
	for _, d := range details {
		u := awsmarketplace.ScanReportURL(d.Code, d.Message)
		if u == "" {
			findings = append(findings, app.AWSMarketplaceFinding{Code: d.Code, Message: d.Message})
			continue
		}
		reportURL = u
		report, err := awsmarketplace.FetchScanReport(ctx, nil, u)
		if err != nil {
			l.Warn("unable to fetch aws marketplace scan report", zap.String("url", u), zap.Error(err))
			findings = append(findings, app.AWSMarketplaceFinding{Code: d.Code, Message: "AWS Marketplace failed the template scan. The scan report could not be read; open it from the report link."})
			continue
		}
		parsed := awsmarketplace.ParseScanReport(report)
		if len(parsed) == 0 {
			findings = append(findings, app.AWSMarketplaceFinding{Code: d.Code, Message: "AWS Marketplace failed the template scan. Open the report link for details."})
		}
		for _, f := range parsed {
			findings = append(findings, app.AWSMarketplaceFinding{Code: d.Code, Message: f.Message, LogicalIDs: f.LogicalIDs})
		}
	}
	return findings, reportURL
}

// createdListing is what a succeeded create change set made, read from AWS.
type createdListing struct {
	changeSetID string
	productID   string
	offerID     string
	product     map[string]any
}

func describeCreated(ctx context.Context, catalog awsmarketplace.CatalogClient, changeSetID string) (*createdListing, error) {
	live, err := catalog.DescribeChangeSet(ctx, changeSetID)
	if err != nil {
		return nil, err
	}
	productID := live.EntityCreatedBy(awsmarketplace.CreateProductChangeName)
	if productID == "" {
		return nil, fmt.Errorf("change set %s did not report the product it created", changeSetID)
	}
	product, err := catalog.DescribeEntity(ctx, productID)
	if err != nil {
		return nil, err
	}
	return &createdListing{
		changeSetID: changeSetID,
		productID:   productID,
		offerID:     live.EntityCreatedBy(awsmarketplace.CreateOfferChangeName),
		product:     product,
	}, nil
}

// applyCreated records the product and offer a succeeded create change set
// made, and the delivery options of the new product.
func applyCreated(ctx context.Context, db *gorm.DB, listing *app.AppAWSMarketplaceListing, created *createdListing) error {
	listing.SaaSProductID = created.productID
	listing.OfferID = created.offerID
	ApplyDeliveryOptions(listing, created.product)
	listing.Status = app.AWSMarketplaceListingStatusLimited
	listing.StatusDescription = ""
	if err := Save(ctx, db, listing); err != nil {
		return err
	}
	return Backfill(ctx, db, listing)
}

func ApplyDeliveryOptions(listing *app.AppAWSMarketplaceListing, entity map[string]any) {
	for _, opt := range awsmarketplace.SaaSDeliveryOptions(entity) {
		if opt.TemplateURL != "" {
			listing.QuickLaunchDeliveryOptionID = opt.ID
		} else if listing.PublicDeliveryOptionID == "" {
			listing.PublicDeliveryOptionID = opt.ID
		}
	}
}

func Save(ctx context.Context, db *gorm.DB, listing *app.AppAWSMarketplaceListing) error {
	if err := db.WithContext(ctx).
		Model(listing).
		Select("saas_product_id", "offer_id", "public_delivery_option_id", "quick_launch_delivery_option_id", "status", "status_description", "create_change_set_id", "publish_requested", "applied_logo_url", "applied_eula", "applied_allowlist").
		Updates(listing).Error; err != nil {
		return fmt.Errorf("unable to update aws marketplace listing: %w", err)
	}
	return nil
}

func SetStatus(ctx context.Context, db *gorm.DB, listing *app.AppAWSMarketplaceListing, status app.AWSMarketplaceListingStatus, description string) error {
	listing.Status, listing.StatusDescription = status, description
	return Save(ctx, db, listing)
}

// Backfill copies the listing's product onto the app's current aws_marketplace
// config, so readers keyed on saas_product_id work without waiting for the next
// sync.
func Backfill(ctx context.Context, db *gorm.DB, listing *app.AppAWSMarketplaceListing) error {
	if listing.SaaSProductID == "" {
		return nil
	}
	cfg, err := CurrentConfig(ctx, db, listing.AppID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	updates := map[string]any{}
	if cfg.SaaSProductID == "" {
		updates["saas_product_id"] = listing.SaaSProductID
	}
	if cfg.DeliveryOptionID == "" && listing.QuickLaunchDeliveryOptionID != "" {
		updates["delivery_option_id"] = listing.QuickLaunchDeliveryOptionID
	}
	if len(updates) == 0 {
		return nil
	}
	if err := db.WithContext(ctx).Model(cfg).Updates(updates).Error; err != nil {
		return fmt.Errorf("unable to backfill aws marketplace config %s: %w", cfg.ID, err)
	}
	return nil
}

// DeliveryURLs returns the URLs the app's listing sends buyers to: the plane's
// pages, or the vendor's where the app config sets them.
func DeliveryURLs(plane awsmarketplace.DeliveryURLs, mp *app.AppAWSMarketplaceConfig) awsmarketplace.DeliveryURLs {
	if mp.FulfillmentURL != "" {
		plane.FulfillmentURL = mp.FulfillmentURL
	}
	if mp.LaunchURL != "" {
		plane.LaunchURL = mp.LaunchURL
	}
	return plane
}
