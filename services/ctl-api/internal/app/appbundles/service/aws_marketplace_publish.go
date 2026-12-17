package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

var marketplaceVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

type StageAWSMarketplacePackageRequest struct {
	Submit            bool   `json:"submit"`
	Force             bool   `json:"force"`
	AgreementCheckURL string `json:"agreement_check_url"`
}

type AWSMarketplaceStagedPackage struct {
	Changed          bool   `json:"changed"`
	Hash             string `json:"hash"`
	PreviousHash     string `json:"previous_hash,omitempty"`
	Bucket           string `json:"bucket"`
	BucketRegion     string `json:"bucket_region"`
	KeyPrefix        string `json:"key_prefix"`
	TemplateURL      string `json:"template_url"`
	ChangeSetID      string `json:"change_set_id,omitempty"`
	DeliveryOptionID string `json:"delivery_option_id,omitempty"`
}

// @ID			StageAppConfigAWSMarketplacePackage
// @Summary		stage the AWS Marketplace package for an app config
// @Description	Uploads the Quick Launch package to the seller connection's package bucket when the compiled stack differs from the last staged one. With submit, it also starts the AWS Marketplace change set that points Quick Launch at the new template. AWS Marketplace reviews that change set before buyers see it.
// @Tags			app-bundles
// @Accept			json
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id		path	string								true	"app ID"
// @Param			config_id	path	string								true	"app config ID"
// @Param			req			body	StageAWSMarketplacePackageRequest	true	"Input"
// @Success		200	{object}	AWSMarketplaceStagedPackage
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/configs/{config_id}/aws-marketplace-stage [post]
func (s *service) StageAppConfigAWSMarketplacePackage(ctx *gin.Context) {
	var req StageAWSMarketplacePackageRequest
	if err := ctx.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	reqCtx := ctx.Request.Context()
	cfg, err := s.appsHelpers.GetAppBundleAppConfig(reqCtx, org.ID, ctx.Param("app_id"), ctx.Param("config_id"))
	if err != nil {
		ctx.Error(err)
		return
	}
	if cfg.StackConfig.Type != app.StackTypeAWS {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("app config stack type is %q", cfg.StackConfig.Type),
			Description: "AWS Marketplace packages require an aws-cloudformation stack",
		})
		return
	}

	var mp app.AppAWSMarketplaceConfig
	if err := s.db.WithContext(reqCtx).Where(app.AppAWSMarketplaceConfig{AppConfigID: cfg.ID}).First(&mp).Error; err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "the app config has no aws_marketplace config"})
		return
	}
	if req.Submit && !req.Force {
		drives, err := listings.DrivesListing(reqCtx, s.db, cfg.AppID, cfg.ID)
		if err != nil {
			ctx.Error(err)
			return
		}
		if !drives {
			ctx.Error(stderr.ErrUser{
				Err:         fmt.Errorf("app config %s does not drive the listing", cfg.ID),
				Description: "this app config does not drive the listing: when a branch sets aws_marketplace listing_branch to its own name, only that branch's newest config drives it, and a config that names another branch never does. Pass force to submit it anyway",
			})
			return
		}
	}
	if mp.SellerCloudConnectionID == "" || mp.PackageBucketName == "" {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("aws_marketplace config %s is incomplete", mp.ID),
			Description: "aws_marketplace needs seller_cloud_connection_id and package_bucket_name to stage a package",
		})
		return
	}
	if req.Submit && mp.SaaSProductID == "" {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("aws_marketplace config %s has no saas_product_id", mp.ID),
			Description: "submitting a package needs a SaaS product: set saas_product_id, or create the listing with nuon marketplace listing create",
		})
		return
	}

	staged, err := s.stageMarketplacePackage(reqCtx, cfg, &mp, req)
	if err != nil {
		ctx.Error(marketplaceCatalogError(err))
		return
	}
	ctx.JSON(http.StatusOK, staged)
}

