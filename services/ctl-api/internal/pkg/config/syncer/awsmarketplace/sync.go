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

	if res := db.WithContext(ctx).Create(obj); res.Error != nil {
		return sync.SyncInternalErr{
			Description: "unable to create app aws marketplace config",
			Err:         res.Error,
		}
	}

	return nil
}
