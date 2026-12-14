package service

import (
	"context"
	"errors"
	"slices"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/nuonco/nuon/pkg/shortid"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/ownership"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/runnerguard"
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
		target, err := ownership.Target(ownership.Records(ctx.Request.Context(), s.db, orgID, &app.TerraformWorkspace{}), permissions.KindOperation, id)
		if err != nil {
			return permissions.Target{}, err
		}
		installID, err := s.workloadInstallID(ctx, orgID)
		if err != nil || installID == "" {
			return target, err
		}
		var workspace app.TerraformWorkspace
		if err := s.db.WithContext(ctx.Request.Context()).Select("id", "owner_type").
			Where(app.TerraformWorkspace{ID: id, OrgID: orgID}, "ID", "OrgID").Take(&workspace).Error; err != nil {
			return permissions.Target{}, err
		}
		return target, workloadOwnerAllowed(installID, workspace.OwnerType, target)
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
		target, err := ownership.Target(query, permissions.KindOperation, req.OwnerID)
		if err != nil {
			return permissions.Target{}, err
		}
		installID, err := s.workloadInstallID(ctx, orgID)
		if err != nil || installID == "" {
			return target, err
		}
		return target, workloadOwnerAllowed(installID, req.OwnerType, target)
	}))
}

// workloadInstallID returns the install served by a runner or job identity's
// live runner, or "" for every other caller. Workloads whose runner serves no
// install get authz.ErrDenied.
func (s *service) workloadInstallID(ctx *gin.Context, orgID string) (string, error) {
	account, err := cctx.AccountFromGinContext(ctx)
	if err != nil {
		return "", err
	}
	prefix, prefixErr := shortid.GetPrefix(account.Subject)
	if account.AccountType != app.AccountTypeService || prefixErr != nil ||
		(prefix != runnerguard.RunnerPrefix && prefix != runnerguard.JobPrefix) {
		return "", nil
	}
	runnerID := account.Subject
	if prefix == runnerguard.JobPrefix {
		var job app.RunnerJob
		if err := s.db.WithContext(ctx.Request.Context()).Select("runner_id").
			Where(app.RunnerJob{ID: account.Subject, OrgID: orgID}, "ID", "OrgID").Take(&job).Error; err != nil {
			return "", err
		}
		runnerID = job.RunnerID
	}
	query := ownership.Owner(ctx.Request.Context(), s.db, orgID, "runners").Where("e.deleted_at = 0 AND g.deleted_at = 0")
	runner, err := ownership.Target(query, permissions.KindRunner, runnerID)
	if err != nil {
		return "", err
	}
	if runner.InstallID == "" {
		return "", authz.ErrDenied
	}
	return runner.InstallID, nil
}

// workloadOwnerAllowed limits workload identities to workspaces owned by
// install records of the install their runner serves.
func workloadOwnerAllowed(installID, ownerType string, target permissions.Target) error {
	if !slices.Contains(runnerguard.InstallOwnerTypes, ownerType) || target.InstallID != installID {
		return authz.ErrDenied
	}
	return nil
}

// logStreamOwnerTarget resolves a live stream's ancestry through its own owner
// type only, instead of the projection across every log-stream owner family.
func (s *service) logStreamOwnerTarget(ctx context.Context, orgID, id string) (permissions.Target, app.LogStream, error) {
	var stream app.LogStream
	if err := s.db.WithContext(ctx).Select("id", "org_id", "owner_id", "owner_type").
		Where(app.LogStream{ID: id, OrgID: orgID}, "ID", "OrgID").Take(&stream).Error; err != nil {
		return permissions.Target{}, app.LogStream{}, err
	}
	target, err := ownership.OwnerTarget(ctx, s.db, &app.LogStream{}, permissions.KindLogStream, orgID, stream.ID, stream.OwnerType, stream.OwnerID)
	return target, stream, err
}

func (s *service) logStreamTarget(ctx context.Context, orgID, id string) (permissions.Target, error) {
	target, _, err := s.logStreamOwnerTarget(ctx, orgID, id)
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
