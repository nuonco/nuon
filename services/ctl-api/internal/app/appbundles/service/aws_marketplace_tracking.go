package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/smithy-go"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	cloudconnections "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

const marketplaceChangeSetRefreshInterval = 20 * time.Second

type AWSMarketplaceListingStatus string

const (
	AWSMarketplaceListingStatusInProgress AWSMarketplaceListingStatus = "in_progress"
	AWSMarketplaceListingStatusFailed     AWSMarketplaceListingStatus = "failed"
	AWSMarketplaceListingStatusLimited    AWSMarketplaceListingStatus = "limited"
	AWSMarketplaceListingStatusPublic     AWSMarketplaceListingStatus = "public"
	AWSMarketplaceListingStatusRestricted AWSMarketplaceListingStatus = "restricted"
	AWSMarketplaceListingStatusUnknown    AWSMarketplaceListingStatus = "unknown"
	AWSMarketplaceListingStatusNotCreated AWSMarketplaceListingStatus = "not_created"
)

type AWSMarketplaceDeliveryOption struct {
	ID             string `json:"id"`
	Title          string `json:"title,omitempty"`
	Visibility     string `json:"visibility,omitempty"`
	QuickLaunch    bool   `json:"quick_launch"`
	FulfillmentURL string `json:"fulfillment_url,omitempty"`
	LaunchURL      string `json:"launch_url,omitempty"`
	TemplateURL    string `json:"template_url,omitempty"`
}

type AWSMarketplaceDrift struct {
	DeliveryOptionID string `json:"delivery_option_id"`
	Field            string `json:"field"`
	Expected         string `json:"expected"`
	Live             string `json:"live"`
}

type AWSMarketplaceListingPackage struct {
	Hash               string `json:"hash"`
	AppConfigID        string `json:"app_config_id,omitempty"`
	TemplateURL        string `json:"template_url"`
	SubmittedHash      string `json:"submitted_hash,omitempty"`
	SubmittedProductID string `json:"submitted_product_id,omitempty"`
	ChangeSetID        string `json:"change_set_id,omitempty"`
}

type AWSMarketplaceListing struct {
	AppConfigID             string `json:"app_config_id"`
	SaaSProductID           string `json:"saas_product_id"`
	ContainerProductID      string `json:"container_product_id,omitempty"`
	DeliveryOptionID        string `json:"delivery_option_id,omitempty"`
	SellerCloudConnectionID string `json:"seller_cloud_connection_id"`
	SellerConnectionStatus  string `json:"seller_connection_status,omitempty"`
	SellerConnectionMessage string `json:"seller_connection_message,omitempty"`
	AutoPublishTemplates    bool   `json:"auto_publish_templates"`

	Status            AWSMarketplaceListingStatus `json:"status" swaggertype:"string"`
	StatusDescription string                      `json:"status_description,omitempty"`
	ProductTitle      string                      `json:"product_title,omitempty"`
	Visibility        string                      `json:"visibility,omitempty"`
	LiveError         string                      `json:"live_error,omitempty"`

	ExpectedFulfillmentURL string                         `json:"expected_fulfillment_url"`
	ExpectedLaunchURL      string                         `json:"expected_launch_url"`
	DeliveryOptions        []AWSMarketplaceDeliveryOption `json:"delivery_options"`
	Drift                  []AWSMarketplaceDrift          `json:"drift"`

	LatestPackage   *AWSMarketplaceListingPackage   `json:"latest_package,omitempty"`
	LatestChangeSet *app.AppAWSMarketplaceChangeSet `json:"latest_change_set,omitempty"`
	CheckedAt       time.Time                       `json:"checked_at"`

	// ManagedListing is set when Nuon created the product from the app's
	// aws_marketplace.listing config. ListingConfigured reports whether the
	// latest config has a listing block.
	ManagedListing    *app.AppAWSMarketplaceListing `json:"managed_listing,omitempty"`
	ListingConfigured bool                          `json:"listing_configured"`
}

func (s *service) recordMarketplaceChangeSet(ctx context.Context, cs *app.AppAWSMarketplaceChangeSet) {
	listings.RecordChangeSet(ctx, s.db, s.l, cs)
}

