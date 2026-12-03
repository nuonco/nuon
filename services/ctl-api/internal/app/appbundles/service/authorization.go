package service

import (
	"github.com/gin-gonic/gin"

	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (s *service) bundleRoute(router gin.IRouter, operation permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		a, err := applookup.ByRef(ctx.Request.Context(), s.db, orgID, ctx.Param("app_id"))
		if err != nil {
			return permissions.Target{}, err
		}
		for i := range ctx.Params {
			if ctx.Params[i].Key == "app_id" {
				ctx.Params[i].Value = a.ID
			}
		}
		return applookup.Target(a), nil
	}))
}