func (s *service) stageMarketplacePackage(ctx context.Context, cfg *app.AppConfig, mp *app.AppAWSMarketplaceConfig, req StageAWSMarketplacePackageRequest) (*AWSMarketplaceStagedPackage, error) {
	staged, err := listings.Stage(ctx, s.marketplacePackager.StageDeps(cfg, mp), mp, listings.StageRequest{
		Submit:            req.Submit,
		Force:             req.Force,
		AgreementCheckURL: req.AgreementCheckURL,
	})
	if err != nil {
		return nil, err
	}
	out := AWSMarketplaceStagedPackage(*staged)
	return &out, nil
}

type CreateAWSMarketplaceContainerVersionRequest struct {
	Version      string   `json:"version"`
	Images       []string `json:"images"`
	AppBuildIDs  []string `json:"app_build_ids,omitempty"`
	ReleaseNotes string   `json:"release_notes"`
}

// @ID			CreateAppAWSMarketplaceContainerVersion
// @Summary		publish a container add-on version to AWS Marketplace
// @Description	Starts the AWS Marketplace change set that adds a version to the app's container add-on product. Push the images to the add-on's AWS Marketplace repositories first. AWS Marketplace scans the images before the version is available.
// @Tags			app-bundles
// @Accept			json
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id	path	string										true	"app ID"
// @Param			req		body	CreateAWSMarketplaceContainerVersionRequest	true	"Input"
// @Success		201	{object}	awsmarketplace.ChangeSet
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/aws-marketplace/container-versions [post]
func (s *service) CreateAppAWSMarketplaceContainerVersion(ctx *gin.Context) {
	var req CreateAWSMarketplaceContainerVersionRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	if len(req.Images) == 0 {
		ctx.Error(stderr.ErrUser{Err: fmt.Errorf("images are required"), Description: "pass at least one AWS Marketplace image URI"})
		return
	}
	if !marketplaceVersionPattern.MatchString(req.Version) {
		ctx.Error(stderr.ErrUser{Err: fmt.Errorf("invalid version %q", req.Version), Description: "version must be letters, digits, dots, dashes or underscores"})
		return
	}
	reqCtx := ctx.Request.Context()
	mp, catalog, err := s.marketplaceCatalog(reqCtx, ctx.Param("app_id"))
	if err != nil {
		ctx.Error(err)
		return
	}
	if mp.ContainerProductID == "" {
		ctx.Error(stderr.ErrUser{Err: fmt.Errorf("no container product"), Description: "aws_marketplace needs container_product_id to publish a container version"})
		return
	}
	var targets []AWSMarketplaceImageTarget
	if len(req.AppBuildIDs) > 0 {
		pending, err := listings.PendingProductChangeSet(reqCtx, s.db, mp.AppID, mp.ContainerProductID)
		if err != nil {
			ctx.Error(err)
			return
		}
		if pending != nil {
			if _, err := listings.RefreshChangeSet(reqCtx, s.db, s.l, catalog, pending, 0); err != nil {
				ctx.Error(marketplaceCatalogError(err))
				return
			}
			if !pending.Status.Terminal() {
				ctx.Error(stderr.ErrConflict{Err: fmt.Errorf("pending change set %s", pending.ChangeSetID), Description: fmt.Sprintf("wait for AWS Marketplace change set %s to finish before releasing app images", pending.ChangeSetID)})
				return
			}
		}
		targets, err = s.marketplaceImageTargets(reqCtx, mp)
		if err != nil {
			ctx.Error(err)
			return
		}
		if !req.matchesTargets(targets) {
			ctx.Error(stderr.NewInvalidRequest(fmt.Errorf("image builds do not match the current Marketplace config; rerun the release")))
			return
		}
	}
	change, err := awsmarketplace.ContainerVersionChange(mp.ContainerProductID, awsmarketplace.ContainerVersion{
		Version:      req.Version,
		ReleaseNotes: req.ReleaseNotes,
		Images:       req.Images,
	})
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}
	revision, err := listings.RetryRevision(reqCtx, s.db, mp.AppID, mp.ContainerProductID, "")
	if err != nil {
		ctx.Error(err)
		return
	}
	token := awsmarketplace.ChangeRequestToken("nuon-cv-", revision, change)
	id, err := catalog.StartChangeSet(reqCtx, "nuon-container-"+req.Version, token, []awsmarketplace.Change{change})
	if err != nil {
		ctx.Error(marketplaceCatalogError(err))
		return
	}
	cs := &app.AppAWSMarketplaceChangeSet{
		OrgID:       mp.OrgID,
		AppID:       mp.AppID,
		AppConfigID: mp.AppConfigID,
		ChangeSetID: id,
		Name:        "nuon-container-" + req.Version,
		EntityID:    mp.ContainerProductID,
		Kind:        app.AWSMarketplaceChangeSetKindContainerVersion,
		Version:     req.Version,
	}
	if len(targets) == 0 {
		s.recordMarketplaceChangeSet(context.WithoutCancel(reqCtx), cs)
	} else if err := s.trackImageRelease(context.WithoutCancel(reqCtx), cs, targets); err != nil {
		ctx.Error(fmt.Errorf("AWS accepted change set %s but Nuon could not track image builds: %w", id, err))
		return
	}
	ctx.JSON(http.StatusCreated, awsmarketplace.ChangeSet{ID: id, Name: "nuon-container-" + req.Version, Status: "PREPARING"})
}

