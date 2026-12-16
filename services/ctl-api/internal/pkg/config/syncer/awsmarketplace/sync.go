package awsmarketplace

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/pkg/config/sync"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/config/build"
)

func Sync(ctx context.Context, db *gorm.DB, cfg *config.AppConfig, appID, appConfigID, orgID string) error {
	if cfg.AWSMarketplace == nil {
		return nil
	}

	if !app.FeatureForced(app.OrgFeatureAWSMarketplace) {
		var org app.Org
		if res := db.WithContext(ctx).Select("id", "features").First(&org, "id = ?", orgID); res.Error != nil {
			return sync.SyncInternalErr{
				Description: "unable to get org",
				Err:         res.Error,
			}
		}
		if !org.Features[string(app.OrgFeatureAWSMarketplace)] {
			err := fmt.Errorf("aws_marketplace requires the %s feature", app.OrgFeatureAWSMarketplace)
			return sync.SyncErr{
				Resource:    "aws-marketplace",
				Description: fmt.Sprintf("The aws_marketplace block requires the '%s' feature to be enabled for your organization.", app.OrgFeatureAWSMarketplace),
				Err:         err,
			}
		}
	}

	obj, err := build.AWSMarketplaceConfig(cfg.AWSMarketplace, appID, appConfigID)
	if err != nil {
		return sync.SyncErr{
			Resource:    "aws-marketplace",
			Description: err.Error(),
			Err:         err,
		}
	}

	obj.OrgID = orgID

	if err := validateSellerConnection(ctx, db, obj); err != nil {
		return err
	}

	if err := applyManagedListing(ctx, db, obj); err != nil {
		return err
	}

	if res := db.WithContext(ctx).Create(obj); res.Error != nil {
		return sync.SyncInternalErr{
			Description: "unable to create app aws marketplace config",
			Err:         res.Error,
		}
	}

	return nil
}

func validateSellerConnection(ctx context.Context, db *gorm.DB, obj *app.AppAWSMarketplaceConfig) error {
	if obj.SellerCloudConnectionID == "" {
		return nil
	}

	var connections []app.CloudConnection
	res := db.WithContext(ctx).
		Select("id", "preset").
		Where(app.CloudConnection{ID: obj.SellerCloudConnectionID, OrgID: obj.OrgID}).
		Limit(1).
		Find(&connections)
	if res.Error != nil {
		return sync.SyncInternalErr{
			Description: "unable to get seller cloud connection",
			Err:         res.Error,
		}
	}

	var connection *app.CloudConnection
	if len(connections) > 0 {
		connection = &connections[0]
	}
	return checkSellerConnection(obj.SellerCloudConnectionID, connection)
}

func checkSellerConnection(id string, connection *app.CloudConnection) error {
	if connection == nil {
		err := fmt.Errorf("seller cloud connection %s not found", id)
		return sync.SyncErr{
			Resource:    "aws-marketplace",
			Description: fmt.Sprintf("seller_cloud_connection_id %s was not found in this organization.", id),
			Err:         err,
		}
	}
	if connection.Preset != app.CloudConnectionPresetAWSMarketplaceSeller {
		err := fmt.Errorf("cloud connection %s has preset %q", id, connection.Preset)
		return sync.SyncErr{
			Resource:    "aws-marketplace",
			Description: fmt.Sprintf("seller_cloud_connection_id %s must be a cloud connection with the %s preset.", id, app.CloudConnectionPresetAWSMarketplaceSeller),
			Err:         err,
		}
	}
	return nil
}

func applyManagedListing(ctx context.Context, db *gorm.DB, obj *app.AppAWSMarketplaceConfig) error {
	var listing app.AppAWSMarketplaceListing
	res := db.WithContext(ctx).Where(app.AppAWSMarketplaceListing{AppID: obj.AppID}).Limit(1).Find(&listing)
	if res.Error != nil {
		return sync.SyncInternalErr{
			Description: "unable to get app aws marketplace listing",
			Err:         res.Error,
		}
	}
	if res.RowsAffected == 0 {
		return nil
	}
	return mergeManagedListing(obj, &listing)
}

func mergeManagedListing(obj *app.AppAWSMarketplaceConfig, listing *app.AppAWSMarketplaceListing) error {
	if listing.SaaSProductID == "" {
		return nil
	}
	if obj.SaaSProductID != "" && obj.SaaSProductID != listing.SaaSProductID {
		err := fmt.Errorf("saas_product_id %s does not match listing product %s", obj.SaaSProductID, listing.SaaSProductID)
		return sync.SyncErr{
			Resource:    "aws-marketplace",
			Description: fmt.Sprintf("saas_product_id is %s, but nuon created product %s for this app's listing. Remove saas_product_id from the config.", obj.SaaSProductID, listing.SaaSProductID),
			Err:         err,
		}
	}
	obj.SaaSProductID = listing.SaaSProductID
	if obj.DeliveryOptionID == "" {
		obj.DeliveryOptionID = listing.QuickLaunchDeliveryOptionID
	}
	return nil
}