func (s *service) refreshMarketplaceChangeSet(ctx context.Context, catalog awsmarketplace.CatalogClient, cs *app.AppAWSMarketplaceChangeSet) error {
	if cs.Status.Terminal() || cs.ID == "" {
		return nil
	}
	previous := cs.RefreshedAt
	claimedAt, claimed, err := s.claimMarketplaceChangeSetRefresh(ctx, cs)
	if err != nil || !claimed {
		return err
	}
	if _, err := listings.RefreshChangeSet(ctx, s.db, s.l, catalog, cs, 0); err != nil {
		s.releaseMarketplaceChangeSetRefresh(context.WithoutCancel(ctx), cs, claimedAt, previous)
		return err
	}
	return nil
}

func (s *service) claimMarketplaceChangeSetRefresh(ctx context.Context, cs *app.AppAWSMarketplaceChangeSet) (time.Time, bool, error) {
	// Postgres keeps microseconds; the release matches on the exact stored value.
	now := time.Now().Truncate(time.Microsecond)
	res := s.db.WithContext(ctx).
		Model(&app.AppAWSMarketplaceChangeSet{}).
		Where(app.AppAWSMarketplaceChangeSet{ID: cs.ID}).
		Where("refreshed_at IS NULL OR refreshed_at < ?", now.Add(-marketplaceChangeSetRefreshInterval)).
		Update("refreshed_at", now)
	if res.Error != nil {
		return now, false, fmt.Errorf("unable to claim refresh of change set %s: %w", cs.ChangeSetID, res.Error)
	}
	return now, res.RowsAffected > 0, nil
}

// releaseMarketplaceChangeSetRefresh undoes a claim whose read from AWS
// failed, so the next request reads again instead of serving the stored
// status until the claim expires.
func (s *service) releaseMarketplaceChangeSetRefresh(ctx context.Context, cs *app.AppAWSMarketplaceChangeSet, claimedAt time.Time, previous *time.Time) {
	if err := s.db.WithContext(ctx).
		Model(&app.AppAWSMarketplaceChangeSet{}).
		Where(app.AppAWSMarketplaceChangeSet{ID: cs.ID, RefreshedAt: &claimedAt}).
		Update("refreshed_at", previous).Error; err != nil {
		s.l.Warn("unable to release aws marketplace change set refresh", zap.String("change_set_id", cs.ChangeSetID), zap.Error(err))
	}
}

// @ID			GetAppAWSMarketplaceChangeSets
// @Summary		list AWS Marketplace change sets
// @Description	Returns the change sets Nuon started on the app's AWS Marketplace products, newest first. Change sets still in progress are refreshed from AWS Marketplace.
// @Tags			app-bundles
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id	path	string	true	"app ID"
// @Param			offset	query	int		false	"pagination offset"	Default(0)
// @Param			limit	query	int		false	"page size"			Default(10)
// @Success		200	{array}		app.AppAWSMarketplaceChangeSet
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/aws-marketplace/change-sets [get]
func (s *service) GetAppAWSMarketplaceChangeSets(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	var sets []app.AppAWSMarketplaceChangeSet
	if err := s.db.WithContext(ctx).
		Scopes(scopes.WithOffsetPagination).
		Where(app.AppAWSMarketplaceChangeSet{OrgID: org.ID, AppID: ctx.Param("app_id")}).
		Order("created_at DESC, id DESC").
		Find(&sets).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to list aws marketplace change sets: %w", err))
		return
	}
	sets, err = db.HandlePaginatedResponse(ctx, sets)
	if err != nil {
		ctx.Error(err)
		return
	}
	s.refreshPendingChangeSets(ctx.Request.Context(), sets)
	ctx.JSON(http.StatusOK, sets)
}

func (s *service) refreshPendingChangeSets(ctx context.Context, sets []app.AppAWSMarketplaceChangeSet) {
	catalogs := map[string]awsmarketplace.CatalogClient{}
	var settleCatalog awsmarketplace.CatalogClient
	for i := range sets {
		cs := &sets[i]
		running := !cs.Status.Terminal()
		if !running && !unsettledListingChangeSet(cs) {
			continue
		}
		catalog, err := s.changeSetCatalog(ctx, cs, catalogs)
		if err != nil {
			s.l.Warn("unable to refresh aws marketplace change set", zap.String("change_set_id", cs.ChangeSetID), zap.Error(err))
			continue
		}
		if running {
			if err := s.refreshMarketplaceChangeSet(ctx, catalog, cs); err != nil {
				s.l.Warn("unable to refresh aws marketplace change set", zap.String("change_set_id", cs.ChangeSetID), zap.Error(err))
				continue
			}
		}
		if settleCatalog == nil && unsettledListingChangeSet(cs) {
			settleCatalog = catalog
		}
	}
	if settleCatalog != nil {
		s.settleListingChangeSets(ctx, settleCatalog, sets[0].AppID)
	}
}

