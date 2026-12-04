package service

import (
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go.opentelemetry.io/otel/metric"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	temporalclient "github.com/nuonco/nuon/pkg/temporal/client"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	accountshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/accounts/helpers"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	installshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/features"
	flowclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/client"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
)

type Params struct {
	fx.In

	V               *validator.Validate
	DB              *gorm.DB `name:"psql"`
	MW              metrics.Writer
	L               *zap.Logger
	Cfg             *internal.Config
	VcsHelpers      *vcshelpers.Helpers
	Helpers         *appshelpers.Helpers
	InstallsHelpers *installshelpers.Helpers
	AccountsHelpers *accountshelpers.Helpers
	FeaturesClient  *features.Features
	QueueClient     *queueclient.Client
	FlowsClient     *flowclient.Client
	EndpointAudit   *api.EndpointAudit
	TemporalClient  temporalclient.Client
	BlobService     blobstore.Service
	MeterProvider   metric.MeterProvider `optional:"true"`
}

type service struct {
	api.RouteRegister
	v               *validator.Validate
	db              *gorm.DB
	mw              metrics.Writer
	l               *zap.Logger
	cfg             *internal.Config
	vcsHelpers      *vcshelpers.Helpers
	helpers         *appshelpers.Helpers
	installsHelpers *installshelpers.Helpers
	accountsHelpers *accountshelpers.Helpers
	featuresClient  *features.Features
	temporalClient  temporalclient.Client
	queueClient     *queueclient.Client
	flowsClient     *flowclient.Client
	blobSvc         blobstore.Service
	sourceFileSize  metric.Int64Histogram
}

var _ api.Service = (*service)(nil)

