package service

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// @ID                        GetRunnerJobExecution
// @Summary                   Get runner job execution
// @Description.markdown      get_runner_job_execution.md
// @Param                     runner_job_id            path    string  true    "Runner job ID"
// @Param                     runner_job_execution_id  path    string  true    "Runner job execution ID"
// @Tags                      runners/runner
// @Accept                    json
// @Produce                   json
// @Security                  APIKey
// @Security                  OrgID
// @Failure                   400 {object} stderr.ErrResponse
// @Failure                   401 {object} stderr.ErrResponse
// @Failure                   403 {object} stderr.ErrResponse
// @Failure                   404 {object} stderr.ErrResponse
// @Failure                   500 {object} stderr.ErrResponse
// @Success                   200 {object} app.RunnerJobExecution
// @Router                    /v1/runner-jobs/{runner_job_id}/executions/{runner_job_execution_id} [get]
func (s *service) GetRunnerJobExecution(ctx *gin.Context) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	runnerJobID := ctx.Param("runner_job_id")
	runnerJobExecutionID := ctx.Param("runner_job_execution_id")

	runnerJob, err := s.getRunnerJobExecution(ctx, orgID, runnerJobID, runnerJobExecutionID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get runner job execution: %w", err))
		return
	}

	ctx.JSON(http.StatusOK, runnerJob)
}

func (s *service) getRunnerJobExecution(ctx context.Context, orgID, runnerJobID, runnerJobExecutionID string) (*app.RunnerJobExecution, error) {
	runnerJobExecution := app.RunnerJobExecution{}
	res := s.db.WithContext(ctx).
		Preload("RunnerJob").
		Where(app.RunnerJobExecution{ID: runnerJobExecutionID}).
		Where("runner_job_id IN (?)", s.orgRunnerJobIDs(ctx, orgID, runnerJobID)).
		First(&runnerJobExecution)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to get runner job execution: %w", res.Error)
	}

	return &runnerJobExecution, nil
}

func (s *service) orgRunnerJobIDs(ctx context.Context, orgID, runnerJobID string) *gorm.DB {
	db := s.db.WithContext(ctx).Model(&app.RunnerJob{}).Select("id")
	if err := requireOrgID(orgID); err != nil {
		return db.Where("1 = 0")
	}
	return db.Where(app.RunnerJob{ID: runnerJobID, OrgID: orgID})
}
