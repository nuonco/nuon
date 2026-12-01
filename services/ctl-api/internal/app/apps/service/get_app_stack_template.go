package service

import (
	"net/http"

	"github.com/gin-gonic/gin"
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
// @Failure				501	{object}	stderr.ErrResponse
// @Success				200	{object}	app.AppStackTemplate
// @Router					/v1/apps/{app_id}/configs/{config_id}/stack-template [get]
func (s *service) GetAppStackTemplate(ctx *gin.Context) {
	ctx.JSON(http.StatusNotImplemented, gin.H{"error": "get app stack template is not implemented"})
}
