package service

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	runnercontrolplane "github.com/nuonco/nuon/pkg/runner/controlplane"
	"github.com/nuonco/nuon/sdks/nuon-runner-go/models"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/orgregistry"
)

func (s *service) GetJob(ctx *gin.Context) {
	job, reqCtx, err := jobContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	out, err := s.activities.GetJob(reqCtx, job.ID)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, out)
}

func (s *service) GetJobPlanJSON(ctx *gin.Context) {
	job, reqCtx, err := jobContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	plan, err := s.activities.GetJobPlanJSON(reqCtx, job.ID)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, runnercontrolplane.PlanJSONResponse{PlanJSON: plan})
}

func (s *service) GetJobCompositePlan(ctx *gin.Context) {
	job, reqCtx, err := jobContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	plan, err := s.activities.GetJobCompositePlan(reqCtx, job.ID)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, plan)
}

func (s *service) CreateJobRegistryCredentials(ctx *gin.Context) {
	job, reqCtx, err := jobContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	cred, err := s.activities.CreateJobRegistryCredentials(reqCtx, job.ID)
	if err != nil {
		switch {
		case errors.Is(err, orgregistry.ErrNoManagedRegistry),
			errors.Is(err, orgregistry.ErrJobApp),
			errors.Is(err, orgregistry.ErrRegistryMismatch):
			ctx.Error(stderr.ErrNotFound{Err: err, Description: "job plan has no managed registry for its app"})
		default:
			ctx.Error(stderr.ErrSystem{Err: err, Description: "unable to create registry credentials"})
		}
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.Header("Pragma", "no-cache")
	ctx.JSON(http.StatusOK, cred)
}

func (s *service) UpdateJobExecution(ctx *gin.Context) {
	job, reqCtx, err := jobContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	var req models.ServiceUpdateRunnerJobExecutionRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "invalid request"})
		return
	}
	out, err := s.activities.UpdateJobExecution(reqCtx, job.ID, ctx.Param("execution_id"), &req)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, out)
}

func (s *service) CreateJobExecutionResult(ctx *gin.Context) {
	job, reqCtx, err := jobContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	var req models.ServiceCreateRunnerJobExecutionResultRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "invalid request"})
		return
	}
	out, err := s.activities.CreateJobExecutionResult(reqCtx, job.ID, ctx.Param("execution_id"), &req)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusCreated, out)
}

func (s *service) CreateJobExecutionOutputs(ctx *gin.Context) {
	job, reqCtx, err := jobContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	var req models.ServiceCreateRunnerJobExecutionOutputsRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "invalid request"})
		return
	}
	out, err := s.activities.CreateJobExecutionOutputs(reqCtx, job.ID, ctx.Param("execution_id"), &req)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusCreated, out)
}

func (s *service) WriteLogs(ctx *gin.Context) {
	job, reqCtx, err := jobContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	streamID, err := logStreamID(job)
	if err != nil {
		ctx.Error(err)
		return
	}
	var req runnercontrolplane.WriteLogsRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "invalid request"})
		return
	}
	for i := range req.Records {
		req.Records[i].RunnerID = runnercontrolplane.ControlPlaneRunnerID
		req.Records[i].RunnerGroupID = ""
		req.Records[i].RunnerJobID = job.ID
	}
	if err := s.activities.WriteControlPlaneLogs(reqCtx, streamID, req.Records); err != nil {
		ctx.Error(err)
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (s *service) WriteTraces(ctx *gin.Context) {
	job, reqCtx, err := jobContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	var req runnercontrolplane.WriteTracesRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: "invalid request"})
		return
	}
	for i := range req.Records {
		req.Records[i].RunnerID = runnercontrolplane.ControlPlaneRunnerID
		req.Records[i].RunnerGroupID = ""
		req.Records[i].RunnerJobID = job.ID
	}
	if err := s.activities.WriteControlPlaneTraces(reqCtx, runnercontrolplane.ControlPlaneRunnerID, req.Records); err != nil {
		ctx.Error(err)
		return
	}
	ctx.Status(http.StatusNoContent)
}
