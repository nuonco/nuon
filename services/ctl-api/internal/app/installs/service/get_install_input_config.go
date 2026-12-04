package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
)

// @ID						GetInstallInputConfig
// @Summary				get the input schema of an install's app config
// @Description			Returns the input groups and inputs declared by the app config the install is pinned to. Requires permission to read the install's configuration, not to read the app.
// @Param					install_id	path	string	true	"install ID"
// @Tags					installs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	app.AppInputConfig
// @Router					/v1/installs/{install_id}/input-config [get]
func (s *service) GetInstallInputConfig(ctx *gin.Context) {
	var install app.Install
	if err := s.db.WithContext(ctx).Where(app.Install{ID: ctx.Param("install_id")}).First(&install).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get install: %w", err))
		return
	}
	var cfg app.AppConfig
	if err := s.db.WithContext(ctx).Scopes(appshelpers.PreloadAppConfigInputConfig).
		Where(app.AppConfig{ID: install.AppConfigID, AppID: install.AppID, OrgID: install.OrgID}).
		First(&cfg).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get install app config: %w", err))
		return
	}
	ctx.JSON(http.StatusOK, cfg.InputConfig)
}
