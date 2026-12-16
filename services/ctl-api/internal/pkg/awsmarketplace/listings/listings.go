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
)

const (
	CreateChangeSetPrefix  = "nuon-listing-create-"
	UpdateChangeSetPrefix  = "nuon-listing-update-"
	PublishChangeSetPrefix = "nuon-listing-publish-"

	CreateTokenPrefix  = "nuon-new-"
	UpdateTokenPrefix  = "nuon-lst-"
	PublishTokenPrefix = "nuon-pub-"
)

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

// CurrentConfig returns the aws_marketplace config of the app's latest synced
// config. Previews of unmerged pull requests never count, and when the latest
// config dropped aws_marketplace the app has none, even if an older one had it.
func CurrentConfig(ctx context.Context, db *gorm.DB, appID string) (*app.AppAWSMarketplaceConfig, error) {
	var appCfg app.AppConfig
	if err := db.WithContext(ctx).
		Where(app.AppConfig{AppID: appID, Status: app.AppConfigStatusActive}).
		Where("labels->>'source' IS NULL OR labels->>'source' != ?", string(app.AppBranchRunTypeGitPreview)).
		Order("created_at DESC").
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