func unsettledListingChangeSet(cs *app.AppAWSMarketplaceChangeSet) bool {
	return cs.Kind.IsListing() && cs.Status.Terminal() && cs.SettledAt == nil
}

// settleListingChangeSets records finished listing change sets on the app's
// listing. No worker follows a publish change set to its end, so a change set
// read is often the first to see it finish.
func (s *service) settleListingChangeSets(ctx context.Context, catalog awsmarketplace.CatalogClient, appID string) {
	listing, err := listings.Get(ctx, s.db, appID)
	if err == nil && listing != nil {
		err = listings.SettleFinished(ctx, s.db, catalog, listing)
	}
	if err != nil {
		s.l.Warn("unable to settle aws marketplace listing change sets", zap.String("app_id", appID), zap.Error(err))
	}
}

// changeSetCatalog reads a change set through the seller connection of the app
// config that started it, because the app may have switched seller accounts
// after it started. Change sets without a recorded config use the current one.
func (s *service) changeSetCatalog(ctx context.Context, cs *app.AppAWSMarketplaceChangeSet, catalogs map[string]awsmarketplace.CatalogClient) (awsmarketplace.CatalogClient, error) {
	connectionID, err := s.changeSetSellerConnectionID(ctx, cs)
	if err != nil {
		return nil, err
	}
	if catalog, ok := catalogs[connectionID]; ok {
		return catalog, nil
	}
	sellerCfg, err := s.installsHelpers.MarketplaceSellerAWSConfig(ctx, cs.OrgID, connectionID)
	if err != nil {
		return nil, err
	}
	catalog := awsmarketplace.NewCatalog(sellerCfg)
	if catalogs != nil {
		catalogs[connectionID] = catalog
	}
	return catalog, nil
}

func (s *service) changeSetSellerConnectionID(ctx context.Context, cs *app.AppAWSMarketplaceChangeSet) (string, error) {
	if cs.AppConfigID != "" {
		var mp app.AppAWSMarketplaceConfig
		res := s.db.WithContext(ctx).
			Select("seller_cloud_connection_id").
			Where(app.AppAWSMarketplaceConfig{OrgID: cs.OrgID, AppID: cs.AppID, AppConfigID: cs.AppConfigID}).
			Limit(1).
			Find(&mp)
		if res.Error != nil {
			return "", fmt.Errorf("unable to get aws marketplace config for app config %s: %w", cs.AppConfigID, res.Error)
		}
		if mp.SellerCloudConnectionID != "" {
			return mp.SellerCloudConnectionID, nil
		}
	}
	current, err := listings.LatestSellerConfig(ctx, s.db, cs.AppID)
	if err != nil {
		return "", stderr.ErrUser{Err: err, Description: "the app has no aws_marketplace config with a seller connection"}
	}
	return current.SellerCloudConnectionID, nil
}

