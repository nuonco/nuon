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

// LatestSellerConfig returns the app's most recent aws_marketplace config with a
// seller connection, whether or not it has a SaaS product yet.
func LatestSellerConfig(ctx context.Context, db *gorm.DB, appID string) (*app.AppAWSMarketplaceConfig, error) {
	var cfg app.AppAWSMarketplaceConfig
	if err := db.WithContext(ctx).
		Where(app.AppAWSMarketplaceConfig{AppID: appID}).
		Where("seller_cloud_connection_id IS NOT NULL AND seller_cloud_connection_id != ''").
		Order("created_at DESC").
		First(&cfg).Error; err != nil {
		return nil, fmt.Errorf("app %s has no aws_marketplace config with a seller_cloud_connection_id: %w", appID, err)
	}
	return &cfg, nil
}

func RecordChangeSet(ctx context.Context, db *gorm.DB, l *zap.Logger, cs *app.AppAWSMarketplaceChangeSet) {
	if cs.Status == "" {
		cs.Status = app.AWSMarketplaceChangeSetStatusPreparing
	}
	if err := db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(cs).Error; err != nil {
		l.Warn("unable to record aws marketplace change set",
			zap.String("change_set_id", cs.ChangeSetID),
			zap.String("app_id", cs.AppID),
			zap.Error(err))
	}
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

// CompleteCreate records the product and offer a succeeded create change set
// made, and the delivery options of the new product.
func CompleteCreate(ctx context.Context, db *gorm.DB, catalog awsmarketplace.CatalogClient, listing *app.AppAWSMarketplaceListing, live *awsmarketplace.ChangeSet) error {
	productID := live.EntityCreatedBy(awsmarketplace.CreateProductChangeName)
	if productID == "" {
		return fmt.Errorf("change set %s did not report the product it created", live.ID)
	}
	listing.SaaSProductID = productID
	listing.OfferID = live.EntityCreatedBy(awsmarketplace.CreateOfferChangeName)
	entity, err := catalog.DescribeEntity(ctx, productID)
	if err != nil {
		return err
	}
	ApplyDeliveryOptions(listing, entity)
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

// Backfill copies the listing's product onto the app's latest aws_marketplace
// config, so readers keyed on saas_product_id work without waiting for the next
// sync.
func Backfill(ctx context.Context, db *gorm.DB, listing *app.AppAWSMarketplaceListing) error {
	if listing.SaaSProductID == "" {
		return nil
	}
	var cfg app.AppAWSMarketplaceConfig
	err := db.WithContext(ctx).
		Where(app.AppAWSMarketplaceConfig{AppID: listing.AppID}).
		Order("created_at DESC").
		First(&cfg).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("unable to get latest aws marketplace config: %w", err)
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
	if err := db.WithContext(ctx).Model(&cfg).Updates(updates).Error; err != nil {
		return fmt.Errorf("unable to backfill aws marketplace config %s: %w", cfg.ID, err)
	}
	return nil
}
