package service

import (
	"context"
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/ownership"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (s *service) runnerRoute(router gin.IRouter, operation permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		query := s.db.WithContext(ctx.Request.Context()).Table("runners r").
			Select("r.id, r.org_id, o.app_id, o.install_id").
			Joins("LEFT JOIN (?) o ON o.id = r.id AND o.org_id = r.org_id", ownership.Owner(ctx.Request.Context(), s.db, orgID, "runners")).
			Where("r.org_id = ? AND r.deleted_at = 0", orgID)
		target, err := ownership.Target(query, permissions.KindRunner, ctx.Param("runner_id"))
		if err != nil {
			return permissions.Target{}, err
		}
		return target, s.runnerChildMatches(ctx, orgID, target.ID)
	}))
}

func (s *service) jobRoute(router gin.IRouter, operation permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		return ownership.Target(ownership.Records(ctx.Request.Context(), s.db, orgID, &app.RunnerJob{}), permissions.KindRunnerJob, ctx.Param("runner_job_id"))
	}))
}

func (s *service) jobResources(ctx *gin.Context) (*authz.Resources, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	return authz.NewResources(ownership.Records(ctx.Request.Context(), s.db, orgID, &app.RunnerJob{}), permissions.KindRunnerJob, orgID)
}

func (s *service) workspaceResources(ctx *gin.Context) (*authz.Resources, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	return authz.NewResources(ownership.Records(ctx.Request.Context(), s.db, orgID, &app.TerraformWorkspace{}), permissions.KindOperation, orgID)
}

func (s *service) workspaceRoute(router gin.IRouter, operation permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		id := ctx.Param("workspace_id")
		if id == "" {
			id = ctx.Query("workspace_id")
		}
		if id == "" {
			return permissions.Target{}, stderr.NewInvalidRequest(errors.New("workspace_id was not set"))
		}
		return ownership.Target(ownership.Records(ctx.Request.Context(), s.db, orgID, &app.TerraformWorkspace{}), permissions.KindOperation, id)
	}))
}

func (s *service) createWorkspaceRoute(router gin.IRouter) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(permissions.TerraformCreate, func(ctx *gin.Context) (permissions.Target, error) {
		var req CreateTerraformWorkspaceRequest
		if err := ctx.ShouldBindBodyWith(&req, binding.JSON); err != nil {
			return permissions.Target{}, stderr.NewInvalidRequest(err)
		}
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		query := ownership.Owner(ctx.Request.Context(), s.db, orgID, req.OwnerType).Where("e.deleted_at = 0")
		return ownership.Target(query, permissions.KindOperation, req.OwnerID)
	}))
}

func (s *service) logStreamTarget(ctx context.Context, orgID, id string) (permissions.Target, error) {
	target, err := ownership.Target(ownership.Records(ctx, s.db, orgID, &app.LogStream{}), permissions.KindLogStream, id)
	if err != nil {
		return permissions.Target{}, err
	}
	var jobs []app.RunnerJob
	if err := s.db.WithContext(ctx).Select("id").Where(&app.RunnerJob{OrgID: orgID, LogStreamID: &id}, "OrgID", "LogStreamID").Find(&jobs).Error; err != nil {
		return permissions.Target{}, err
	}
	for _, job := range jobs {
		target.RelatedJobs = append(target.RelatedJobs, permissions.Scope{Kind: permissions.KindRunnerJob, OrgID: orgID, ID: job.ID})
	}
	return target, nil
}

func (s *service) logRoute(router gin.IRouter) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(permissions.LogStreamRead, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		return s.logStreamTarget(ctx.Request.Context(), orgID, ctx.Param("log_stream_id"))
	}))
}