// @ID			GetAppAWSMarketplaceListing
// @Summary		get the AWS Marketplace listing state
// @Description	Returns the app's AWS Marketplace listing as AWS Marketplace serves it, the delivery URLs this control plane expects, any drift between them, the latest staged package, and the latest change set.
// @Tags			app-bundles
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id	path	string	true	"app ID"
// @Success		200	{object}	AWSMarketplaceListing
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/aws-marketplace/listing [get]
func (s *service) GetAppAWSMarketplaceListing(ctx *gin.Context) {
	appID := ctx.Param("app_id")
	reqCtx := ctx.Request.Context()
	mp, err := s.installsHelpers.LatestMarketplaceConfig(reqCtx, appID)
	if err != nil {
		mp, err = listings.LatestSellerConfig(reqCtx, s.db, appID)
	}
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "the app has no aws_marketplace config with a seller connection"})
		return
	}
	managed, err := listings.Get(reqCtx, s.db, appID)
	if err != nil {
		ctx.Error(err)
		return
	}
	latestCfg, err := listings.LatestSellerConfig(reqCtx, s.db, appID)
	if err != nil {
		latestCfg = mp
	}
	urls := listings.DeliveryURLs(awsmarketplace.PlaneDeliveryURLs(s.cfg.MarketplacePublicBaseURL()), mp)
	out := &AWSMarketplaceListing{
		AppConfigID:             mp.AppConfigID,
		SaaSProductID:           mp.SaaSProductID,
		ContainerProductID:      mp.ContainerProductID,
		DeliveryOptionID:        mp.DeliveryOptionID,
		SellerCloudConnectionID: mp.SellerCloudConnectionID,
		AutoPublishTemplates:    mp.AutoPublishTemplates,
		ExpectedFulfillmentURL:  urls.FulfillmentURL,
		ExpectedLaunchURL:       urls.LaunchURL,
		DeliveryOptions:         []AWSMarketplaceDeliveryOption{},
		Drift:                   []AWSMarketplaceDrift{},
		CheckedAt:               time.Now(),
		ManagedListing:          managed,
		ListingConfigured:       latestCfg.Listing != nil,
	}
	if out.SaaSProductID == "" && managed != nil {
		out.SaaSProductID = managed.SaaSProductID
	}

	var conn app.CloudConnection
	connErr := s.db.WithContext(reqCtx).
		Select("id", "platform", "preset", "status", "status_message").
		Where(app.CloudConnection{ID: mp.SellerCloudConnectionID, OrgID: mp.OrgID}).
		First(&conn).Error
	switch {
	case connErr == nil:
		out.SellerConnectionStatus, out.SellerConnectionMessage = string(conn.Status), conn.StatusMessage
	case !errors.Is(connErr, gorm.ErrRecordNotFound):
		ctx.Error(fmt.Errorf("unable to get seller cloud connection: %w", connErr))
		return
	}

	var latest app.AppAWSMarketplaceChangeSet
	err = s.db.WithContext(reqCtx).
		Where(app.AppAWSMarketplaceChangeSet{OrgID: mp.OrgID, AppID: mp.AppID}).
		Order("created_at DESC, id DESC").
		First(&latest).Error
	switch {
	case err == nil:
		out.LatestChangeSet = &latest
	case !errors.Is(err, gorm.ErrRecordNotFound):
		ctx.Error(fmt.Errorf("unable to get latest aws marketplace change set: %w", err))
		return
	}

	respondSellerUnusable := func(liveError string) {
		out.LiveError = liveError
		out.Status, out.StatusDescription = marketplaceListingStatus(out)
		if out.Status == AWSMarketplaceListingStatusUnknown {
			out.StatusDescription = "The seller connection could not be used to read the listing from AWS Marketplace."
		}
		ctx.JSON(http.StatusOK, out)
	}
	if msg := sellerConnectionProblem(connErr, &conn); msg != "" {
		respondSellerUnusable(msg)
		return
	}
	sellerCfg, err := s.installsHelpers.MarketplaceSellerAWSConfig(reqCtx, mp.OrgID, mp.SellerCloudConnectionID)
	if err != nil {
		if !isUpstreamError(err) {
			ctx.Error(err)
			return
		}
		respondSellerUnusable(cloudconnections.AssumeRoleErrorMessage(err))
		return
	}
	catalog := awsmarketplace.NewCatalog(sellerCfg)

	if out.LatestChangeSet != nil {
		changeSetCatalog, cerr := s.changeSetCatalog(reqCtx, out.LatestChangeSet, map[string]awsmarketplace.CatalogClient{mp.SellerCloudConnectionID: catalog})
		if cerr == nil {
			cerr = s.refreshMarketplaceChangeSet(reqCtx, changeSetCatalog, out.LatestChangeSet)
		}
		if cerr != nil {
			s.l.Warn("unable to refresh aws marketplace change set", zap.String("change_set_id", latest.ChangeSetID), zap.Error(cerr))
		}
	}
	if managed != nil {
		if serr := listings.SettleCreate(reqCtx, s.db, s.l, catalog, managed, marketplaceChangeSetRefreshInterval); serr != nil {
			s.l.Warn("unable to settle aws marketplace listing create", zap.String("app_id", appID), zap.Error(serr))
		}
		if serr := listings.SettleFinished(reqCtx, s.db, catalog, managed); serr != nil {
			s.l.Warn("unable to settle aws marketplace listing change sets", zap.String("app_id", appID), zap.Error(serr))
		}
		if out.LatestChangeSet != nil {
			if rerr := s.db.WithContext(reqCtx).Where(app.AppAWSMarketplaceChangeSet{ID: out.LatestChangeSet.ID}).First(out.LatestChangeSet).Error; rerr != nil {
				s.l.Warn("unable to reload aws marketplace change set", zap.String("change_set_id", out.LatestChangeSet.ChangeSetID), zap.Error(rerr))
			}
		}
		if out.SaaSProductID == "" {
			out.SaaSProductID = managed.SaaSProductID
		}
		if out.DeliveryOptionID == "" {
			out.DeliveryOptionID = managed.QuickLaunchDeliveryOptionID
		}
	}

	if pkg, perr := s.latestMarketplacePackage(reqCtx, sellerCfg, mp, out.SaaSProductID); perr != nil {
		s.l.Warn("unable to read latest aws marketplace package", zap.Error(perr))
	} else {
		out.LatestPackage = pkg
	}

	if out.SaaSProductID == "" {
		out.Status, out.StatusDescription = marketplaceListingStatus(out)
		ctx.JSON(http.StatusOK, out)
		return
	}
	entity, err := catalog.DescribeEntity(reqCtx, out.SaaSProductID)
	if err != nil {
		if !isUpstreamError(err) {
			ctx.Error(err)
			return
		}
		out.LiveError = marketplaceAWSErrorMessage(err)
	} else {
		applyMarketplaceEntity(out, entity, urls)
		if managed != nil && managed.SaaSProductID != "" && latestCfg.Listing != nil {
			out.Drift = append(out.Drift, s.managedListingDrift(reqCtx, catalog, managed, latestCfg.Listing, entity, urls)...)
		}
	}
	out.Status, out.StatusDescription = marketplaceListingStatus(out)
	ctx.JSON(http.StatusOK, out)
}

