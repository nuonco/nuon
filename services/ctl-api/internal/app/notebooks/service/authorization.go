package service

import (
	"github.com/gin-gonic/gin"

	installlookup "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (s *service) installRoute(router gin.IRouter, operation permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		install, err := installlookup.ByRef(ctx.Request.Context(), s.db, orgID, ctx.Param("install_id"))
		if err != nil {
			return permissions.Target{}, err
		}
		for i := range ctx.Params {
			if ctx.Params[i].Key == "install_id" {
				ctx.Params[i].Value = install.ID
			}
		}
		return installlookup.Target(ctx.Request.Context(), s.db, install)
	}))
}
