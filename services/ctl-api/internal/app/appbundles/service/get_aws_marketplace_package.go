package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	publishactivities "github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles/signals/publish/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
)

const marketplaceRootTemplateKey = "template.json"

var marketplaceNestedNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type marketplaceNestedTemplate struct {
	logicalID    string
	key          string
	source       string
	contentsHash string
	custom       bool
	data         []byte
}

// @ID			GetAppConfigAWSMarketplacePackage
// @Summary		get the AWS Marketplace package for an app config
// @Description	Returns a zip with the root CloudFormation template and every nested template it loads. Upload the zip contents to the bucket and key prefix given here, then submit the root template to AWS Marketplace. Nested stacks load through the MPS3BucketName, MPS3BucketRegion and MPS3KeyPrefix parameters, which default to these values.
// @Tags			app-bundles
// @Produce		application/zip
// @Security		APIKey
// @Security		OrgID
// @Param			app_id				path	string	true	"app ID"
// @Param			config_id			path	string	true	"app config ID"
// @Param			s3_bucket_name		query	string	true	"bucket the nested templates are uploaded to"
// @Param			s3_bucket_region	query	string	true	"region of that bucket"
// @Param			s3_key_prefix		query	string	false	"key prefix of the nested templates, ending with /"
// @Param			agreement_check_url	query	string	false	"URL the deprovision hook calls to recheck the buyer's agreement"
// @Success		200	{file}	file
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/configs/{config_id}/aws-marketplace-package [get]
func (s *service) GetAppConfigAWSMarketplacePackage(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	cfg, err := s.appsHelpers.GetAppBundleAppConfig(ctx, org.ID, ctx.Param("app_id"), ctx.Param("config_id"))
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

	pkg := &cloudformation.MarketplacePackage{
		S3BucketName:      ctx.Query("s3_bucket_name"),
		S3BucketRegion:    ctx.Query("s3_bucket_region"),
		S3KeyPrefix:       ctx.Query("s3_key_prefix"),
		AgreementCheckURL: ctx.Query("agreement_check_url"),
	}
	root, nested, err := s.compileMarketplaceTemplate(ctx, cfg, pkg)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}

	archive, err := s.marketplacePackageArchive(ctx, root, nested)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}

	ctx.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-aws-marketplace.zip"`, cfg.ID))
	ctx.Data(http.StatusOK, "application/zip", archive)
}

func (s *service) marketplaceNestedTemplates(cfg *app.AppConfig) ([]marketplaceNestedTemplate, error) {
	nested := []marketplaceNestedTemplate{
		{logicalID: "VPC", key: nestedTemplateKey("vpc", cfg.StackConfig.VPCNestedTemplateURL), source: cfg.StackConfig.VPCNestedTemplateURL},
		{logicalID: "RunnerAutoScalingGroup", key: nestedTemplateKey("runner", cfg.StackConfig.RunnerNestedTemplateURL), source: cfg.StackConfig.RunnerNestedTemplateURL},
	}
	for _, stack := range cfg.StackConfig.CustomNestedStacks {
		if !marketplaceNestedNamePattern.MatchString(stack.Name) {
			return nil, fmt.Errorf("custom nested stack name %q cannot be used as a package key", stack.Name)
		}
		source := cloudformation.ResolveCustomNestedStackTemplateURL(s.cfg.AWSCloudFormationStackTemplateBaseURL, cfg.OrgID, cfg.AppID, stack)
		nested = append(nested, marketplaceNestedTemplate{
			logicalID:    cloudformation.SanitizeNestedStackLogicalID(stack.Name),
			key:          nestedTemplateKey("custom-"+stack.Name, source),
			source:       source,
			contentsHash: stack.ContentsHash,
			custom:       true,
		})
	}

	seen := make(map[string]string, len(nested))
	for _, n := range nested {
		if n.source == "" {
			return nil, fmt.Errorf("nested template %s has no URL", n.key)
		}
		if other, ok := seen[n.source]; ok {
			return nil, fmt.Errorf("nested templates %s and %s load the same URL", other, n.key)
		}
		seen[n.source] = n.key
	}
	return nested, nil
}

type marketplacePackageFile struct {
	key  string
	data []byte
}

func (s *service) marketplacePackageFiles(ctx context.Context, root []byte, nested []marketplaceNestedTemplate) ([]marketplacePackageFile, error) {
	files := []marketplacePackageFile{{key: marketplaceRootTemplateKey, data: root}}
	for _, n := range nested {
		if n.data == nil {
			return nil, fmt.Errorf("nested template %s was not checked when the template was compiled", n.key)
		}
		files = append(files, marketplacePackageFile{key: n.key, data: n.data})
	}
	return files, nil
}

func (s *service) fetchMarketplaceNestedTemplate(ctx context.Context, n marketplaceNestedTemplate) ([]byte, error) {
	data, err := publishactivities.FetchStackAsset(ctx, n.source, s.cfg.AWSCloudFormationStackTemplateBaseURL, publishactivities.MaxStackAssetBytes)
	if err != nil {
		return nil, fmt.Errorf("fetch nested template %s: %w", n.key, err)
	}
	if n.contentsHash != "" {
		if actual := fmt.Sprintf("%x", sha256.Sum256(data)); !strings.EqualFold(actual, n.contentsHash) {
			return nil, fmt.Errorf("nested template %s content hash mismatch: expected %s, got %s", n.key, n.contentsHash, actual)
		}
	}
	return data, nil
}

func (s *service) marketplacePackageArchive(ctx *gin.Context, root []byte, nested []marketplaceNestedTemplate) ([]byte, error) {
	files, err := s.marketplacePackageFiles(ctx, root, nested)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.key)
		if err != nil {
			return nil, fmt.Errorf("write %s: %w", f.key, err)
		}
		if _, err := w.Write(f.data); err != nil {
			return nil, fmt.Errorf("write %s: %w", f.key, err)
		}
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("close package: %w", err)
	}
	return buf.Bytes(), nil
}

func nestedTemplateKey(name, source string) string {
	ext := ".yaml"
	if u, err := url.Parse(source); err == nil {
		if e := path.Ext(u.Path); e == ".json" || e == ".yml" || e == ".template" {
			ext = e
		}
	}
	return name + ext
}