func sellerConnectionProblem(lookupErr error, conn *app.CloudConnection) string {
	switch {
	case lookupErr != nil:
		return "The seller cloud connection does not exist in this org."
	case conn.Preset != app.CloudConnectionPresetAWSMarketplaceSeller:
		return "The seller cloud connection is not an aws-marketplace-seller connection."
	case conn.Platform != app.CloudPlatformAWS || conn.Status != app.CloudConnectionStatusVerified:
		return "The seller cloud connection is not verified. Finish its setup, then try again."
	}
	return ""
}

func isUpstreamError(err error) bool {
	var apiErr smithy.APIError
	var opErr *smithy.OperationError
	return errors.As(err, &apiErr) || errors.As(err, &opErr) ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

func marketplaceAWSErrorMessage(err error) string {
	return strings.TrimPrefix(cloudconnections.VerificationErrorMessage(err), "Verification failed: ")
}

func (s *service) managedListingDrift(ctx context.Context, catalog awsmarketplace.CatalogClient, managed *app.AppAWSMarketplaceListing, desired *config.AWSMarketplaceListingConfig, product map[string]any, urls awsmarketplace.DeliveryURLs) []AWSMarketplaceDrift {
	var offer map[string]any
	if managed.OfferID != "" {
		var err error
		if offer, err = catalog.DescribeEntity(ctx, managed.OfferID); err != nil {
			s.l.Warn("unable to read aws marketplace offer", zap.String("offer_id", managed.OfferID), zap.Error(err))
		}
	}
	delivery, _ := awsmarketplace.ListingDeliveryChanges(managed.SaaSProductID, desired, product, urls)
	content, _ := awsmarketplace.ListingContentChanges(managed.SaaSProductID, managed.OfferID, desired, product, offer,
		awsmarketplace.AppliedListing{LogoURL: managed.AppliedLogoURL, EULA: managed.AppliedEULA, Allowlist: managed.AppliedAllowlist})
	var out []AWSMarketplaceDrift
	for _, d := range append(delivery, content...) {
		out = append(out, AWSMarketplaceDrift{DeliveryOptionID: d.DeliveryOptionID, Field: "listing." + d.Field, Expected: d.Expected, Live: d.Live})
	}
	return out
}

func (s *service) latestMarketplacePackage(ctx context.Context, sellerCfg aws.Config, mp *app.AppAWSMarketplaceConfig, productID string) (*AWSMarketplaceListingPackage, error) {
	if mp.PackageBucketName == "" {
		return nil, nil
	}
	latest, err := listings.ReadLatestPackage(ctx, listings.NewS3Bucket(sellerCfg, mp.PackageBucketName, listings.PackageBucketRegion(mp)))
	if err != nil || latest == nil {
		return nil, err
	}
	if err := listings.ResolveSubmission(ctx, s.db, mp.AppID, productID, latest); err != nil {
		return nil, err
	}
	return &AWSMarketplaceListingPackage{
		Hash:               latest.Hash,
		AppConfigID:        latest.AppConfigID,
		TemplateURL:        httpsURLOrEmpty(latest.TemplateURL),
		SubmittedHash:      latest.SubmittedHash,
		SubmittedProductID: latest.SubmittedProductID,
		ChangeSetID:        latest.ChangeSetID,
	}, nil
}

func httpsURLOrEmpty(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return raw
}

func applyMarketplaceEntity(out *AWSMarketplaceListing, entity map[string]any, urls awsmarketplace.DeliveryURLs) {
	if desc, ok := entity["Description"].(map[string]any); ok {
		out.ProductTitle, _ = desc["ProductTitle"].(string)
		out.Visibility, _ = desc["Visibility"].(string)
	}
	for _, opt := range awsmarketplace.SaaSDeliveryOptions(entity) {
		o := AWSMarketplaceDeliveryOption{
			ID:             opt.ID,
			Title:          opt.Title,
			Visibility:     opt.Visibility,
			QuickLaunch:    opt.TemplateURL != "",
			FulfillmentURL: opt.FulfillmentURL,
			LaunchURL:      opt.LaunchURL,
			TemplateURL:    opt.TemplateURL,
		}
		out.DeliveryOptions = append(out.DeliveryOptions, o)
		if o.FulfillmentURL != urls.FulfillmentURL {
			out.Drift = append(out.Drift, AWSMarketplaceDrift{DeliveryOptionID: o.ID, Field: "fulfillment_url", Expected: urls.FulfillmentURL, Live: o.FulfillmentURL})
		}
		if o.QuickLaunch && o.LaunchURL != urls.LaunchURL {
			out.Drift = append(out.Drift, AWSMarketplaceDrift{DeliveryOptionID: o.ID, Field: "launch_url", Expected: urls.LaunchURL, Live: o.LaunchURL})
		}
	}
}

func marketplaceListingStatus(l *AWSMarketplaceListing) (AWSMarketplaceListingStatus, string) {
	if cs := l.LatestChangeSet; cs != nil {
		switch {
		case !cs.Status.Terminal():
			return AWSMarketplaceListingStatusInProgress, fmt.Sprintf("AWS Marketplace is processing change set %s.", cs.ChangeSetID)
		case cs.FailureCode == listings.AutoPublishFailureCode:
			desc := "Automatic template publish failed before AWS Marketplace received it. The listing is unchanged."
			if cs.FailureDescription != "" {
				desc += " " + cs.FailureDescription
			}
			return AWSMarketplaceListingStatusFailed, desc
		case cs.Status == app.AWSMarketplaceChangeSetStatusFailed:
			return AWSMarketplaceListingStatusFailed, fmt.Sprintf("AWS Marketplace rejected change set %s. The listing is unchanged.", cs.ChangeSetID)
		}
	}
	if m := l.ManagedListing; m != nil && m.Status == app.AWSMarketplaceListingStatusFailed {
		if m.StatusDescription != "" {
			return AWSMarketplaceListingStatusFailed, m.StatusDescription
		}
		return AWSMarketplaceListingStatusFailed, "The last change to the AWS Marketplace listing failed."
	}
	if l.SaaSProductID == "" {
		return AWSMarketplaceListingStatusNotCreated, "No AWS Marketplace product exists for this app yet. Create it with nuon marketplace listing create."
	}
	if l.LiveError != "" {
		return AWSMarketplaceListingStatusUnknown, "The listing could not be read from AWS Marketplace."
	}
	switch l.Visibility {
	case "Public":
		return AWSMarketplaceListingStatusPublic, "The listing is public."
	case "Limited":
		return AWSMarketplaceListingStatusLimited, "The listing is visible only to allowlisted AWS accounts."
	case "Restricted":
		return AWSMarketplaceListingStatusRestricted, "The listing is closed to new buyers."
	}
	return AWSMarketplaceListingStatusUnknown, ""
}
