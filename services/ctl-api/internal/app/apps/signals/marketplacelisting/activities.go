package marketplacelisting

import (
	"context"

	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
)

type ActivitiesParams struct {
	fx.In

	DB             *gorm.DB `name:"psql"`
	InstallHelpers *installhelpers.Helpers
	Cfg            *internal.Config
	L              *zap.Logger
}

type Activities struct {
	deps listings.ReconcileDeps
}

func NewActivities(params ActivitiesParams) *Activities {
	return &Activities{deps: listings.ReconcileDeps{
		DB: params.DB,
		L:  params.L,
		Catalog: func(ctx context.Context, orgID, connectionID string) (awsmarketplace.CatalogClient, error) {
			cfg, err := params.InstallHelpers.MarketplaceSellerAWSConfig(ctx, orgID, connectionID)
			if err != nil {
				return nil, err
			}
			return awsmarketplace.NewCatalog(cfg), nil
		},
		URLs: awsmarketplace.PlaneDeliveryURLs(params.Cfg.PublicAPIURL),
	}}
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
