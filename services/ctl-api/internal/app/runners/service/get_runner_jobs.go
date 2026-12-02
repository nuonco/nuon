package service

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

// @ID						GetRunnerJobs
// @Summary				get runner jobs
// @Description.markdown	get_runner_jobs.md
// @Param					runner_id					path	string	true	"runner ID"
// @Param					group						query	string	false	"job group"						Default(any)
// @Param					status						query	string	false	"job status"					Default(available)
// @Param					offset						query	int		false	"offset of results to return"	Default(0)
// @Param					limit						query	int		false	"limit of results to return"	Default(10)
// @Param					page						query	int		false	"page number of results to return"	Default(0)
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
// @Success				200	{array}		app.RunnerJob
// @Router					/v1/runners/{runner_id}/jobs [get]
func (s *service) GetRunnerJobs(ctx *gin.Context) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	runnerID := ctx.Param("runner_id")

	groupStr := ctx.DefaultQuery("group", "any")
	grp := app.RunnerJobGroup(groupStr)

	limitStr := ctx.DefaultQuery("limit", "60")
	limit, err := strconv.Atoi(limitStr)
	if err != nil {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("invalid limit %s: %w", limitStr, err),
			Description: "invalid limit",
		})
		return
	}

	statusStr := ctx.DefaultQuery("status", string(app.RunnerJobStatusAvailable))
	status := app.RunnerJobStatus(statusStr)
	if status != app.RunnerJobStatusAvailable {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("unsupported status %q", statusStr),
			Description: "runner job list only supports status=available",
		})
		return
	}

	runnerJobs, err := s.getRunnerJobs(ctx, orgID, runnerID, status, grp, limit)
	if err != nil {
		ctx.Error(err)
		return
	}

	s.emitRunnerJobPickupAge(runnerJobs, pickupPathLegacy)

	ctx.JSON(http.StatusOK, runnerJobs)
}

func (s *service) getRunnerJobs(ctx *gin.Context, orgID, runnerID string, status app.RunnerJobStatus, grp app.RunnerJobGroup, limit int) ([]*app.RunnerJob, error) {
	if err := requireOrgID(orgID); err != nil {
		return nil, err
	}
	runnerJobs := []*app.RunnerJob{}

	where := app.RunnerJob{
		OrgID:    orgID,
		RunnerID: runnerID,
	}
	if status != app.RunnerJobStatusUnknown {
		where.Status = status
	}
	if grp != app.RunnerJobGroupAny {
		where.Group = grp
	}

	res := s.db.WithContext(ctx).
		Scopes(
			scopes.WithDisableViews,
			scopes.WithOffsetPagination,
		).
		Limit(limit).
		Where(where).
		Order("created_at desc").
		Find(&runnerJobs)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to get runner jobs: %w", res.Error)
	}

	runnerJobs, err := db.HandlePaginatedResponse(ctx, runnerJobs)
	if err != nil {
		return nil, fmt.Errorf("unable to handle paginated response: %w", err)
	}

	return runnerJobs, nil
}
