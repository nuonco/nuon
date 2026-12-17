package service

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"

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
	reqCtx := ctx.Request.Context()

	mp, err := listings.LatestSellerConfig(reqCtx, s.db, appID)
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

	existing, err := listings.Get(reqCtx, s.db, appID)
	if err != nil {
		ctx.Error(err)
		return
	}
	var orphan *app.AppAWSMarketplaceListing
	switch {
	case existing != nil && existing.SaaSProductID != "":
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("listing product %s exists", existing.SaaSProductID),
			Description: fmt.Sprintf("this app already has AWS Marketplace product %s. Change the listing block and sync to update it.", existing.SaaSProductID),
		})
		return
	case existing != nil && existing.Status == app.AWSMarketplaceListingStatusCreating && existing.CreateChangeSetID != "":
		if err := marketplacelisting.Enqueue(reqCtx, s.db, s.queueClient, appID, existing.CreateChangeSetID); err != nil {
			ctx.Error(err)
			return
		}
		ctx.JSON(http.StatusCreated, existing)
		return
	case existing != nil && existing.Status == app.AWSMarketplaceListingStatusCreating:
		orphan = existing
	case existing != nil:
		if err := s.db.WithContext(reqCtx).Delete(existing).Error; err != nil {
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

	cfg, err := s.appsHelpers.GetAppBundleAppConfig(reqCtx, org.ID, appID, mp.AppConfigID)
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
	urls := listings.DeliveryURLs(awsmarketplace.PlaneDeliveryURLs(s.cfg.MarketplacePublicBaseURL()), mp)
	if err := awsmarketplace.ValidateCreateListing(mp.Listing, urls); err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}
	staged, err := s.stageMarketplacePackage(reqCtx, cfg, mp, StageAWSMarketplacePackageRequest{})
	if err != nil {
		ctx.Error(err)
		return
	}
	sellerCfg, err := s.installsHelpers.MarketplaceSellerAWSConfig(reqCtx, org.ID, mp.SellerCloudConnectionID)
	if err != nil {
		ctx.Error(err)
		return
	}
	catalog := awsmarketplace.NewCatalog(sellerCfg)

	listing := orphan
	if listing == nil {
		listing = &app.AppAWSMarketplaceListing{OrgID: org.ID, AppID: appID, Status: app.AWSMarketplaceListingStatusCreating}
		if err := s.db.WithContext(reqCtx).Create(listing).Error; err != nil {
			ctx.Error(fmt.Errorf("unable to create aws marketplace listing: %w", err))
			return
		}
	}
	titleBase, err := listings.AppTemplateTitleBase(reqCtx, s.db, appID)
	if err != nil {
		ctx.Error(err)
		return
	}
	rev := &app.AppAWSMarketplaceTemplateRevision{
		OrgID:       org.ID,
		AppID:       appID,
		AppConfigID: mp.AppConfigID,
		Title:       listings.TemplateTitle(titleBase, listing.CreatedAt, nil),
		PackageHash: staged.Hash,
		KeyPrefix:   staged.KeyPrefix,
		TemplateURL: staged.TemplateURL,
	}
	changes, err := awsmarketplace.CreateListingChanges(mp.Listing, awsmarketplace.DeploymentTemplate{Title: rev.Title, TemplateURL: staged.TemplateURL}, urls)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}
	listing.AppliedLogoURL, listing.AppliedEULA, listing.AppliedAllowlist = mp.Listing.LogoURL, listings.EULAOrStandard(mp.Listing.EULA), mp.Listing.Allowlist
	cs := &app.AppAWSMarketplaceChangeSet{
		OrgID:          org.ID,
		AppID:          appID,
		AppConfigID:    mp.AppConfigID,
		Name:           listings.CreateChangeSetPrefix + appID,
		Kind:           app.AWSMarketplaceChangeSetKindListingCreate,
		PackageHash:    staged.Hash,
		TemplateURL:    staged.TemplateURL,
		FulfillmentURL: urls.FulfillmentURL,
		LaunchURL:      urls.LaunchURL,
	}
	if err := s.startListingCreate(reqCtx, catalog, listing, changes, cs, rev); err != nil {
		ctx.Error(err)
		return
	}
	if err := marketplacelisting.Enqueue(context.WithoutCancel(reqCtx), s.db, s.queueClient, appID, cs.ChangeSetID); err != nil {
		ctx.Error(fmt.Errorf("started change set %s but unable to watch it, retry the create to resume: %w", cs.ChangeSetID, err))
		return
	}
	ctx.JSON(http.StatusCreated, listing)
}