func (s *service) RegisterPublicRoutes(ge *gin.Engine) error {
	require.NativeRoute(ge, s.appCollection(permissions.AppBranchRead)).GET("/v1/branches", s.GetOrgBranches)

	// manage apps
	apps := ge.Group("/v1/apps")
	{
		require.NativeRoute(apps, require.Organization(permissions.AppCreate)).POST("", s.CreateApp)
		require.NativeRoute(apps, s.appCollection(permissions.AppInspect)).GET("", s.GetApps)
		appByID := apps.Group("/:app_id", require.AppInOrg(s.db))
		s.appRoute(appByID, permissions.AppUpdate).PATCH("", s.UpdateApp)
		s.appRoute(appByID, permissions.AppInspect).GET("", s.GetApp)
		s.appRoute(appByID, permissions.AppDelete).DELETE("", s.DeleteApp)
	}

	// app-specific routes
	app := ge.Group("/v1/apps/:app_id", require.AppInOrg(s.db))
	{
		// app configs
		s.appRoute(app, permissions.AppConfigRead).GET("/template-config", s.GetAppConfigTemplate)
		appConfig := app.Group("/config") // deprecated singular route
		{
			s.POST(s.appRoute(appConfig, permissions.AppConfigWrite), "", s.CreateAppConfig, api.APIContextTypePublic, true)
			s.GET(s.appRoute(appConfig, permissions.AppConfigRead), "/:app_config_id", s.GetAppConfig, api.APIContextTypePublic, true)
			s.PATCH(s.appRoute(appConfig, permissions.AppConfigWrite), "/:app_config_id", s.UpdateAppConfig, api.APIContextTypePublic, true)
			s.POST(s.appRoute(appConfig, permissions.AppConfigApply), "/:app_config_id/update-installs", s.UpdateAppConfigInstalls, api.APIContextTypePublic, true)
			s.GET(s.appRoute(appConfig, permissions.AppConfigRead), "/:app_config_id/graph", s.GetAppConfigGraph, api.APIContextTypePublic, true)
		}

		appConfigs := app.Group("/configs")
		{
			s.appRoute(appConfigs, permissions.AppConfigRead).GET("", s.GetAppConfigs)
			s.appRoute(appConfigs, permissions.AppConfigWrite).POST("", s.CreateAppConfigV2)
			s.appRoute(appConfigs, permissions.AppConfigWrite).PATCH("/:config_id", s.UpdateAppConfigV2)
			s.appRoute(appConfigs, permissions.AppConfigRead).GET("/:config_id", s.GetAppConfigV2)
			s.appRoute(appConfigs, permissions.AppConfigApply).POST("/:config_id/update-installs", s.UpdateAppConfigInstallsV2)
			s.appRoute(appConfigs, permissions.AppConfigRead).GET("/:config_id/graph", s.GetAppConfigGraphV2)
			s.appRoute(appConfigs, permissions.AppAutomationManage).POST("/:config_id/sync", s.SyncAppConfig)
			s.appRoute(appConfigs, permissions.AppAutomationManage).POST("/:config_id/build", s.BuildAppConfig)
			s.appRoute(appConfigs, permissions.AppConfigRead).GET("/:config_id/diff", s.GetAppConfigDiff)
			s.appRoute(appConfigs, permissions.AppConfigRead).GET("/:config_id/source-files/*path", s.GetAppConfigSourceFile)
			s.appRoute(appConfigs, permissions.AppConfigRead).GET("/:config_id/stack-template", s.GetAppStackTemplate)
		}

		// app sandbox builds
		sandboxBuilds := app.Group("/sandbox/builds")
		{
			s.appRoute(sandboxBuilds, permissions.AppBuildRead).GET("", s.GetAppSandboxBuilds)
			s.appRoute(sandboxBuilds, permissions.AppBuildCreate).POST("", s.CreateAppSandboxBuild)
			s.appRoute(sandboxBuilds, permissions.AppBuildRead).GET("/:build_id", s.GetAppSandboxBuild)
		}

		// app sandbox management
		sandboxConfig := app.Group("/sandbox-config")
		{
			s.POST(s.appRoute(sandboxConfig, permissions.AppConfigWrite), "", s.CreateAppSandboxConfigV2, api.APIContextTypePublic, true) // deprecated singular route
		}

		sandboxConfigs := app.Group("/sandbox-configs")
		{
			s.appRoute(sandboxConfigs, permissions.AppConfigRead).GET("", s.GetAppSandboxConfigs)
			s.appRoute(sandboxConfigs, permissions.AppConfigWrite).POST("", s.CreateAppSandboxConfigV2)
		}

		s.appRoute(app, permissions.AppInspect).GET("/labels", s.GetAppLabels)
		s.appRoute(app, permissions.AppInspect).GET("/allowed-hosts", s.GetAppAllowedHosts)

		// app secrets configs management
		secretsConfigs := app.Group("/secrets-configs")
		{
			s.appRoute(secretsConfigs, permissions.AppConfigWrite).POST("", s.CreateAppSecretsConfig)
			s.appRoute(secretsConfigs, permissions.AppConfigRead).GET("/:config_id", s.GetAppSecretsConfig)
		}

		// app kubernetes contexts management
		kubernetesContextsConfigs := app.Group("/kubernetes-contexts-configs")
		{
			s.appRoute(kubernetesContextsConfigs, permissions.AppConfigWrite).POST("", s.CreateAppKubernetesContextsConfig)
		}

		// app stack configs
		stackConfigs := app.Group("/stack-configs")
		{
			s.appRoute(stackConfigs, permissions.AppConfigWrite).POST("", s.CreateAppStackConfig)
			s.appRoute(stackConfigs, permissions.AppConfigRead).GET("/:config_id", s.GetAppSecretsConfig)
		}

		// app policies management
		policiesConfigs := app.Group("/policies-configs")
		{
			s.appRoute(policiesConfigs, permissions.AppConfigRead).GET("", s.GetAppPoliciesConfigs)
			s.appRoute(policiesConfigs, permissions.AppConfigWrite).POST("", s.CreateAppPoliciesConfig)
			s.appRoute(policiesConfigs, permissions.AppConfigRead).GET("/:config_id", s.GetAppPoliciesConfig)
		}

		// individual policy config lookup
		s.appRoute(app, permissions.AppConfigRead).GET("/policy-config/:policy_config_id", s.GetAppPolicyConfig)

		// app break glass
		breakGlassConfigs := app.Group("/break-glass-configs")
		{
			s.appRoute(breakGlassConfigs, permissions.AppConfigWrite).POST("", s.CreateAppBreakGlasssConfig)
			s.appRoute(breakGlassConfigs, permissions.AppConfigRead).GET("/:config_id", s.GetAppBreakGlassConfig)
		}

		// app permissions
		permissionsConfigs := app.Group("/permissions-configs")
		{
			s.appRoute(permissionsConfigs, permissions.AppConfigWrite).POST("", s.CreateAppPermissionsConfig)
			s.appRoute(permissionsConfigs, permissions.AppConfigRead).GET("/:config_id", s.GetAppPermissionsConfig)
		}

		operationRoleConfigs := app.Group("/operation-role-configs")
		{
			s.appRoute(operationRoleConfigs, permissions.AppConfigWrite).POST("", s.CreateAppOperationRoleConfig)
			s.appRoute(operationRoleConfigs, permissions.AppConfigRead).GET("/:operation_role_config_id", s.GetAppOperationRoleConfigs)
		}

		// app runner management
		runnerConfigs := app.Group("/runner-configs")
		{
			s.appRoute(runnerConfigs, permissions.AppConfigWrite).POST("", s.CreateAppRunnerConfig)
			s.appRoute(runnerConfigs, permissions.AppConfigRead).GET("", s.GetAppRunnerConfigs)
		}

		// app input management
		s.appRoute(app, permissions.AppConfigWrite).POST("/input-config", s.CreateAppInputsConfig)
		inputConfigs := app.Group("/input-configs")
		{
			s.appRoute(inputConfigs, permissions.AppConfigRead).GET("", s.GetAppInputConfigs)
			s.appRoute(inputConfigs, permissions.AppConfigRead).GET("/:input_config_id", s.GetAppInputConfig)
		}

		// app secrets management
		s.POST(s.appRoute(app, permissions.AppSecretsWrite), "/secret", s.CreateAppSecretV2, api.APIContextTypePublic, true) // deprecated singular route
		s.appRoute(app, permissions.AppSecretsWrite).POST("/secrets", s.CreateAppSecretV2)
		secret := app.Group("/secret")
		{
			s.DELETE(s.appRoute(secret, permissions.AppSecretsWrite), "/:secret_id", s.DeleteAppSecret, api.APIContextTypePublic, true) // deprecated singular route
		}

		secrets := app.Group("/secrets")
		{
			s.appRoute(secrets, permissions.AppSecretsRead).GET("", s.GetAppSecrets)
			s.appRoute(secrets, permissions.AppSecretsWrite).DELETE("/:secret_id", s.DeleteAppSecretV2)

		}

		// app branches
		branches := app.Group("/branches")
		{
			s.appRoute(branches, permissions.AppBranchWrite).POST("", s.CreateAppBranch)
			s.appRoute(branches, permissions.AppBranchRead).GET("", s.GetAppBranches)
			s.appRoute(branches, permissions.AppBranchRead).GET("/:app_branch_id", s.GetAppBranch)
			s.appRoute(branches, permissions.AppBranchWrite).PATCH("/:app_branch_id", s.UpdateAppBranch)
			s.appRoute(branches, permissions.AppBranchDelete).DELETE("/:app_branch_id", s.DeleteAppBranch)
			s.appRoute(branches, permissions.AppBranchRead).GET("/:app_branch_id/configs", s.GetAppBranchAppConfigs)
			s.appRoute(branches, permissions.AppAutomationManage).POST("/:app_branch_id/configs", s.CreateAppBranchConfig)
			s.appRoute(branches, permissions.AppAutomationManage).PATCH("/:app_branch_id/configs/:config_id", s.UpdateAppBranchConfig)
			s.appRoute(branches, permissions.AppBranchRead).GET("/:app_branch_id/latest-config", s.GetAppBranchLatestConfig)
			s.appRoute(branches, permissions.AppBranchRead).GET("/:app_branch_id/preview-sources", s.GetAppBranchPreviewSources)
			s.appRoute(branches, permissions.AppBranchRead).GET("/:app_branch_id/preview-install-candidates", s.GetAppBranchPreviewInstallCandidates)
			s.appRoute(branches, permissions.AppAutomationManage).POST("/:app_branch_id/runs", s.TriggerAppBranchRun)
			s.appRoute(branches, permissions.AppBranchRead).GET("/:app_branch_id/runs", s.GetAppBranchRuns)
			s.appRoute(branches, permissions.AppBranchRead).GET("/:app_branch_id/runs/:run_id", s.GetAppBranchRun)
			s.appRoute(branches, permissions.AppBranchRead).GET("/:app_branch_id/runs/:run_id/builds", s.GetAppBranchRunBuilds)
			s.appRoute(branches, permissions.AppBranchRead).GET("/:app_branch_id/runs/:run_id/comparison", s.GetAppBranchRunComparison)
			s.appRoute(branches, permissions.AppBranchRead).GET("/:app_branch_id/runs/:run_id/install-groups", s.GetAppBranchRunInstallGroups)
			s.appRoute(branches, permissions.AppBranchRead).GET("/:app_branch_id/runs/:run_id/install-group-runs", s.GetInstallGroupRuns)
			s.appRoute(branches, permissions.AppBranchRead).GET("/:app_branch_id/runs/:run_id/install-group-runs/:install_group_run_id", s.GetInstallGroupRun)
			s.appRoute(branches, permissions.AppAutomationManage).POST("/:app_branch_id/sync-install-configs", s.TriggerInstallConfigSync)
		}

		installSyncs := app.Group("/install-syncs")
		{
			s.appRoute(installSyncs, permissions.AppBranchRead).GET("", s.GetAppInstallSyncs)
			s.appRoute(installSyncs, permissions.AppAutomationManage).POST("", s.TriggerAppInstallSync)
			s.appRoute(installSyncs, permissions.AppBranchRead).GET("/:sync_id", s.GetAppInstallSync)
			s.appRoute(installSyncs, permissions.AppAutomationManage).POST("/:sync_id/approvals/:approval_id/response", s.RespondInstallCreationApproval)
		}

		installsConfigs := app.Group("/installs-configs")
		{
			s.appRoute(installsConfigs, permissions.AppConfigRead).GET("", s.GetAppInstallsConfig)
			s.appRoute(installsConfigs, permissions.AppAutomationManage).POST("", s.CreateAppInstallsConfig)
			s.appRoute(installsConfigs, permissions.AppAutomationManage).DELETE("/:config_id", s.DeleteAppInstallsConfig)
		}

		// TODO deprecate - latest config routes
		s.appRoute(app, permissions.AppConfigRead).GET("/latest-break-glass-config", s.GetLatestAppBreakGlassConfig)
		s.appRoute(app, permissions.AppConfigRead).GET("/runner-latest-config", s.GetAppRunnerLatestConfig)
		s.appRoute(app, permissions.AppConfigRead).GET("/input-latest-config", s.GetAppInputLatestConfig)
		s.appRoute(app, permissions.AppConfigRead).GET("/install-input-config", s.GetAppInstallInputConfig)
		s.appRoute(app, permissions.AppConfigRead).GET("/latest-policies-config", s.GetLatestAppPoliciesConfig)
		s.appRoute(app, permissions.AppConfigRead).GET("/latest-config", s.GetAppLatestConfig)
		s.appRoute(app, permissions.AppConfigRead).GET("/sandbox-latest-config", s.GetAppSandboxLatestConfig)
		s.appRoute(app, permissions.AppConfigRead).GET("/latest-secrets-config", s.GetLatestAppSecretsConfig)
		s.appRoute(app, permissions.AppConfigRead).GET("/latest-permissions-config", s.GetLatestAppPermissionsConfig)
	}

	return nil
}

