package service

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/orgregistry"
)

type CreateRunnerJobRegistryCredentialsResponse struct {
	Username      string `json:"username"`
	Password      string `json:"password"`
	ServerAddress string `json:"server_address"`
	Repository    string `json:"repository"`
}

// @ID CreateRunnerJobRegistryCredentials
// @Summary Create registry credentials for a runner job
// @Description.markdown create_runner_job_registry_credentials.md
// @Tags runners/runner
// @Produce json
// @Security APIKey
// @Security OrgID
// @Param runner_job_id path string true "runner job ID"
// @Success 200 {object} CreateRunnerJobRegistryCredentialsResponse
// @Failure 401 {object} stderr.ErrResponse
// @Failure 403 {object} stderr.ErrResponse
// @Failure 404 {object} stderr.ErrResponse
// @Failure 409 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/runner-jobs/{runner_job_id}/registry-credentials [POST]
func (s *service) CreateRunnerJobRegistryCredentials(ctx *gin.Context) {
	jobID := ctx.Param("runner_job_id")

	acct, err := cctx.AccountFromGinContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	if prefix, prefixErr := shortid.GetPrefix(acct.Subject); prefixErr != nil || prefix != "job" || acct.Subject != jobID {
		ctx.Error(stderr.ErrAuthorization{
			Err:         fmt.Errorf("token subject %s cannot mint registry credentials for job %s", acct.Subject, jobID),
			Description: "registry credentials require the job's own token",
		})
		return
	}
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	var job app.RunnerJob
	if err := s.db.WithContext(ctx.Request.Context()).
		Where(app.RunnerJob{ID: jobID, OrgID: org.ID}).
		First(&job).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			ctx.Error(stderr.ErrNotFound{Err: err, Description: "job not found"})
			return
		}
		ctx.Error(fmt.Errorf("unable to get runner job: %w", err))
		return
	}
	if !runnerJobAcceptsCredentials(job.Status) {
		ctx.Error(stderr.ErrConflict{
			Err:         fmt.Errorf("job %s is %s", job.ID, job.Status),
			Description: "job is not running",
		})
		return
	}

	cp, err := s.getOrgRunnerJobCompositePlan(ctx.Request.Context(), job.ID, org.ID)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get runner job plan: %w", err))
		return
	}
	cred, err := s.orgRegistry.MintForJob(ctx.Request.Context(), &job, cp)
	if err != nil {
		switch {
		case errors.Is(err, orgregistry.ErrNoManagedRegistry):
			ctx.Error(stderr.ErrNotFound{Err: err, Description: "job plan has no managed registry"})
		case errors.Is(err, orgregistry.ErrJobApp):
			ctx.Error(stderr.ErrNotFound{Err: err, Description: "job is not owned by an app"})
		case errors.Is(err, orgregistry.ErrRegistryMismatch):
			ctx.Error(stderr.ErrNotFound{Err: err, Description: "job plan registry does not match the app repository"})
		default:
			ctx.Error(stderr.ErrSystem{
				Err:         fmt.Errorf("mint registry credentials for job %s: %w", job.ID, err),
				Description: "unable to create registry credentials",
			})
		}
		return
	}

	s.l.Info("minted job registry credentials",
		zap.String("runner_job.id", job.ID),
		zap.String("runner_job.type", string(job.Type)),
		zap.String("app.id", cred.AppID),
		zap.Bool("push", cred.Push),
	)

	ctx.Header("Cache-Control", "no-store")
	ctx.Header("Pragma", "no-cache")
	ctx.JSON(http.StatusOK, CreateRunnerJobRegistryCredentialsResponse{
		Username:      cred.Username,
		Password:      cred.Password,
		ServerAddress: cred.ServerAddress,
		Repository:    cred.Repository,
	})
}

func runnerJobAcceptsCredentials(status app.RunnerJobStatus) bool {
	switch status {
	case app.RunnerJobStatusAvailable, app.RunnerJobStatusInProgress:
		return true
	default:
		return false
	}
}
