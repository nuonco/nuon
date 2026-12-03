package service

import (
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go.uber.org/fx"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	runbookshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runbooks/helpers"
	apiPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
)

type Params struct {
	fx.In

	V              *validator.Validate
	DB             *gorm.DB `name:"psql"`
	Cfg            *internal.Config
	Helpers        *runbookshelpers.Helpers
	AppsHelpers    *appshelpers.Helpers
	InstallHelpers *installhelpers.Helpers
	EndpointAudit  *apiPkg.EndpointAudit
	QueueClient    *queueclient.Client
}

type service struct {
	apiPkg.RouteRegister
	v              *validator.Validate
	db             *gorm.DB
	cfg            *internal.Config
	helpers        *runbookshelpers.Helpers
	appsHelpers    *appshelpers.Helpers
	installHelpers *installhelpers.Helpers
	queueClient    *queueclient.Client
}

var _ apiPkg.Service = (*service)(nil)

func New(params Params) *service {
	return &service{
		RouteRegister: apiPkg.RouteRegister{
			EndpointAudit: params.EndpointAudit,
		},
		v:              params.V,
		db:             params.DB,
		cfg:            params.Cfg,
		helpers:        params.Helpers,
		appsHelpers:    params.AppsHelpers,
		installHelpers: params.InstallHelpers,
		queueClient:    params.QueueClient,
	}
}

func (s *service) RegisterAuthRoutes(api *gin.Engine) error { return nil }

func (s *service) RegisterPublicRoutes(api *gin.Engine) error {
	apps := api.Group("/v1/apps/:app_id", require.AppInOrg(s.db))
	{
		runbooks := apps.Group("/runbooks")
		{
			s.appRoute(runbooks, permissions.RunbookCreate).POST("", s.CreateRunbook)
			s.appRoute(runbooks, permissions.RunbookInspect).GET("", s.GetRunbooks)
			s.appRoute(runbooks, permissions.RunbookInspect).GET("/:runbook_id", s.GetRunbook)
			s.appRoute(runbooks, permissions.RunbookUpdate).PATCH("/:runbook_id", s.UpdateRunbook)
			s.appRoute(runbooks, permissions.RunbookDelete).DELETE("/:runbook_id", s.DeleteRunbook)
			s.appRoute(runbooks, permissions.RunbookConfigCreate).POST("/:runbook_id/configs", s.CreateRunbookConfig)
			s.appRoute(runbooks, permissions.RunbookInspect).GET("/:runbook_id/configs", s.GetRunbookConfigs)
		}
	}

	installs := api.Group("/v1/installs/:install_id")
	{
		installRunbooks := installs.Group("/runbooks")
		{
			s.installRoute(installRunbooks, permissions.InstallRunbookInspect).GET("", s.GetInstallRunbooks)
			s.installRoute(installRunbooks, permissions.InstallRunbookInspect).GET("/:runbook_id", s.GetInstallRunbook)
			s.installRoute(installRunbooks, permissions.InstallExecute).POST("/:runbook_id/runs", s.CreateRunbookRun)
		}

		runbookRuns := installs.Group("/runbook-runs")
		{
			s.runHistoryRoute(runbookRuns).GET("", s.GetInstallRunbookRuns)
			s.runHistoryRoute(runbookRuns).GET("/:run_id", s.GetInstallRunbookRun)
		}
	}

	return nil
}
func (s *service) RegisterInternalRoutes(api *gin.Engine) error       { return nil }
func (s *service) RegisterRunnerRoutes(api *gin.Engine) error         { return nil }
func (s *service) RegisterAdminDashboardRoutes(api *gin.Engine) error { return nil }
func (s *service) RegisterSlackRoutes(api *gin.Engine) error          { return nil }
