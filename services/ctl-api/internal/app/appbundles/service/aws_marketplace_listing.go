package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/apps/signals/marketplacelisting"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// @ID			CreateAppAWSMarketplaceListing
// @Summary		create the AWS Marketplace listing from app config
// @Description	Creates the SaaS product described by the app's aws_marketplace.listing config, with a Quick Launch delivery option and a free contract offer, in one AWS Marketplace change set. The listing is Limited to the allowlist. After it exists, each app sync brings it back in line with config.
// @Tags			app-bundles
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id	path	string	true	"app ID"
// @Success		201	{object}	app.AppAWSMarketplaceListing
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/aws-marketplace/listing [post]
func (s *service) CreateAppAWSMarketplaceListing(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	appID := ctx.Param("app_id")

	mp, err := listings.LatestSellerConfig(ctx, s.db, appID)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "the app has no aws_marketplace config with a seller connection"})
		return
	}
	if mp.Listing == nil {
		ctx.Error(stderr.ErrUser{Err: fmt.Errorf("no listing block"), Description: "add an aws_marketplace.listing block to the app config and sync it first"})
		return
	}
	if mp.PackageBucketName == "" {
		ctx.Error(stderr.ErrUser{Err: fmt.Errorf("no package bucket"), Description: "aws_marketplace needs package_bucket_name to stage the Quick Launch template"})
		return
	}

	existing, err := listings.Get(ctx, s.db, appID)
	if err != nil {
		ctx.Error(err)
		return
	}
	switch {
	case existing != nil && existing.SaaSProductID != "":
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("listing product %s exists", existing.SaaSProductID),
			Description: fmt.Sprintf("this app already has AWS Marketplace product %s. Change the listing block and sync to update it.", existing.SaaSProductID),
		})
		return
	case existing != nil && existing.Status == app.AWSMarketplaceListingStatusCreating:
		ctx.JSON(http.StatusCreated, existing)
		return
	case existing != nil:
		if err := s.db.WithContext(ctx).Delete(existing).Error; err != nil {
			ctx.Error(fmt.Errorf("unable to clear failed listing: %w", err))
			return
		}
	}
	if mp.SaaSProductID != "" {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("saas_product_id is set"),
			Description: fmt.Sprintf("aws_marketplace sets saas_product_id %s, so the app already sells an existing product. Remove saas_product_id to create a new listing.", mp.SaaSProductID),
		})
		return
	}

	cfg, err := s.appsHelpers.GetAppBundleAppConfig(ctx, org.ID, appID, mp.AppConfigID)
	if err != nil {
		ctx.Error(err)
		return
	}
	if cfg.StackConfig.Type != app.StackTypeAWS {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("app config stack type is %q", cfg.StackConfig.Type),
			Description: "AWS Marketplace listings require an aws-cloudformation stack",
		})
		return
	}
	staged, err := s.stageMarketplacePackage(ctx, cfg, mp, StageAWSMarketplacePackageRequest{})
	if err != nil {
		ctx.Error(err)
		return
	}
	urls := awsmarketplace.PlaneDeliveryURLs(s.cfg.PublicAPIURL)
	changes, err := awsmarketplace.CreateListingChanges(mp.Listing, staged.TemplateURL, urls)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}
	sellerCfg, err := s.installsHelpers.MarketplaceSellerAWSConfig(ctx, org.ID, mp.SellerCloudConnectionID)
	if err != nil {
		ctx.Error(err)
		return
	}
	catalog := awsmarketplace.NewCatalog(sellerCfg)

	listing := &app.AppAWSMarketplaceListing{
		OrgID:            org.ID,
		AppID:            appID,
		Status:           app.AWSMarketplaceListingStatusCreating,
		AppliedLogoURL:   mp.Listing.LogoURL,
		AppliedEULA:      listings.EULAOrStandard(mp.Listing.EULA),
		AppliedAllowlist: mp.Listing.Allowlist,
	}
	if err := s.db.WithContext(ctx).Create(listing).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to create aws marketplace listing: %w", err))
		return
	}

	name := listings.CreateChangeSetPrefix + appID
	id, err := catalog.StartChangeSet(ctx, name, awsmarketplace.ChangeSetRequestToken(listings.CreateTokenPrefix, listing.ID, changes), changes)
	if err != nil {
		if derr := s.db.WithContext(ctx).Delete(listing).Error; derr != nil {
			s.l.Warn("unable to clear aws marketplace listing after a failed create", zap.String("app_id", appID), zap.Error(derr))
		}
		if awsmarketplace.IsValidation(err) {
			ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
			return
		}
		ctx.Error(err)
		return
	}
	listing.CreateChangeSetID = id
	if err := listings.Save(ctx, s.db, listing); err != nil {
		ctx.Error(err)
		return
	}
	s.recordMarketplaceChangeSet(ctx, &app.AppAWSMarketplaceChangeSet{
		OrgID:          org.ID,
		AppID:          appID,
		AppConfigID:    mp.AppConfigID,
		ChangeSetID:    id,
		Name:           name,
		EntityID:       listing.ID,
		Kind:           app.AWSMarketplaceChangeSetKindListingCreate,
		PackageHash:    staged.Hash,
		TemplateURL:    staged.TemplateURL,
		FulfillmentURL: urls.FulfillmentURL,
		LaunchURL:      urls.LaunchURL,
	})
	if err := marketplacelisting.Enqueue(ctx, s.queueClient, appID, id); err != nil {
		s.l.Warn("unable to enqueue aws marketplace listing reconcile", zap.String("app_id", appID), zap.Error(err))
	}
	ctx.JSON(http.StatusCreated, listing)
}

// @ID			PublishAppAWSMarketplaceListing
// @Summary		request a public AWS Marketplace listing
// @Description	Asks AWS Marketplace to make the app's listing public. The listing config must set visibility to public. AWS reviews the request, which can take several days; the listing stays Limited to the allowlist until AWS approves it.
// @Tags			app-bundles
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id	path	string	true	"app ID"
// @Success		202	{object}	app.AppAWSMarketplaceListing
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/aws-marketplace/listing/publish [post]
func (s *service) PublishAppAWSMarketplaceListing(ctx *gin.Context) {
	appID := ctx.Param("app_id")
	listing, err := listings.Get(ctx, s.db, appID)
	if err != nil {
		ctx.Error(err)
		return
	}
	if listing == nil || listing.SaaSProductID == "" {
		ctx.Error(stderr.ErrUser{Err: fmt.Errorf("no listing product"), Description: "the app has no AWS Marketplace listing yet. Create it with nuon marketplace listing create."})
		return
	}
	mp, err := listings.LatestSellerConfig(ctx, s.db, appID)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "the app has no aws_marketplace config with a seller connection"})
		return
	}
	if mp.Listing == nil || mp.Listing.Visibility != config.AWSMarketplaceListingVisibilityPublic {
		ctx.Error(stderr.ErrUser{Err: fmt.Errorf("listing visibility is not public"), Description: `set visibility = "public" in the aws_marketplace.listing block and sync it first`})
		return
	}
	listing.PublishRequested = true
	if err := listings.Save(ctx, s.db, listing); err != nil {
		ctx.Error(err)
		return
	}
	if err := marketplacelisting.Enqueue(ctx, s.queueClient, appID, ""); err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusAccepted, listing)
}
