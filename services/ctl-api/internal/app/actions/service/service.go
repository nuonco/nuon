package service

import (
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go.uber.org/fx"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	accountshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/accounts/helpers"
	actionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/actions/helpers"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	comphelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/components/helpers"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	apiPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/audit"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
)

type Params struct {
	fx.In

	V               *validator.Validate
	DB              *gorm.DB `name:"psql"`
	CHDB            *gorm.DB `name:"ch"`
	Cfg             *internal.Config
	AccountsHelpers *accountshelpers.Helpers
	AcctClient      *account.Client
	VcsHelpers      *vcshelpers.Helpers
	CompHelpers     *comphelpers.Helpers
	Helpers         *actionshelpers.Helpers
	AppsHelpers     *appshelpers.Helpers
	InstallHelpers  *installhelpers.Helpers
	EndpointAudit   *apiPkg.EndpointAudit
	QueueClient     *queueclient.Client
	Audit           *audit.Emitter
}

type service struct {
	apiPkg.RouteRegister
	v               *validator.Validate
	db              *gorm.DB
	chDB            *gorm.DB
	cfg             *internal.Config
	accountsHelpers *accountshelpers.Helpers
	acctClient      *account.Client
	vcsHelpers      *vcshelpers.Helpers
	actionsHelpers  *actionshelpers.Helpers
	appsHelpers     *appshelpers.Helpers
	compHelpers     *comphelpers.Helpers
	installHelpers  *installhelpers.Helpers
	queueClient     *queueclient.Client
	audit           *audit.Emitter
}

var _ apiPkg.Service = (*service)(nil)

func (s *service) RegisterPublicRoutes(api *gin.Engine) error {
	// apps
	apps := api.Group("/v1/apps/:app_id", require.AppInOrg(s.db))
	{
		actions := apps.Group("/actions")
		{
			s.actionRoute(actions, permissions.ActionCreate).POST("", s.CreateAppAction)
			s.actionRoute(actions, permissions.ActionInspect).GET("", s.GetAppActions)
			s.actionRoute(actions, permissions.ActionInspect).GET("/label-keys", s.GetActionLabelKeys)
			s.actionRoute(actions, permissions.ActionInspect).GET("/:action_id", s.GetAppAction)
			s.actionRoute(actions, permissions.ActionUpdate).PATCH("/:action_id", s.UpdateAppAction)
			s.actionRoute(actions, permissions.ActionDelete).DELETE("/:action_id", s.DeleteAppAction)
			s.actionRoute(actions, permissions.ActionUpdate).POST("/:action_id/labels", s.AddAppActionLabels)
			s.actionRoute(actions, permissions.ActionUpdate).DELETE("/:action_id/labels", s.RemoveAppActionLabels)
			s.actionRoute(actions, permissions.ActionConfigCreate).POST("/:action_id/configs", s.CreateAppActionConfig)
			s.actionRoute(actions, permissions.ActionInspect).GET("/:action_id/configs", s.GetAppActionConfigs)
			s.actionRoute(actions, permissions.ActionInspect).GET("/:action_id/latest-config", s.GetAppActionLatestConfig)
			s.actionRoute(actions, permissions.ActionInspect).GET("/configs/:action_config_id", s.GetAppActionConfig)
		}
	}

	// installs
	installs := api.Group("/v1/installs/:install_id")
	{
		// install action runs
		actionRuns := installs.Group("/actions/runs")
		{
			s.installRoute(actionRuns, permissions.InstallExecute).POST("", s.CreateInstallActionRun)
			s.runHistoryRoute(actionRuns, permissions.InstallActionInspect).GET("", s.GetInstallActionRuns)
			s.runHistoryRoute(actionRuns, permissions.InstallActionInspect).GET("/:run_id", s.GetInstallActionRun)
			s.runHistoryRoute(actionRuns, permissions.ActionRunLogsDelete).DELETE("/:run_id/logs", s.DeleteInstallActionRunLogs)
			s.runHistoryRoute(actionRuns, permissions.InstallActionInspect).GET("/:run_id/steps/:step_id", s.GetInstallActionRunStep)
		}

		// install actions
		installActions := installs.Group("/actions")
		{
			s.installRoute(installActions, permissions.ActionAdhocExecute).POST("/adhoc-run", s.CreateAdHocAction)
			s.installRoute(installActions, permissions.InstallActionInspect).GET("", s.GetInstallActions)
			s.installRoute(installActions, permissions.InstallActionInspect).GET("/:action_id/recent-runs", s.GetInstallActionRecentRuns)
			s.installRoute(installActions, permissions.InstallActionInspect).GET("/latest-runs", s.GetInstallActionsLatestRuns)
			s.installRoute(installActions, permissions.InstallActionInspect).GET("/:action_id", s.GetInstallAction)
		}
	}

	// Deprecated routes
	// work with actions apps path
	deprecatedApps := api.Group("/v1/apps/:app_id", require.AppInOrg(s.db))
	{
		s.POST(s.actionRoute(deprecatedApps, permissions.ActionCreate), "/action-workflows", s.CreateAppActionWorkflow, apiPkg.APIContextTypePublic, true)
		s.GET(s.actionRoute(deprecatedApps, permissions.ActionInspect), "/action-workflows", s.GetAppActionWorkflows, apiPkg.APIContextTypePublic, true)
		s.GET(s.actionRoute(deprecatedApps, permissions.ActionInspect), "/action-workflows/:action_workflow_id", s.GetAppActionWorkflow, apiPkg.APIContextTypePublic, true)
	}

	// work with actions directly
	actionWorkflows := api.Group("/v1/action-workflows")
	{
		s.PATCH(s.actionRoute(actionWorkflows, permissions.ActionUpdate), "/:action_workflow_id", s.UpdateActionWorkflow, apiPkg.APIContextTypePublic, true)
		s.GET(s.actionRoute(actionWorkflows, permissions.ActionInspect), "/:action_workflow_id", s.GetActionWorkflow, apiPkg.APIContextTypePublic, true)
		s.DELETE(s.actionRoute(actionWorkflows, permissions.ActionDelete), "/:action_workflow_id", s.DeleteActionWorkflow, apiPkg.APIContextTypePublic, true)

		// config versions
		s.POST(s.actionRoute(actionWorkflows, permissions.ActionConfigCreate), "/:action_workflow_id/configs", s.CreateActionWorkflowConfig, apiPkg.APIContextTypePublic, true)
		s.GET(s.actionRoute(actionWorkflows, permissions.ActionInspect), "/:action_workflow_id/configs", s.GetActionWorkflowConfigs, apiPkg.APIContextTypePublic, true)
		s.GET(s.actionRoute(actionWorkflows, permissions.ActionInspect), "/:action_workflow_id/latest-config", s.GetActionWorkflowLatestConfig, apiPkg.APIContextTypePublic, true)
		s.GET(s.actionRoute(actionWorkflows, permissions.ActionInspect), "/configs/:action_workflow_config_id", s.GetActionWorkflowConfig, apiPkg.APIContextTypePublic, true)
	}

	// install runs (deprecated)
	deprecatedInstalls := api.Group("/v1/installs/:install_id")
	{
		actionWorkflowRuns := deprecatedInstalls.Group("/action-workflows/runs")
		{
			s.POST(s.installRoute(actionWorkflowRuns, permissions.InstallExecute), "", s.CreateInstallActionWorkflowRun, apiPkg.APIContextTypePublic, true)
			s.GET(s.runHistoryRoute(actionWorkflowRuns, permissions.InstallActionInspect), "", s.GetInstallActionWorkflowRuns, apiPkg.APIContextTypePublic, true)
			s.GET(s.runHistoryRoute(actionWorkflowRuns, permissions.InstallActionInspect), "/:run_id", s.GetInstallActionWorkflowRun, apiPkg.APIContextTypePublic, true)
			s.GET(s.runHistoryRoute(actionWorkflowRuns, permissions.InstallActionInspect), "/:run_id/steps/:step_id", s.GetInstallActionWorkflowRunStep, apiPkg.APIContextTypePublic, true)
		}

		// install action workflows (deprecated)
		installActionWorkflows := deprecatedInstalls.Group("/action-workflows")
		{
			s.GET(s.installRoute(installActionWorkflows, permissions.InstallActionInspect), "", s.GetInstallActionWorkflows, apiPkg.APIContextTypePublic, true)
			s.GET(s.installRoute(installActionWorkflows, permissions.InstallActionInspect), "/:action_workflow_id/recent-runs", s.GetInstallActionWorkflowRecentRuns, apiPkg.APIContextTypePublic, true)
			s.GET(s.installRoute(installActionWorkflows, permissions.InstallActionInspect), "/latest-runs", s.GetInstallActionWorkflowsLatestRuns, apiPkg.APIContextTypePublic, true)
			s.GET(s.installRoute(installActionWorkflows, permissions.InstallActionInspect), "/:action_workflow_id", s.GetInstallActionWorkflow, apiPkg.APIContextTypePublic, true)
		}
	}

	return nil
}

