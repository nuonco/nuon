package service

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// @ID						GetRunnerJobPlan
// @Summary				get runner job plan
// @Description.markdown	get_runner_job_plan.md
// @Param					runner_job_id	path	string	true	"runner job ID"
// @Tags					runners,runners/runner
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Deprecated
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	string
// @Router					/v1/runner-jobs/{runner_job_id}/plan [get]
func (s *service) GetRunnerJobPlan(ctx *gin.Context) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	runnerJobID := ctx.Param("runner_job_id")

	plan, err := s.getRunnerJobPlan(ctx, runnerJobID, orgID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get runner job: %w", err))
		return
	}

	ctx.String(http.StatusOK, plan)
}

func (s *service) GetRunnerJobPlanPublic(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	runnerJobID := ctx.Param("runner_job_id")

	plan, err := s.getOrgRunnerJobPlan(ctx, runnerJobID, org.ID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get runner job: %w", err))
		return
	}

	ctx.String(http.StatusOK, plan)
}

func (s *service) getRunnerJobPlan(ctx context.Context, runnerJobID, orgID string) (string, error) {
	if err := s.requireOrgRunnerJob(ctx, runnerJobID, orgID); err != nil {
		return "", err
	}

	var runnerPlan app.RunnerJobPlan
	res := s.db.WithContext(ctx).Where(app.RunnerJobPlan{
		RunnerJobID: runnerJobID,
	}).First(&runnerPlan)
	if res.Error != nil {
		return "", fmt.Errorf("unable to get job plan: %w", res.Error)
	}

	return runnerPlan.PlanJSON, nil
}

func (s *service) getOrgRunnerJobPlan(ctx context.Context, runnerJobID string, orgID string) (string, error) {
	if err := s.requireOrgRunnerJob(ctx, runnerJobID, orgID); err != nil {
		return "", err
	}

	var runnerPlan app.RunnerJobPlan
	res := s.db.WithContext(ctx).
		Where(app.RunnerJobPlan{RunnerJobID: runnerJobID}).
		First(&runnerPlan)
	if res.Error != nil {
		return "", fmt.Errorf("unable to get job plan: %w", res.Error)
	}

	plan, err := plantypes.RedactPlanJSON(runnerPlan.PlanJSON)
	if err != nil {
		return "", fmt.Errorf("unable to redact job plan: %w", err)
	}

	return plan, nil
}

// @ID						GetRunnerJobPlanV2
// @Summary				get runner job plan
// @Description.markdown	get_runner_job_plan.md
// @Param					runner_id	path	string	true	"runner ID"
// @Param					job_id	path	string	true	"runner job ID"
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
// @Success				200	{object}	string
// @Router					/v1/runners/{runner_id}/jobs/{job_id}/plan [get]
func (s *service) GetRunnerJobPlanV2(ctx *gin.Context) {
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

	plan, err := s.getRunnerJobPlan(ctx, runnerJobID, orgID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get runner job: %w", err))
		return
	}

	ctx.String(http.StatusOK, plan)
}
