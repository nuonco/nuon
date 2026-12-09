package service

import (
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	runnercontrolplane "github.com/nuonco/nuon/pkg/runner/controlplane"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	cloudconnectionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/helpers"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/kafka"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/controlplanejob"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

type Params struct {
	fx.In

	V    *validator.Validate
	DB   *gorm.DB `name:"psql"`
	CHDB *gorm.DB `name:"ch"`
	Cfg  *internal.Config
	L    *zap.Logger
	MW   metrics.Writer

	BlobSvc                 blobstore.Service
	Kafka                   *kafka.Producer
	CloudConnectionsHelpers *cloudconnectionshelpers.Helpers
	VcsHelpers              *vcshelpers.Helpers
}

type service struct {
	db         *gorm.DB
	l          *zap.Logger
	activities *controlplanejob.Activities
}

var _ api.Service = (*service)(nil)

func New(params Params) *service {
	return &service{
		db: params.DB,
		l:  params.L,
		activities: controlplanejob.NewActivities(controlplanejob.ActivityParams{
			V:                       params.V,
			DB:                      params.DB,
			CHDB:                    params.CHDB,
			Cfg:                     params.Cfg,
			L:                       params.L,
			MW:                      params.MW,
			BlobSvc:                 params.BlobSvc,
			StatusActivities:        statusactivities.New(statusactivities.Params{DB: params.DB, MW: params.MW, L: params.L}),
			Kafka:                   params.Kafka,
			CloudConnectionsHelpers: params.CloudConnectionsHelpers,
			VcsHelpers:              params.VcsHelpers,
		}),
	}
}

func (s *service) RegisterRunnerRoutes(api *gin.Engine) error {
	s.jobRoute(api, permissions.RunnerJobInspect).GET(runnercontrolplane.RouteJob, s.GetJob)

	plans := s.jobRoute(api, permissions.RunnerJobPlanRead)
	plans.GET(runnercontrolplane.RoutePlan, s.GetJobPlanJSON)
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
