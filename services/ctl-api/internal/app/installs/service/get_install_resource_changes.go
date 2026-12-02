package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type InstallResourceChanges = syncstatus.InstallResourceChanges

// @ID GetInstallResourceChanges
// @Summary Get input and upstream output changes for a resource
// @Description Returns a page of masked old/new values from the latest background drift observation. Refreshing is true when evidence is not current; stale values are not returned.
// @Param install_id path string true "install ID"
// @Param resource_id path string true "install component, sandbox, or stack ID"
// @Param offset query int false "pagination offset" Default(0) Minimum(0)
// @Param limit query int false "page size" Default(20) Minimum(1) Maximum(100)
// @Tags installs
// @Accept json
// @Produce json
// @Security APIKey
// @Security OrgID
// @Failure 401 {object} stderr.ErrResponse
// @Failure 403 {object} stderr.ErrResponse
// @Failure 404 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Success 200 {object} service.InstallResourceChanges
// @Router /v1/installs/{install_id}/resources/{resource_id}/changes [get]
func (s *service) GetInstallResourceChanges(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	var install app.Install
	if err := s.db.WithContext(ctx).Where(app.Install{ID: ctx.Param("install_id"), OrgID: org.ID}).First(&install).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get install: %w", err))
		return
	}
	changes, err := s.syncStatus.ReadChanges(ctx, &install, ctx.Param("resource_id"),
		queryInt(ctx, "offset", 0, 0, 1_000_000), queryInt(ctx, "limit", 20, 1, 100))
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, changes)
}
