package marketplacelisting

import (
	"context"
	"fmt"

	"go.temporal.io/sdk/activity"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles/marketplacepackage"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
)

type ActivitiesParams struct {
	fx.In

	DB             *gorm.DB `name:"psql"`
	AppsHelpers    *appshelpers.Helpers
	InstallHelpers *installhelpers.Helpers
	Cfg            *internal.Config
	L              *zap.Logger
}

type Activities struct {
	deps        listings.ReconcileDeps
	publishDeps listings.AutoPublishDeps
}

func NewActivities(params ActivitiesParams) *Activities {
	catalog := func(ctx context.Context, orgID, connectionID string) (awsmarketplace.CatalogClient, error) {
		cfg, err := params.InstallHelpers.MarketplaceSellerAWSConfig(ctx, orgID, connectionID)
		if err != nil {
			return nil, err
		}
		return awsmarketplace.NewCatalog(cfg), nil
	}
	packager := marketplacepackage.New(params.DB, params.Cfg, params.L, params.InstallHelpers.MarketplaceSellerAWSConfig)
	return &Activities{
		deps: listings.ReconcileDeps{
			DB:      params.DB,
			L:       params.L,
			Catalog: catalog,
			URLs:    awsmarketplace.PlaneDeliveryURLs(params.Cfg.MarketplacePublicBaseURL()),
		},
		publishDeps: listings.AutoPublishDeps{
			DB:      params.DB,
			L:       params.L,
			Catalog: catalog,
			Stage: func(ctx context.Context, mp *app.AppAWSMarketplaceConfig) (*listings.StagedPackage, error) {
				cfg, err := params.AppsHelpers.GetAppBundleAppConfig(ctx, mp.OrgID, mp.AppID, mp.AppConfigID)
				if err != nil {
					return nil, err
				}
				if cfg.StackConfig.Type != app.StackTypeAWS {
					return nil, stderr.ErrUser{
						Err:         fmt.Errorf("app config stack type is %q", cfg.StackConfig.Type),
						Description: "AWS Marketplace packages require an aws-cloudformation stack",
					}
				}
				d := packager.StageDeps(cfg, mp)
				d.CreatedByID = mp.CreatedByID
				d.KeepAgreementCheckURL = true
				return listings.Stage(ctx, d, mp, listings.StageRequest{Submit: true, RetireUnused: true})
			},
			FinalAttempt: func(ctx context.Context) bool {
				info := activity.GetInfo(ctx)
				return info.RetryPolicy != nil && info.RetryPolicy.MaximumAttempts > 0 && info.Attempt >= info.RetryPolicy.MaximumAttempts
			},
		},
	}
}

type ReconcileListingInput struct {
	AppID       string `json:"app_id" validate:"required"`
	ChangeSetID string `json:"change_set_id,omitempty"`
}

// @temporal-gen-v2 activity
// @start-to-close-timeout 5m
// @schedule-to-close-timeout 15m
// @max-retries 3
// @as-wrapper
func (a *Activities) reconcileListing(ctx context.Context, req *ReconcileListingInput) (*listings.ReconcileResult, error) {
	return listings.Reconcile(ctx, a.deps, req.AppID, req.ChangeSetID)
}

type AutoPublishTemplatesInput struct {
	AppID       string `json:"app_id" validate:"required"`
	ChangeSetID string `json:"change_set_id,omitempty"`
}

// @temporal-gen-v2 activity
// @start-to-close-timeout 5m
// @schedule-to-close-timeout 15m
// @max-retries 3
// @as-wrapper
func (a *Activities) autoPublishTemplates(ctx context.Context, req *AutoPublishTemplatesInput) (*listings.ReconcileResult, error) {
	return listings.AutoPublish(ctx, a.publishDeps, req.AppID, req.ChangeSetID)
}
