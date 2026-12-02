package service

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/runners/signals/processjob"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type UpdateRunnerJobExecutionRequest struct {
	Status            app.RunnerJobExecutionStatus `json:"status"`
	StatusDescription string                       `json:"status_description,omitempty"`
}

// @ID						UpdateRunnerJobExecution
// @Summary				update a runner job execution
// @Description.markdown	update_runner_job_execution.md
// @Param					req						body	UpdateRunnerJobExecutionRequest	true	"Input"
// @Param					runner_job_id			path	string							true	"runner job ID"
// @Param					runner_job_execution_id	path	string							true	"runner job execution ID"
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
// @Success				200	{object}	app.RunnerJobExecution
// @Router					/v1/runner-jobs/{runner_job_id}/executions/{runner_job_execution_id} [PATCH]
func (s *service) UpdateRunnerJobExecution(ctx *gin.Context) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	runnerJobID := ctx.Param("runner_job_id")
	runnerJobExecutionID := ctx.Param("runner_job_execution_id")

	var req UpdateRunnerJobExecutionRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}

	jobExecution, err := s.updateRunnerJobExecution(ctx, orgID, runnerJobID, runnerJobExecutionID, req)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to update runner job execution status: %w", err))
		return
	}
	helpers.AuditJobExecutionResult(ctx, s.db, s.mw, runnerJobExecutionID, req.Status, "runner_api")

	// On a terminal status, wake the process_job workflow so it finalizes
	// (stamps finished_at) on this request instead of on its next poll tick.
	// Intermediate transitions still drive the workflow via its poll loop.
	if !req.Status.IsRunning() {
		s.wakeProcessJobWorkflow(ctx, runnerJobID, processjob.TerminalSignalName(runnerJobID))
	}

	ctx.JSON(http.StatusOK, jobExecution)
}

func (s *service) updateRunnerJobExecution(ctx context.Context, orgID, runnerJobID, runnerJobExecutionID string, req UpdateRunnerJobExecutionRequest) (*app.RunnerJobExecution, error) {
	current, err := s.getRunnerJobExecution(ctx, orgID, runnerJobID, runnerJobExecutionID)
	if err != nil {
		return nil, fmt.Errorf("unable to load current job execution: %w", err)
	}

	updates := app.RunnerJobExecution{
		Status: req.Status,
	}

	if req.StatusDescription != "" {
		newComposite := app.NewCompositeStatus(ctx, app.Status(req.Status))
		newComposite.StatusHumanDescription = truncateStatusDescription(req.StatusDescription)
		newComposite.History = append([]app.CompositeStatus{current.StatusV2}, current.StatusV2.History...)
		if len(newComposite.History) > 0 {
			newComposite.History[0].History = nil
		}
		updates.StatusV2 = newComposite
	}

	jobExecution := app.RunnerJobExecution{}
	res := s.db.WithContext(ctx).
		Model(&jobExecution).
		Where(&app.RunnerJobExecution{
			RunnerJobID: current.RunnerJobID,
			ID:          current.ID,
		}).
		Updates(updates)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to update runner job execution status: %w", res.Error)
	}

	return &jobExecution, nil
}

// statusDescriptionMaxLen caps stored status descriptions so a long stack trace
// doesn't bloat the composite status jsonb column or Temporal history.
const statusDescriptionMaxLen = 2048

func truncateStatusDescription(s string) string {
	if len(s) <= statusDescriptionMaxLen {
		return s
	}
	return s[:statusDescriptionMaxLen] + "…(truncated)"
}
