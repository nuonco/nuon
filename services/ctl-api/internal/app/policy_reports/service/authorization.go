package service

import (
	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/ownership"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (s *service) reportTarget(ctx *gin.Context) (permissions.Target, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return permissions.Target{}, err
	}
	return ownership.Target(ownership.Records(ctx.Request.Context(), s.db, orgID, &app.PolicyReport{}), permissions.KindOperation, ctx.Param("report_id"))
}

func (s *service) reportResources(ctx *gin.Context) (*authz.Resources, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	return authz.NewResources(ownership.Records(ctx.Request.Context(), s.db, orgID, &app.PolicyReport{}), permissions.KindOperation, orgID)
}

func (s *service) analyticsTarget(ctx *gin.Context) (permissions.Target, error) {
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
}
