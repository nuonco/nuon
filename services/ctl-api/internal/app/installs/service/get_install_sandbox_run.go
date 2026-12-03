package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// @ID						GetInstallSandboxRunV2
// @Summary				get an install sandbox run
// @Description.markdown	get_install_sandbox_run.md
// @Param					install_id	path	string	true	"install ID"
// @Param					run_id	path	string	true	"run ID"
// @Tags					installs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	app.InstallSandboxRun
// @Router					/v1/installs/{install_id}/sandbox-runs/{run_id} [GET]
func (s *service) GetInstallSandboxRunV2(ctx *gin.Context) {
	s.GetInstallSandboxRun(ctx)
}

// @ID						GetInstallSandboxRun
// @Summary				get an install sandbox run
// @Description.markdown	get_install_sandbox_run.md
// @Param					run_id	path	string	true	"run ID"
// @Tags					installs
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
// @Success				200	{object}	app.InstallSandboxRun
// @Router					/v1/installs/sandbox-runs/{run_id} [GET]
func (s *service) GetInstallSandboxRun(ctx *gin.Context) {
	runID := ctx.Param("run_id")

	installSandboxRun, err := s.getInstallSandboxRun(ctx, runID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get install sandbox run: %w", err))
		return
	}

	ctx.JSON(http.StatusOK, installSandboxRun)
}

func (s *service) getInstallSandboxRun(ctx *gin.Context, runID string) (*app.InstallSandboxRun, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("unable to get org from context: %w", err)
	}

	var installSandboxRun app.InstallSandboxRun
	res := s.db.WithContext(ctx).
		Where(app.InstallSandboxRun{InstallID: ctx.Param("install_id")}).
		Preload("AppSandboxConfig").
		Preload("AppSandboxConfig").
		Preload("AppSandboxConfig.PublicGitVCSConfig").
		Preload("AppSandboxConfig.ConnectedGithubVCSConfig").
		Preload("ActionWorkflowRuns").
		Preload("AppSandboxConfig.ConnectedGithubVCSConfig.VCSConnection").
		Preload("RunnerJobs", func(db *gorm.DB) *gorm.DB {
			return db.Order("runner_jobs_view_v3.created_at DESC")
		}).
		Preload("RunnerJobs.Plan").
		Preload("RunnerJobs.InstallRoleUsage").
		Preload("LogStream").
		Where("id = ? AND org_id = ?", runID, orgID).
		First(&installSandboxRun)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to get install sandbox run: %w", res.Error)
	}
	for i := range installSandboxRun.RunnerJobs {
		if err := installSandboxRun.RunnerJobs[i].Plan.RedactCredentials(); err != nil {
			return nil, err
		}
	}
	if len(installSandboxRun.RunnerJobs) > 0 {
		compositeError, err := runnershelpers.GetLatestJobCompositeError(ctx, s.db, runnershelpers.GetLatestJobCompositeErrorRequest{
			OwnerID:   installSandboxRun.ID,
			OwnerType: "install_sandbox_runs",
		})
		if err != nil {
			s.l.Warn("unable to hydrate install sandbox run composite error",
				zap.String("sandbox_run_id", installSandboxRun.ID),
				zap.Error(err))
		} else {
			// Keep orchestration-owned errors, but derive runner-owned mirrors from
			// the latest job so retries can replace or clear stale values.
			runnerErrorMirrored := installSandboxRun.CompositeError != nil &&
				(installSandboxRun.CompositeError.SourceType == "install_sandbox_runs" || installSandboxRun.CompositeError.SourceType == "runner_jobs")
			if compositeError != nil || runnerErrorMirrored {
				installSandboxRun.CompositeError = compositeError
			}
		}
	}

	return &installSandboxRun, nil
}
