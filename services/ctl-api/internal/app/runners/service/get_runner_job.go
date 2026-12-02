package service

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// @ID						GetRunnerJob
// @Summary				get runner job
// @Description.markdown	get_runner_job.md
// @Param					runner_job_id	path	string	true	"runner job ID"
// @Tags					runners,runners/runner
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Deprecated    true
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	app.RunnerJob
// @Router					/v1/runner-jobs/{runner_job_id} [get]
func (s *service) GetRunnerJob(ctx *gin.Context) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	runnerJobID := ctx.Param("runner_job_id")

	runnerJob, err := s.getOrgRunnerJob(ctx, runnerJobID, orgID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get runner job: %w", err))
		return
	}

	ctx.JSON(http.StatusOK, runnerJob)
}

func (s *service) GetRunnerJobPublic(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	runnerJobID := ctx.Param("runner_job_id")

	runnerJob, err := s.getOrgRunnerJob(ctx, runnerJobID, org.ID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get runner job: %w", err))
		return
	}

	ctx.JSON(http.StatusOK, runnerJob)
}

func (s *service) getRunnerJob(ctx context.Context, runnerJobID string) (*app.RunnerJob, error) {
	runnerJob := app.RunnerJob{}
	res := s.db.WithContext(ctx).
		Preload("Executions", func(db *gorm.DB) *gorm.DB {
			return db.
				Order("runner_job_executions.created_at DESC").
				Order("runner_job_executions.id DESC").
				Limit(1)
		}).
		Preload("Executions.Result", func(db *gorm.DB) *gorm.DB {
			return db.Select("runner_job_execution_id", "composite_error")
		}).
		First(&runnerJob, "id = ?", runnerJobID)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to get runner job: %w", res.Error)
	}
	runnerJob.CompositeError = runnershelpers.ResolveJobCompositeError(&runnerJob)

	return &runnerJob, nil
}

func requireOrgID(orgID string) error {
	if orgID == "" {
		return fmt.Errorf("org id is required")
	}
	return nil
}

func (s *service) requireOrgRunnerJob(ctx context.Context, runnerJobID, orgID string) error {
	if err := requireOrgID(orgID); err != nil {
		return err
	}
	var job app.RunnerJob
	if err := s.db.WithContext(ctx).Select("id").
		Where(app.RunnerJob{ID: runnerJobID, OrgID: orgID}).
		First(&job).Error; err != nil {
		return fmt.Errorf("unable to get runner job: %w", err)
	}
	return nil
}

func (s *service) getOrgRunnerJob(ctx context.Context, runnerJobID string, orgID string) (*app.RunnerJob, error) {
	if err := requireOrgID(orgID); err != nil {
		return nil, err
	}
	runnerJob := app.RunnerJob{}
	res := s.db.WithContext(ctx).
		Preload("Executions", func(db *gorm.DB) *gorm.DB {
			return db.
				Order("runner_job_executions.created_at DESC").
				Order("runner_job_executions.id DESC").
				Limit(1)
		}).
		Preload("Executions.Result", func(db *gorm.DB) *gorm.DB {
			return db.Select("runner_job_execution_id", "composite_error")
		}).
		First(&runnerJob, "id = ? AND org_id = ?", runnerJobID, orgID)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to get runner job: %w", res.Error)
	}
	runnerJob.CompositeError = runnershelpers.ResolveJobCompositeError(&runnerJob)

	return &runnerJob, nil
}

// @ID						GetRunnerJobV2
// @Summary				get runner job
// @Description.markdown	get_runner_job.md
// @Param					runner_id	path	string	true	"runner ID"
// @Param					job_id	path	string	true	"job ID"
// @Tags					runners/runner
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	app.RunnerJob
// @Router					/v1/runners/{runner_id}/jobs/{job_id} [get]
func (s *service) GetRunnerJobV2(ctx *gin.Context) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	runnerID := ctx.Param("runner_id")
	if _, err := s.getOrgRunner(ctx, runnerID, orgID); err != nil {
		ctx.Error(fmt.Errorf("unable to get runner: %w", err))
		return
	}
	runnerJobID := ctx.Param("job_id")

	runnerJob, err := s.getOrgRunnerJob(ctx, runnerJobID, orgID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get runner job: %w", err))
		return
	}
	if runnerJob.RunnerID != runnerID {
		ctx.Error(stderr.ErrNotFound{
			Err:         fmt.Errorf("job %s not found for runner %s", runnerJobID, runnerID),
			Description: "job not found",
		})
		return
	}
	if err := requireAvailableRunnerJob(ctx, runnerJob); err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, runnerJob)
}

// requireAvailableRunnerJob enforces available-only for root runner tokens.
// The job's own token may fetch the job in any status (e.g. in-progress monitor).
func requireAvailableRunnerJob(ctx *gin.Context, job *app.RunnerJob) error {
	if job.Status == app.RunnerJobStatusAvailable {
		return nil
	}
	if acct, err := cctx.AccountFromGinContext(ctx); err == nil {
		if prefix, perr := shortid.GetPrefix(acct.Subject); perr == nil && prefix == "job" && acct.Subject == job.ID {
			return nil
		}
	}
	return stderr.ErrConflict{
		Err:         fmt.Errorf("job %s is %s", job.ID, job.Status),
		Description: "job is not available",
	}
}