func (s *service) RegisterInternalRoutes(api *gin.Engine) error {
	api.POST("/v1/action-workflows/:action_workflow_id/admin-restart", s.RestartAction)

	return nil
}

func (s *service) RegisterRunnerRoutes(api *gin.Engine) error {
	actionWorkflows := require.NativeRoute(api, require.Point(permissions.ExecutionConfigRead, s.executionConfigTarget)).Group("/v1/action-workflows")
	{
		actionWorkflows.GET("/:action_workflow_id/latest-config", s.GetActionWorkflowLatestConfig)
		actionWorkflows.GET("/configs/:action_workflow_config_id", s.GetActionWorkflowConfig)
	}

	require.NativeRoute(api, require.Point(permissions.ActionRunReport, s.executionStepTarget)).PUT("/v1/installs/:install_id/action-workflow-runs/:workflow_run_id/steps/:step_id", s.UpdateInstallActionWorkflowRunStep)
	s.runHistoryRoute(api, permissions.InstallActionInspect).GET("/v1/installs/:install_id/action-workflows/runs/:run_id", s.GetInstallActionWorkflowRun)

	return nil
}

func (s *service) RegisterAuthRoutes(api *gin.Engine) error {
	return nil
}

func (s *service) RegisterAdminDashboardRoutes(api *gin.Engine) error {
	return nil
}

func New(params Params) *service {
	return &service{
		RouteRegister: apiPkg.RouteRegister{
			EndpointAudit: params.EndpointAudit,
		},
		cfg:             params.Cfg,
		v:               params.V,
		db:              params.DB,
		chDB:            params.CHDB,
		accountsHelpers: params.AccountsHelpers,
		acctClient:      params.AcctClient,
		vcsHelpers:      params.VcsHelpers,
		actionsHelpers:  params.Helpers,
		appsHelpers:     params.AppsHelpers,
		compHelpers:     params.CompHelpers,

		installHelpers: params.InstallHelpers,
		queueClient:    params.QueueClient,
		audit:          params.Audit,
	}
}

func (s *service) RegisterSlackRoutes(api *gin.Engine) error {
	return nil
}
