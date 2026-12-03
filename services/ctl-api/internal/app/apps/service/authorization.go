package service

import (
	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/ownership"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (s *service) appRoute(router gin.IRouter, operations ...permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.All(func(ctx *gin.Context) ([]authz.Requirement, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return nil, err
		}
		a, err := applookup.ByRef(ctx.Request.Context(), s.db, orgID, ctx.Param("app_id"))
		if err != nil {
			return nil, err
		}
		// Handlers receive the canonical ID, including those that accept app aliases.
		for i := range ctx.Params {
			if ctx.Params[i].Key == "app_id" {
				ctx.Params[i].Value = a.ID
			}
		}
		cctx.SetResolvedAppGinContext(ctx, a.ID, a)
		requirements := make([]authz.Requirement, 0, len(operations))
		for _, operation := range operations {
			requirements = append(requirements, authz.Requirement{Operation: operation, Target: applookup.Target(a)})
		}
		return requirements, nil
	}, operations...))
}

func (s *service) appCollection(operation permissions.OperationID) require.Rule {
	return require.Collection(operation, func(ctx *gin.Context) (*authz.Resources, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return nil, err
		}
		return applookup.Resources(ctx.Request.Context(), s.db, orgID)
	})
}

func (s *service) executionConfigTarget(ctx *gin.Context) (permissions.Target, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return permissions.Target{}, err
	}
	var config app.AppConfig
	if err := s.db.WithContext(ctx.Request.Context()).Select("id", "app_id").Where(app.AppConfig{
		ID: ctx.Param("app_config_id"), AppID: ctx.Param("app_id"), OrgID: orgID,
	}, "ID", "AppID", "OrgID").Take(&config).Error; err != nil {
		return permissions.Target{}, err
	}
	runner, _ := cctx.RunnerFromContext(ctx)
	return ownership.ExecutionConfigTarget(ctx.Request.Context(), s.db, orgID, config.AppID, config.ID, runner)
}
