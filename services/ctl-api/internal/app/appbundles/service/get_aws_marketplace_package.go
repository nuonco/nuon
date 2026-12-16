package service

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles/marketplacepackage"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
)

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
	root, nested, err := s.marketplacePackager.Template(ctx, cfg, pkg)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}

	archive, err := marketplacePackageArchive(root, nested)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}

	ctx.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-aws-marketplace.zip"`, cfg.ID))
	ctx.Data(http.StatusOK, "application/zip", archive)
}

func marketplacePackageArchive(root []byte, nested []marketplacepackage.NestedTemplate) ([]byte, error) {
	files, err := marketplacepackage.Files(root, nested)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.Key)
		if err != nil {
			return nil, fmt.Errorf("write %s: %w", f.Key, err)
		}
		if _, err := w.Write(f.Data); err != nil {
			return nil, fmt.Errorf("write %s: %w", f.Key, err)
		}
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("close package: %w", err)
	}
	return buf.Bytes(), nil
}
