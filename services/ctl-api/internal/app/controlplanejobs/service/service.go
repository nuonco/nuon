package service

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	runnercontrolplane "github.com/nuonco/nuon/pkg/runner/controlplane"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/controlplanejob"
)

type service struct {
	db         *gorm.DB
	activities *controlplanejob.Activities
}

var _ api.Service = (*service)(nil)

func New(params controlplanejob.ActivityParams) *service {
	return &service{
		db:         params.DB,
		activities: controlplanejob.NewActivities(params),
	}
}

func (s *service) RegisterRunnerRoutes(api *gin.Engine) error {
	s.jobRoute(api, permissions.RunnerJobInspect).GET(runnercontrolplane.RouteJob, s.GetJob)

	plans := s.jobRoute(api, permissions.RunnerJobPlanRead)
	plans.GET(runnercontrolplane.RouteCompositePlan, s.GetJobCompositePlan)
	plans.POST(runnercontrolplane.RouteRegistryCredentials, s.CreateJobRegistryCredentials)

	reports := s.jobRoute(api, permissions.RunnerJobReport)
	reports.PATCH(runnercontrolplane.RouteExecution, s.UpdateJobExecution)
	reports.POST(runnercontrolplane.RouteExecutionResult, s.CreateJobExecutionResult)
	reports.POST(runnercontrolplane.RouteExecutionOutputs, s.CreateJobExecutionOutputs)
	reports.POST(runnercontrolplane.RouteLogs, s.WriteLogs)
	reports.POST(runnercontrolplane.RouteTraces, s.WriteTraces)
	return nil
}

func (s *service) RegisterPublicRoutes(*gin.Engine) error         { return nil }
func (s *service) RegisterInternalRoutes(*gin.Engine) error       { return nil }
func (s *service) RegisterAuthRoutes(*gin.Engine) error           { return nil }
func (s *service) RegisterAdminDashboardRoutes(*gin.Engine) error { return nil }
func (s *service) RegisterSlackRoutes(*gin.Engine) error          { return nil }