// startListingCreate starts the create change set and records it with the
// listing. The request token derives from the listing ID, and a listing is kept
// unless AWS rejected the request, so a retry after a lost response sends the
// same token and AWS returns the change set it already started.
func (s *service) startListingCreate(ctx context.Context, catalog awsmarketplace.CatalogClient, listing *app.AppAWSMarketplaceListing, changes []awsmarketplace.Change, cs *app.AppAWSMarketplaceChangeSet, rev *app.AppAWSMarketplaceTemplateRevision) error {
	if listing.ID == "" {
		if err := s.db.WithContext(ctx).Create(listing).Error; err != nil {
			return fmt.Errorf("unable to create aws marketplace listing: %w", err)
		}
	}
	id, err := catalog.StartChangeSet(ctx, cs.Name, awsmarketplace.ChangeSetRequestToken(listings.CreateTokenPrefix, listing.ID, changes), changes)
	if err != nil {
		if !awsmarketplace.IsValidation(err) {
			return marketplaceCatalogError(err)
		}
		if derr := s.db.WithContext(context.WithoutCancel(ctx)).Delete(listing).Error; derr != nil {
			s.l.Warn("unable to clear aws marketplace listing after a rejected create", zap.String("app_id", listing.AppID), zap.Error(derr))
		}
		return stderr.ErrUser{Err: err, Description: err.Error()}
	}
	doneCtx := context.WithoutCancel(ctx)
	listing.CreateChangeSetID = id
	cs.ChangeSetID, cs.EntityID = id, listing.ID
	if err := s.db.WithContext(doneCtx).Transaction(func(tx *gorm.DB) error {
		if err := listings.Save(doneCtx, tx, listing); err != nil {
			return err
		}
		if err := listings.InsertChangeSet(doneCtx, tx, cs); err != nil {
			return err
		}
		if rev == nil {
			return nil
		}
		rev.ChangeSetID = id
		if err := tx.WithContext(doneCtx).Create(rev).Error; err != nil {
			return fmt.Errorf("unable to record aws marketplace template revision: %w", err)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("started change set %s but unable to record it, retry the create to resume: %w", id, err)
	}
	return nil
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
	reqCtx := ctx.Request.Context()
	listing, err := listings.Get(reqCtx, s.db, appID)
	if err != nil {
		ctx.Error(err)
		return
	}
	if listing == nil || listing.SaaSProductID == "" {
		ctx.Error(stderr.ErrUser{Err: fmt.Errorf("no listing product"), Description: "the app has no AWS Marketplace listing yet. Create it with nuon marketplace listing create."})
		return
	}
	mp, err := listings.LatestSellerConfig(reqCtx, s.db, appID)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "the app has no aws_marketplace config with a seller connection"})
		return
	}
	if mp.Listing == nil || mp.Listing.Visibility != config.AWSMarketplaceListingVisibilityPublic {
		ctx.Error(stderr.ErrUser{Err: fmt.Errorf("listing visibility is not public"), Description: `set visibility = "public" in the aws_marketplace.listing block and sync it first`})
		return
	}
	listing.PublishRequested = true
	if err := listings.Save(reqCtx, s.db, listing); err != nil {
		ctx.Error(err)
		return
	}
	if err := marketplacelisting.Enqueue(reqCtx, s.db, s.queueClient, appID, ""); err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusAccepted, listing)
}
