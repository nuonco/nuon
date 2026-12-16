package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"sort"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
)

const (
	marketplacePackageRoot      = "pkg/"
	marketplaceLatestPackageKey = "pkg/latest.json"
	marketplaceHashPrefixLen    = 16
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

type marketplaceLatestPackage struct {
	Hash               string `json:"hash"`
	AppConfigID        string `json:"app_config_id"`
	TemplateURL        string `json:"template_url"`
	SubmittedHash      string `json:"submitted_hash,omitempty"`
	SubmittedProductID string `json:"submitted_product_id,omitempty"`
	ChangeSetID        string `json:"change_set_id,omitempty"`
}

func (m *marketplaceLatestPackage) submittedTo(hash, productID string) bool {
	return m != nil && m.Hash == hash && m.SubmittedHash == hash && m.SubmittedProductID == productID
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
	region := mp.PackageBucketRegion
	if region == "" {
		region = awsmarketplace.Region
	}
	compile := func(prefix string) ([]marketplacePackageFile, error) {
		pkg := &cloudformation.MarketplacePackage{
			S3BucketName:      mp.PackageBucketName,
			S3BucketRegion:    region,
			S3KeyPrefix:       prefix,
			AgreementCheckURL: req.AgreementCheckURL,
		}
		root, nested, err := s.compileMarketplaceTemplate(ctx, cfg, pkg)
		if err != nil {
			return nil, stderr.ErrUser{Err: err, Description: err.Error()}
		}
		files, err := s.marketplacePackageFiles(ctx, root, nested)
		if err != nil {
			return nil, stderr.ErrUser{Err: err, Description: err.Error()}
		}
		return files, nil
	}

	files, err := compile(marketplacePackageRoot)
	if err != nil {
		return nil, err
	}
	hash := marketplacePackageHash(files, cfg.ID)
	prefix := marketplacePackageRoot + hash[:marketplaceHashPrefixLen] + "/"
	out := &AWSMarketplaceStagedPackage{
		Hash:         hash,
		Bucket:       mp.PackageBucketName,
		BucketRegion: region,
		KeyPrefix:    prefix,
		TemplateURL:  marketplaceObjectURL(mp.PackageBucketName, region, prefix+marketplaceRootTemplateKey),
	}

	sellerCfg, err := s.installsHelpers.MarketplaceSellerAWSConfig(ctx, cfg.OrgID, mp.SellerCloudConnectionID)
	if err != nil {
		return nil, err
	}
	bucketCfg := sellerCfg.Copy()
	bucketCfg.Region = region
	s3c := s3.NewFromConfig(bucketCfg)

	latest, err := readMarketplaceLatestPackage(ctx, s3c, mp.PackageBucketName)
	if err != nil {
		return nil, err
	}
	if latest != nil {
		out.PreviousHash = latest.Hash
	}

	marker := marketplaceLatestPackage{Hash: hash, AppConfigID: cfg.ID, TemplateURL: out.TemplateURL}
	if latest.submittedTo(hash, mp.SaaSProductID) {
		marker.SubmittedHash, marker.SubmittedProductID, marker.ChangeSetID = latest.SubmittedHash, latest.SubmittedProductID, latest.ChangeSetID
	}

	out.Changed = latest == nil || latest.Hash != hash
	if out.Changed || req.Force {
		files, err := compile(prefix)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if err := putMarketplaceObject(ctx, s3c, mp.PackageBucketName, prefix+f.key, f.data); err != nil {
				return nil, err
			}
		}
		if err := writeMarketplaceLatestPackage(ctx, s3c, mp.PackageBucketName, marker); err != nil {
			return nil, err
		}
	}

	urls := awsmarketplace.PlaneDeliveryURLs(s.cfg.PublicAPIURL)
	submit := req.Submit && (marker.SubmittedHash != hash || req.Force)
	var catalog awsmarketplace.CatalogClient
	var entity map[string]any
	var revision string
	if req.Submit {
		catalog = awsmarketplace.NewCatalog(sellerCfg)
		entity, revision, err = catalog.DescribeEntityRevision(ctx, mp.SaaSProductID)
		if err != nil {
			return nil, err
		}
		if revision, err = listings.RetryRevision(ctx, s.db, cfg.AppID, mp.SaaSProductID, revision); err != nil {
			return nil, err
		}
		match, err := awsmarketplace.QuickLaunchURLsMatch(entity, mp.DeliveryOptionID, urls)
		if err != nil {
			return nil, stderr.ErrUser{Err: err, Description: err.Error()}
		}
		submit = submit || !match
	}

	if submit {
		change, deliveryOptionID, err := awsmarketplace.QuickLaunchTemplateChange(mp.SaaSProductID, mp.DeliveryOptionID, out.TemplateURL, urls, entity)
		if err != nil {
			return nil, stderr.ErrUser{Err: err, Description: err.Error()}
		}
		id, err := catalog.StartChangeSet(ctx, "nuon-quick-launch-"+hash[:marketplaceHashPrefixLen], awsmarketplace.ChangeRequestToken("nuon-tpl-", revision, change), []awsmarketplace.Change{change})
		if err != nil {
			return nil, err
		}
		doneCtx := context.WithoutCancel(ctx)
		out.ChangeSetID = id
		out.DeliveryOptionID = deliveryOptionID
		s.recordMarketplaceChangeSet(doneCtx, &app.AppAWSMarketplaceChangeSet{
			OrgID:          cfg.OrgID,
			AppID:          cfg.AppID,
			AppConfigID:    cfg.ID,
			ChangeSetID:    id,
			Name:           "nuon-quick-launch-" + hash[:marketplaceHashPrefixLen],
			EntityID:       mp.SaaSProductID,
			Kind:           app.AWSMarketplaceChangeSetKindQuickLaunchTemplate,
			PackageHash:    hash,
			TemplateURL:    out.TemplateURL,
			FulfillmentURL: urls.FulfillmentURL,
			LaunchURL:      urls.LaunchURL,
		})
		marker.SubmittedHash, marker.SubmittedProductID, marker.ChangeSetID = hash, mp.SaaSProductID, id
		if err := writeMarketplaceLatestPackage(doneCtx, s3c, mp.PackageBucketName, marker); err != nil {
			return nil, err
		}
	} else if change, ok := awsmarketplace.FulfillmentURLChange(mp.SaaSProductID, entity, urls); req.Submit && ok {
		name := "nuon-fulfillment-" + hash[:marketplaceHashPrefixLen]
		id, err := catalog.StartChangeSet(ctx, name, awsmarketplace.ChangeRequestToken("nuon-ful-", revision, change), []awsmarketplace.Change{change})
		if err != nil {
			return nil, err
		}
		out.ChangeSetID = id
		s.recordMarketplaceChangeSet(context.WithoutCancel(ctx), &app.AppAWSMarketplaceChangeSet{
			OrgID:          cfg.OrgID,
			AppID:          cfg.AppID,
			AppConfigID:    cfg.ID,
			ChangeSetID:    id,
			Name:           name,
			EntityID:       mp.SaaSProductID,
			Kind:           app.AWSMarketplaceChangeSetKindFulfillmentURL,
			PackageHash:    hash,
			FulfillmentURL: urls.FulfillmentURL,
		})
	} else if marker.SubmittedHash == hash {
		out.ChangeSetID = marker.ChangeSetID
	}
	return out, nil
}

