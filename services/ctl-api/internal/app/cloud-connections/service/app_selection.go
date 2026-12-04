package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

type AppCloudConnection struct {
	ID       string                    `json:"id"`
	Name     string                    `json:"name"`
	Platform app.CloudPlatform         `json:"platform" swaggertype:"string" enums:"aws,gcp,azure"`
	Preset   app.CloudConnectionPreset `json:"preset"`
	Status   app.CloudConnectionStatus `json:"status"`
	TargetID string                    `json:"target_id"`
}

func (s *service) appTarget(ctx *gin.Context) (permissions.Target, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return permissions.Target{}, err
	}
	a, err := applookup.ByRef(ctx.Request.Context(), s.db, orgID, ctx.Param("app_id"))
	if err != nil {
		return permissions.Target{}, err
	}
	return applookup.Target(a), nil
}

// @ID GetAppCloudConnections
// @Summary list cloud connections an app's installs can use
// @Description Lists verified AWS stacks and custom cloud connections that new AWS installs of this app can use.
// @Param app_id path string true "app ID"
// @Param offset query int false "offset of results to return" Default(0)
// @Param limit query int false "limit of results to return" Default(10)
// @Param page query int false "page number of results to return" Default(0)
// @Tags cloud-connections
// @Produce json
// @Security APIKey
// @Security OrgID
// @Failure 400 {object} stderr.ErrResponse
// @Failure 401 {object} stderr.ErrResponse
// @Failure 403 {object} stderr.ErrResponse
// @Failure 404 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Success 200 {array} AppCloudConnection
// @Router /v1/apps/{app_id}/cloud-connections [get]
func (s *service) ListAppCloudConnections(ctx *gin.Context) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	var connections []app.CloudConnection
	if err := s.db.WithContext(ctx).Scopes(scopes.WithOffsetPagination).
		Where(app.CloudConnection{OrgID: orgID, Platform: app.CloudPlatformAWS, Status: app.CloudConnectionStatusVerified}).
		Where("preset IN ?", []app.CloudConnectionPreset{app.CloudConnectionPresetStacks, app.CloudConnectionPresetCustom}).
		Order("created_at DESC, id DESC").Find(&connections).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to list cloud connections: %w", err))
		return
	}
	connections, err = db.HandlePaginatedResponse(ctx, connections)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to handle paginated response: %w", err))
		return
	}
	resp := make([]AppCloudConnection, len(connections))
	for i, c := range connections {
		resp[i] = AppCloudConnection{ID: c.ID, Name: c.Name, Platform: c.Platform, Preset: c.Preset, Status: c.Status, TargetID: c.TargetID}
	}
	ctx.JSON(http.StatusOK, resp)
}
