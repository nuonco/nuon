package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// @ID			GetAppConfigAWSMarketplaceTemplate
// @Summary		get the AWS Marketplace install stack template for an app config
// @Description	Renders one static CloudFormation template for every install of this app config. Install identity is read at deploy time from the Secrets Manager secret passed as NuonInstallSecretArn.
// @Tags			app-bundles
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id			path	string	true	"app ID"
// @Param			config_id		path	string	true	"app config ID"
// @Success		200	{object}	map[string]any
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/configs/{config_id}/aws-marketplace-template [get]
func (s *service) GetAppConfigAWSMarketplaceTemplate(ctx *gin.Context) {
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
			Description: "AWS Marketplace templates require an aws-cloudformation stack",
		})
		return
	}

	contents, _, err := s.marketplacePackager.Template(ctx, cfg, nil)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}

	ctx.Data(http.StatusOK, "application/json", contents)
}
