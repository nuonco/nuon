package service

import (
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/components/helpers"
	vcshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/helpers"
	apiPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/features"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/terraform"
)

type Params struct {
	fx.In

	V              *validator.Validate
	Cfg            *internal.Config
	DB             *gorm.DB `name:"psql"`
	MW             metrics.Writer
	L              *zap.Logger
	Helpers        *helpers.Helpers
	VcsHelpers     *vcshelpers.Helpers
	AppsHelpers    *appshelpers.Helpers
	TfClient       terraform.Client
	QueueClient    *queueclient.Client
	FeaturesClient *features.Features
	EndpointAudit  *apiPkg.EndpointAudit
}

type service struct {
	apiPkg.RouteRegister
	v              *validator.Validate
	l              *zap.Logger
	db             *gorm.DB
	mw             metrics.Writer
	cfg            *internal.Config
	helpers        *helpers.Helpers
	vcsHelpers     *vcshelpers.Helpers
	appsHelpers    *appshelpers.Helpers
	tfClient       terraform.Client
	queueClient    *queueclient.Client
	featuresClient *features.Features
}

var _ apiPkg.Service = (*service)(nil)

func (s *service) RegisterPublicRoutes(api *gin.Engine) error {
	// show all components for an org
	require.NativeRoute(api, s.collectionRule(permissions.ComponentInspect, false)).GET("/v1/components", s.GetOrgComponents)
	require.NativeRoute(api, s.collectionRule(permissions.ComponentBuildInspect, true)).GET("/v1/component-builds", s.ListOrgComponentBuilds)

	// components belong to an app
	apps := api.Group("/v1/apps/:app_id", require.AppInOrg(s.db))
	{
		components := apps.Group("/components")
		{
			require.NativeRoute(components, s.appComponentsParent(), s.collectionRule(permissions.ComponentInspect, false)).GET("", s.GetAppComponents)
			require.NativeRoute(components, s.appComponentsParent(), s.collectionRule(permissions.ComponentInspect, false)).GET("/label-keys", s.GetComponentLabelKeys)
			require.NativeRoute(components, s.appRule(permissions.ComponentCreate)).POST("", s.CreateComponent)
			require.NativeRoute(components, s.appRule(permissions.AppComponentsBuild)).POST("/build-all", s.BuildAllComponents)
		}

		// single component routes
		component := apps.Group("/component")
		{
			require.NativeRoute(component, s.componentRule(permissions.ComponentInspect)).GET("/:component_name_or_id", s.GetAppComponent)
		}

		// component-specific routes
		comp := apps.Group("/components/:component_id")
		{
			require.NativeRoute(comp, s.componentRule(permissions.ComponentUpdate)).PATCH("", s.UpdateAppComponent)
			require.NativeRoute(comp, s.componentRule(permissions.ComponentDelete)).DELETE("", s.DeleteAppComponent)
			require.NativeRoute(comp, s.componentRule(permissions.ComponentUpdate)).POST("/labels", s.AddAppComponentLabels)
			require.NativeRoute(comp, s.componentRule(permissions.ComponentUpdate)).DELETE("/labels", s.RemoveAppComponentLabels)

			// dependencies
			require.NativeRoute(comp, s.componentRule(permissions.ComponentInspect)).GET("/dependencies", s.GetAppComponentDependencies)
			require.NativeRoute(comp, s.componentRule(permissions.ComponentInspect)).GET("/dependents", s.GetAppComponentDependents)

			// builds
			builds := comp.Group("/builds")
			{
				require.NativeRoute(builds, s.componentRule(permissions.ComponentBuildCreate)).POST("", s.CreateAppComponentBuild)
				require.NativeRoute(builds, s.componentBuildsParent(), s.collectionRule(permissions.ComponentBuildInspect, true)).GET("/latest", s.GetAppComponentLatestBuild)
				require.NativeRoute(builds, s.buildRule(permissions.ComponentBuildInspect)).GET("/:build_id", s.GetAppComponentBuild)
				require.NativeRoute(builds, s.buildRule(permissions.ComponentBuildCancel)).POST("/:build_id/cancel", s.CancelAppComponentBuild)
				require.NativeRoute(builds, s.componentBuildsParent(), s.collectionRule(permissions.ComponentBuildInspect, true)).GET("", s.GetAppComponentBuilds)
			}

			// component configurations
			configs := comp.Group("/configs")
			{
				writes := require.NativeRoute(configs, s.componentRule(permissions.ComponentConfigWrite, permissions.ComponentBuildCreate))
				writes.POST("/terraform-module", s.CreateAppTerraformModuleComponentConfig)
				writes.POST("/helm", s.CreateAppHelmComponentConfig)
				writes.POST("/external-image", s.CreateAppExternalImageComponentConfig)
				writes.POST("/job", s.CreateAppJobComponentConfig)
				writes.POST("/kubernetes-manifest", s.CreateAppKubernetesManifestComponentConfig)
				writes.POST("/pulumi", s.CreateAppPulumiComponentConfig)
				reads := require.NativeRoute(configs, s.componentRule(permissions.ComponentConfigRead))
				reads.GET("", s.GetAppComponentConfigs)
				reads.GET("/:config_id", s.GetAppComponentConfig)
				reads.GET("/latest", s.GetAppComponentLatestConfig)
			}
		}
	}

	// deprecated routes
	deprecatedComponents := api.Group("/v1/components/:component_id", require.ComponentInOrg(s.db))
	{
		// crud ops for components
		s.GET(require.NativeRoute(deprecatedComponents, s.componentRule(permissions.ComponentInspect)), "", s.GetComponent, apiPkg.APIContextTypePublic, true)
		s.PATCH(require.NativeRoute(deprecatedComponents, s.componentRule(permissions.ComponentUpdate)), "", s.UpdateComponent, apiPkg.APIContextTypePublic, true)
		s.DELETE(require.NativeRoute(deprecatedComponents, s.componentRule(permissions.ComponentDelete)), "", s.DeleteComponent, apiPkg.APIContextTypePublic, true)

		// dependencies
		s.GET(require.NativeRoute(deprecatedComponents, s.componentRule(permissions.ComponentInspect)), "/dependencies", s.GetComponentDependencies, apiPkg.APIContextTypePublic, true)
		s.GET(require.NativeRoute(deprecatedComponents, s.componentRule(permissions.ComponentInspect)), "/dependents", s.GetComponentDependents, apiPkg.APIContextTypePublic, true)

		// component configurations
		deprecatedConfigs := deprecatedComponents.Group("/configs")
		{
			writes := require.NativeRoute(deprecatedConfigs, s.componentRule(permissions.ComponentConfigWrite, permissions.ComponentBuildCreate))
			s.POST(writes, "/terraform-module", s.CreateTerraformModuleComponentConfig, apiPkg.APIContextTypePublic, true)
			s.POST(writes, "/helm", s.CreateHelmComponentConfig, apiPkg.APIContextTypePublic, true)
			s.POST(writes, "/external-image", s.CreateExternalImageComponentConfig, apiPkg.APIContextTypePublic, true)
			s.POST(writes, "/job", s.CreateJobComponentConfig, apiPkg.APIContextTypePublic, true)
			s.POST(writes, "/kubernetes-manifest", s.CreateKubernetesManifestComponentConfig, apiPkg.APIContextTypePublic, true)
			s.POST(writes, "/pulumi", s.CreatePulumiComponentConfig, apiPkg.APIContextTypePublic, true)
			reads := require.NativeRoute(deprecatedConfigs, s.componentRule(permissions.ComponentConfigRead))
			s.GET(reads, "", s.GetComponentConfigs, apiPkg.APIContextTypePublic, true)
			s.GET(reads, "/:config_id", s.GetComponentConfig, apiPkg.APIContextTypePublic, true)
			s.GET(reads, "/latest", s.GetComponentLatestConfig, apiPkg.APIContextTypePublic, true)
		}

		// builds
		deprecatedBuilds := deprecatedComponents.Group("/builds")
		{
			s.POST(require.NativeRoute(deprecatedBuilds, s.componentRule(permissions.ComponentBuildCreate)), "", s.CreateComponentBuild, apiPkg.APIContextTypePublic, true)
			s.GET(require.NativeRoute(deprecatedBuilds, s.componentBuildsParent(), s.collectionRule(permissions.ComponentBuildInspect, true)), "/latest", s.GetComponentLatestBuild, apiPkg.APIContextTypePublic, true)
			s.GET(require.NativeRoute(deprecatedBuilds, s.buildRule(permissions.ComponentBuildInspect)), "/:build_id", s.GetComponentBuild, apiPkg.APIContextTypePublic, true)
		}
	}

	// other deprecated build routes
	s.GET(require.NativeRoute(api, s.collectionRule(permissions.ComponentBuildInspect, true)), "/v1/builds", s.GetComponentBuilds, apiPkg.APIContextTypePublic, true)
	s.GET(require.NativeRoute(api, s.buildRule(permissions.ComponentBuildInspect)), "/v1/components/builds/:build_id", s.GetBuild, apiPkg.APIContextTypePublic, true)

	return nil
}

func (s *service) RegisterInternalRoutes(api *gin.Engine) error {
	components := api.Group("/v1/components")
	{
		components.GET("", s.GetAllComponents)

		// component admin routes
		component := components.Group("/:component_id")
		{
			component.POST("/admin-restart", s.RestartComponent)
			component.POST("/admin-delete", s.AdminDeleteComponent)
		}
	}

	return nil
}

func (s *service) RegisterRunnerRoutes(api *gin.Engine) error {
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
		cfg:            params.Cfg,
		l:              params.L,
		v:              params.V,
		db:             params.DB,
		mw:             params.MW,
		helpers:        params.Helpers,
		vcsHelpers:     params.VcsHelpers,
		appsHelpers:    params.AppsHelpers,
		tfClient:       params.TfClient,
		queueClient:    params.QueueClient,
		featuresClient: params.FeaturesClient,
	}
}

func (s *service) RegisterSlackRoutes(api *gin.Engine) error {
	return nil
}