func (s *service) RegisterInternalRoutes(api *gin.Engine) error {
	// apps
	apps := api.Group("/v1/apps")
	{
		apps.GET("", s.GetAllApps)
		apps.GET("/details", s.AdminListAppsDetails)

		// app admin routes
		app := apps.Group("/:app_id")
		{
			app.POST("/admin-reprovision", s.AdminReprovisionApp)
			app.POST("/admin-restart", s.RestartApp)
			app.POST("/admin-config-graph", s.AdminConfigGraph)
		}
	}

	// app branches
	appBranches := api.Group("/v1/app-branches")
	{
		appBranches.POST("/:app_branch_id/admin-trigger-run", s.AdminTriggerAppBranchRun)
	}

	return nil
}

func (s *service) RegisterRunnerRoutes(api *gin.Engine) error {
	require.NativeRoute(api, require.Point(permissions.ExecutionConfigRead, s.executionConfigTarget)).GET("/v1/apps/:app_id/config/:app_config_id", s.GetRunnerAppConfig)
	return nil
}

func (s *service) RegisterAuthRoutes(api *gin.Engine) error {
	return nil
}

func (s *service) RegisterAdminDashboardRoutes(api *gin.Engine) error {
	return nil
}

func New(params Params) *service {
	var sourceFileSize metric.Int64Histogram
	if params.MeterProvider != nil {
		sourceFileSize, _ = params.MeterProvider.Meter("github.com/nuonco/nuon/services/ctl-api/internal/app/apps/service").Int64Histogram(
			"nuon.apps.config_source_file.size",
			metric.WithUnit("By"),
			metric.WithDescription("Size of app config source archive files served."),
			metric.WithExplicitBucketBoundaries(0, 128, 512, 1024, 4096, 16384, 65536, 262144, 1048576, 4194304, 16777216, 67108864),
		)
	}
	return &service{
		RouteRegister: api.RouteRegister{
			EndpointAudit: params.EndpointAudit,
		},
		cfg:             params.Cfg,
		v:               params.V,
		db:              params.DB,
		mw:              params.MW,
		l:               params.L,
		vcsHelpers:      params.VcsHelpers,
		helpers:         params.Helpers,
		installsHelpers: params.InstallsHelpers,
		accountsHelpers: params.AccountsHelpers,
		featuresClient:  params.FeaturesClient,
		temporalClient:  params.TemporalClient,
		queueClient:     params.QueueClient,
		flowsClient:     params.FlowsClient,
		blobSvc:         params.BlobService,
		sourceFileSize:  sourceFileSize,
	}
}

func (s *service) RegisterSlackRoutes(api *gin.Engine) error {
	return nil
}
