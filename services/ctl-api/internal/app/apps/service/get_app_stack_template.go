package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
)

// @ID						GetAppStackTemplate
// @Summary				get the shared stack template rendered for an app config
// @Description			Returns the parametrized Install Stack template rendered for this app
// @Description			version (app config) during an App Branch run, or the reason it was
// @Description			skipped.
// @Param					app_id		path	string	true	"app ID"
// @Param					config_id	path	string	true	"app config ID"
// @Tags					apps
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	app.AppStackTemplate
// @Router					/v1/apps/{app_id}/configs/{config_id}/stack-template [get]
func (s *service) GetAppStackTemplate(ctx *gin.Context) {
	// require.AppInOrg on this route group is the org check, so lookups scope by app_id only.
	appID := ctx.Param("app_id")
	appConfigID := ctx.Param("config_id")

	var cfg app.AppConfig
	res := s.db.WithContext(ctx).
		Where(app.AppConfig{ID: appConfigID, AppID: appID}).
		First(&cfg)
	if res.Error != nil {
		ctx.Error(fmt.Errorf("unable to get app config: %w", res.Error))
		return
	}

	if !cfg.StackTemplateID.Valid || cfg.StackTemplateID.String == "" {
		ctx.Error(stderr.ErrNotFound{
			Err:         fmt.Errorf("app config has no stack template"),
			Description: "this app config has no stack template",
		})
		return
	}

	var template app.AppStackTemplate
	res = s.db.WithContext(ctx).
		Where(app.AppStackTemplate{ID: cfg.StackTemplateID.String, AppID: appID}).
		First(&template)
	if res.Error != nil {
		ctx.Error(fmt.Errorf("unable to get app stack template: %w", res.Error))
		return
	}

	if template.TemplateURL != "" {
		template.DownloadURL = template.TemplateURL
	}

	ctx.JSON(http.StatusOK, template)
}
