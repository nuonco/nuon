package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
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
}

func (s *service) recordMarketplaceChangeSet(ctx context.Context, cs *app.AppAWSMarketplaceChangeSet) {
	if cs.Status == "" {
		cs.Status = app.AWSMarketplaceChangeSetStatusPreparing
	}
	if err := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(cs).Error; err != nil {
		s.l.Warn("unable to record aws marketplace change set",
			zap.String("change_set_id", cs.ChangeSetID),
			zap.String("app_id", cs.AppID),
			zap.Error(err))
	}
}

func (s *service) refreshMarketplaceChangeSet(ctx context.Context, catalog awsmarketplace.CatalogClient, cs *app.AppAWSMarketplaceChangeSet) error {
	if cs.Status.Terminal() || (cs.RefreshedAt != nil && time.Since(*cs.RefreshedAt) < marketplaceChangeSetRefreshInterval) {
		return nil
	}
	live, err := catalog.DescribeChangeSet(ctx, cs.ChangeSetID)
	if err != nil {
		return err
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
		updates.Findings, updates.ReportURL = s.marketplaceFindings(ctx, live.ErrorDetails)
	}
	if err := s.db.WithContext(ctx).Model(cs).Updates(updates).Error; err != nil {
		return fmt.Errorf("unable to update change set %s: %w", cs.ChangeSetID, err)
	}
	cs.Status, cs.FailureCode, cs.FailureDescription, cs.RefreshedAt, cs.FinishedAt = updates.Status, updates.FailureCode, updates.FailureDescription, updates.RefreshedAt, updates.FinishedAt
	if updates.Findings != nil {
		cs.Findings, cs.ReportURL = updates.Findings, updates.ReportURL
	}
	return nil
}

func (s *service) marketplaceFindings(ctx context.Context, details []awsmarketplace.ErrorDetail) (app.AWSMarketplaceFindings, string) {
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
			s.l.Warn("unable to fetch aws marketplace scan report", zap.String("url", u), zap.Error(err))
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
	s.refreshPendingChangeSets(ctx, sets)
	ctx.JSON(http.StatusOK, sets)
}

func (s *service) refreshPendingChangeSets(ctx *gin.Context, sets []app.AppAWSMarketplaceChangeSet) {
	var catalog awsmarketplace.CatalogClient
	for i := range sets {
		if sets[i].Status.Terminal() {
			continue
		}
		if catalog == nil {
			_, c, err := s.marketplaceCatalog(ctx)
			if err != nil {
				s.l.Warn("unable to refresh aws marketplace change sets", zap.Error(err))
				return
			}
			catalog = c
		}
		if err := s.refreshMarketplaceChangeSet(ctx, catalog, &sets[i]); err != nil {
			s.l.Warn("unable to refresh aws marketplace change set", zap.String("change_set_id", sets[i].ChangeSetID), zap.Error(err))
		}
	}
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
	mp, err := s.installsHelpers.LatestMarketplaceConfig(ctx, ctx.Param("app_id"))
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "the app has no aws_marketplace config with a seller connection"})
		return
	}
	urls := awsmarketplace.PlaneDeliveryURLs(s.cfg.PublicAPIURL)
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
	}

	var conn app.CloudConnection
	if err := s.db.WithContext(ctx).Select("id", "status", "status_message").First(&conn, "id = ? AND org_id = ?", mp.SellerCloudConnectionID, mp.OrgID).Error; err == nil {
		out.SellerConnectionStatus, out.SellerConnectionMessage = string(conn.Status), conn.StatusMessage
	}

	var latest app.AppAWSMarketplaceChangeSet
	err = s.db.WithContext(ctx).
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

	sellerCfg, err := s.installsHelpers.MarketplaceSellerAWSConfig(ctx, mp.OrgID, mp.SellerCloudConnectionID)
	if err != nil {
		out.LiveError = err.Error()
		out.Status, out.StatusDescription = marketplaceListingStatus(out)
		if out.Status == AWSMarketplaceListingStatusUnknown {
			out.StatusDescription = "The seller connection could not be used to read the listing from AWS Marketplace."
		}
		ctx.JSON(http.StatusOK, out)
		return
	}
	catalog := awsmarketplace.NewCatalog(sellerCfg)

	if out.LatestChangeSet != nil {
		if rerr := s.refreshMarketplaceChangeSet(ctx, catalog, out.LatestChangeSet); rerr != nil {
			s.l.Warn("unable to refresh aws marketplace change set", zap.String("change_set_id", latest.ChangeSetID), zap.Error(rerr))
		}
	}

	if pkg, perr := latestMarketplacePackage(ctx, sellerCfg, mp); perr != nil {
		s.l.Warn("unable to read latest aws marketplace package", zap.Error(perr))
	} else {
		out.LatestPackage = pkg
	}

	entity, err := catalog.DescribeEntity(ctx, mp.SaaSProductID)
	if err != nil {
		out.LiveError = err.Error()
	} else {
		applyMarketplaceEntity(out, entity, urls)
	}
	out.Status, out.StatusDescription = marketplaceListingStatus(out)
	ctx.JSON(http.StatusOK, out)
}

func latestMarketplacePackage(ctx context.Context, sellerCfg aws.Config, mp *app.AppAWSMarketplaceConfig) (*AWSMarketplaceListingPackage, error) {
	if mp.PackageBucketName == "" {
		return nil, nil
	}
	bucketCfg := sellerCfg.Copy()
	if mp.PackageBucketRegion != "" {
		bucketCfg.Region = mp.PackageBucketRegion
	} else {
		bucketCfg.Region = awsmarketplace.Region
	}
	latest, err := readMarketplaceLatestPackage(ctx, s3.NewFromConfig(bucketCfg), mp.PackageBucketName)
	if err != nil || latest == nil {
		return nil, err
	}
	return &AWSMarketplaceListingPackage{
		Hash:               latest.Hash,
		AppConfigID:        latest.AppConfigID,
		TemplateURL:        latest.TemplateURL,
		SubmittedHash:      latest.SubmittedHash,
		SubmittedProductID: latest.SubmittedProductID,
		ChangeSetID:        latest.ChangeSetID,
	}, nil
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
		case cs.Status == app.AWSMarketplaceChangeSetStatusFailed:
			return AWSMarketplaceListingStatusFailed, fmt.Sprintf("AWS Marketplace rejected change set %s. The listing is unchanged.", cs.ChangeSetID)
		}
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
