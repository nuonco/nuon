package fxmodules

import (
	"github.com/gin-gonic/gin"
	"go.uber.org/fx"

	"github.com/nuonco/nuon/services/dashboard-ui/server/internal/handlers"
)

type Service interface {
	RegisterRoutes(*gin.Engine) error
}

func asService(f any) any {
	return fx.Annotate(
		f,
		fx.As(new(Service)),
		fx.ResultTags(`group:"services"`),
	)
}

var ServicesModule = fx.Module("services",
	fx.Provide(asService(handlers.NewHealthHandler)),
	fx.Provide(asService(handlers.NewRootHandler)),
	fx.Provide(asService(handlers.NewConnectHandler)),
	fx.Provide(asService(handlers.NewWorkflowsHandler)),
	fx.Provide(asService(handlers.NewLogStreamsHandler)),
	fx.Provide(asService(handlers.NewProxyHandler)),
	fx.Provide(asService(handlers.NewAPIProxyHandler)),
	fx.Provide(asService(handlers.NewRandomNamesHandler)),
	fx.Provide(asService(handlers.NewPostHogProxyHandler)),
	fx.Provide(asService(handlers.NewDeploysHandler)),
	fx.Provide(asService(handlers.NewSandboxRunsHandler)),
	fx.Provide(asService(handlers.NewActionRunsHandler)),
	fx.Provide(asService(handlers.NewBuildsHandler)),
	fx.Provide(asService(handlers.NewSandboxBuildsHandler)),
	fx.Provide(asService(handlers.NewOrgStatusHandler)),
	fx.Provide(asService(handlers.NewRecentUpdatesHandler)),
	fx.Provide(asService(handlers.NewBuildTimelineHandler)),
	fx.Provide(asService(handlers.NewDeployTimelineHandler)),
	fx.Provide(asService(handlers.NewSandboxBuildTimelineHandler)),
	fx.Provide(asService(handlers.NewAWSMarketplaceHandler)),
	fx.Provide(asService(handlers.NewSandboxRunTimelineHandler)),
	fx.Provide(asService(handlers.NewActionRunTimelineHandler)),
	fx.Provide(asService(handlers.NewWorkflowTimelineHandler)),
	fx.Provide(asService(handlers.NewAppBranchRunTimelineHandler)),
	fx.Provide(asService(handlers.NewDeploymentTimelineHandler)),
	fx.Provide(asService(handlers.NewMarketingConsentHandler)),
)