// @ID			GetAppAWSMarketplaceChangeSet
// @Summary		get an AWS Marketplace change set
// @Description	Returns the status of a change set started for the app's AWS Marketplace products.
// @Tags			app-bundles
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id			path	string	true	"app ID"
// @Param			change_set_id	path	string	true	"change set ID"
// @Success		200	{object}	awsmarketplace.ChangeSet
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/aws-marketplace/change-sets/{change_set_id} [get]
func (s *service) GetAppAWSMarketplaceChangeSet(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	reqCtx := ctx.Request.Context()
	var cs app.AppAWSMarketplaceChangeSet
	if err := s.db.WithContext(reqCtx).
		Where(app.AppAWSMarketplaceChangeSet{OrgID: org.ID, AppID: ctx.Param("app_id"), ChangeSetID: ctx.Param("change_set_id")}).
		First(&cs).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get aws marketplace change set: %w", err))
		return
	}
	if cs.FailureCode == listings.AutoPublishFailureCode {
		ctx.JSON(http.StatusOK, &awsmarketplace.ChangeSet{
			ID:                 cs.ChangeSetID,
			Name:               cs.Name,
			Status:             awsmarketplace.ChangeSetFailed,
			FailureCode:        cs.FailureCode,
			FailureDescription: cs.FailureDescription,
		})
		return
	}
	catalog, err := s.changeSetCatalog(reqCtx, &cs, nil)
	if err != nil {
		ctx.Error(err)
		return
	}
	live, err := listings.RefreshChangeSet(reqCtx, s.db, s.l, catalog, &cs, 0)
	if err == nil && live == nil {
		live, err = catalog.DescribeChangeSet(reqCtx, cs.ChangeSetID)
	}
	if err != nil {
		ctx.Error(marketplaceCatalogError(err))
		return
	}
	if unsettledListingChangeSet(&cs) {
		s.settleListingChangeSets(reqCtx, catalog, cs.AppID)
	}
	ctx.JSON(http.StatusOK, live)
}

func marketplaceCatalogError(err error) error {
	switch {
	case awsmarketplace.IsResourceInUse(err):
		return stderr.ErrConflict{Err: err, Description: "AWS Marketplace is still processing another change set for this product; wait for it to finish and try again"}
	case awsmarketplace.IsValidation(err):
		return stderr.ErrUser{Err: err, Description: err.Error()}
	case awsmarketplace.IsNotFound(err):
		return stderr.ErrNotFound{Err: err, Description: err.Error()}
	}
	return err
}

func (s *service) marketplaceCatalog(ctx context.Context, appID string) (*app.AppAWSMarketplaceConfig, awsmarketplace.CatalogClient, error) {
	mp, err := s.installsHelpers.LatestMarketplaceConfig(ctx, appID)
	if err != nil {
		mp, err = listings.LatestSellerConfig(ctx, s.db, appID)
	}
	if err != nil {
		return nil, nil, stderr.ErrUser{Err: err, Description: "the app has no aws_marketplace config with a seller connection"}
	}
	sellerCfg, err := s.installsHelpers.MarketplaceSellerAWSConfig(ctx, mp.OrgID, mp.SellerCloudConnectionID)
	if err != nil {
		return nil, nil, err
	}
	return mp, awsmarketplace.NewCatalog(sellerCfg), nil
}
