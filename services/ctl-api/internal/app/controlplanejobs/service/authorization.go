package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/ownership"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

const jobContextKey = "control_plane_job"

func (s *service) jobRoute(router gin.IRouter, operation permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		job, err := s.controlPlaneJob(ctx.Request.Context(), orgID, ctx.Param("job_id"), ctx.Param("execution_id"))
		if err != nil {
			return permissions.Target{}, err
		}
		ctx.Set(jobContextKey, job)
		return ownership.OwnerTarget(ctx.Request.Context(), s.db, &app.RunnerJob{}, permissions.KindRunnerJob, orgID, job.ID, job.OwnerType, job.OwnerID)
	}))
}

func (s *service) controlPlaneJob(ctx context.Context, orgID, jobID, executionID string) (*app.RunnerJob, error) {
	var job app.RunnerJob
	if err := s.db.WithContext(ctx).
		Select("id", "org_id", "runner_id", "executor", "owner_type", "owner_id", "created_by_id", "log_stream_id").
		Where(app.RunnerJob{ID: jobID, OrgID: orgID, Executor: app.RunnerJobExecutorControlPlane}).
		Take(&job).Error; err != nil {
		return nil, err
	}
	if job.RunnerID != "" {
		return nil, gorm.ErrRecordNotFound
	}
	if executionID == "" {
		return &job, nil
	}
	var execution app.RunnerJobExecution
	if err := s.db.WithContext(ctx).Select("id").
		Where(app.RunnerJobExecution{ID: executionID, RunnerJobID: job.ID}).
		Take(&execution).Error; err != nil {
		return nil, err
	}
	return &job, nil
}

// jobContext returns the authorized job and a context scoped to its org and
// creator, as the worker sets before running the job in-process.
func jobContext(ctx *gin.Context) (*app.RunnerJob, context.Context, error) {
	value, ok := ctx.Get(jobContextKey)
	job, _ := value.(*app.RunnerJob)
	if !ok || job == nil {
		return nil, nil, stderr.ErrSystem{Err: errors.New("control-plane job not authorized"), Description: "unable to authorize request"}
	}
	reqCtx := cctx.SetOrgIDContext(ctx.Request.Context(), job.OrgID)
	reqCtx = cctx.SetAccountIDContext(reqCtx, job.CreatedByID)
	return job, reqCtx, nil
}

func logStreamID(job *app.RunnerJob) (string, error) {
	if job.LogStreamID == nil || *job.LogStreamID == "" {
		return "", stderr.ErrNotFound{Err: fmt.Errorf("job %s has no log stream", job.ID), Description: "job has no log stream"}
	}
	return *job.LogStreamID, nil
}