// marketplacePackageHash ignores the app config ID so a new config with the same
// stack hashes the same and does not trigger a new Marketplace submission.
func marketplacePackageHash(files []marketplacePackageFile, appConfigID string) string {
	sorted := append([]marketplacePackageFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].key < sorted[j].key })
	h := sha256.New()
	for _, f := range sorted {
		data := f.data
		if appConfigID != "" {
			data = bytes.ReplaceAll(data, []byte(appConfigID), []byte("__NUON_APP_CONFIG_ID__"))
		}
		fmt.Fprintf(h, "%s\x00%d\x00", f.key, len(data))
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func marketplaceObjectURL(bucket, region, key string) string {
	return fmt.Sprintf("https://%s.s3.%s.amazonaws.com/%s", bucket, region, key)
}

func readMarketplaceLatestPackage(ctx context.Context, s3c *s3.Client, bucket string) (*marketplaceLatestPackage, error) {
	obj, err := s3c.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(marketplaceLatestPackageKey)})
	if err != nil {
		var noKey *s3types.NoSuchKey
		if errors.As(err, &noKey) {
			return nil, nil
		}
		return nil, fmt.Errorf("unable to read %s from %s: %w", marketplaceLatestPackageKey, bucket, err)
	}
	defer obj.Body.Close()
	var latest marketplaceLatestPackage
	if err := json.NewDecoder(io.LimitReader(obj.Body, 64<<10)).Decode(&latest); err != nil {
		return nil, nil
	}
	return &latest, nil
}

func writeMarketplaceLatestPackage(ctx context.Context, s3c *s3.Client, bucket string, latest marketplaceLatestPackage) error {
	data, err := json.Marshal(latest)
	if err != nil {
		return err
	}
	return putMarketplaceObject(ctx, s3c, bucket, marketplaceLatestPackageKey, data)
}

func putMarketplaceObject(ctx context.Context, s3c *s3.Client, bucket, key string, data []byte) error {
	contentType := "application/x-yaml"
	if ext := path.Ext(key); ext == ".json" || ext == ".template" {
		contentType = "application/json"
	}
	if _, err := s3c.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(data),
		ContentType: aws.String(contentType),
	}); err != nil {
		return fmt.Errorf("unable to upload %s to %s: %w", key, bucket, err)
	}
	return nil
}

type CreateAWSMarketplaceContainerVersionRequest struct {
	Version      string   `json:"version"`
	Images       []string `json:"images"`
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
	s.recordMarketplaceChangeSet(context.WithoutCancel(reqCtx), &app.AppAWSMarketplaceChangeSet{
		OrgID:       mp.OrgID,
		AppID:       mp.AppID,
		AppConfigID: mp.AppConfigID,
		ChangeSetID: id,
		Name:        "nuon-container-" + req.Version,
		EntityID:    mp.ContainerProductID,
		Kind:        app.AWSMarketplaceChangeSetKindContainerVersion,
		Version:     req.Version,
	})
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
