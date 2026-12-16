package service

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/fx"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	cloudconnections "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections"
	cloudconnectionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/helpers"
	apiPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/features"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/oidcissuer"
)

type Params struct {
	fx.In

	DB             *gorm.DB `name:"psql"`
	Cfg            *internal.Config
	EndpointAudit  *apiPkg.EndpointAudit
	Helpers        *cloudconnectionshelpers.Helpers
	FeaturesClient *features.Features
}

type service struct {
	apiPkg.RouteRegister
	db                  *gorm.DB
	featuresClient      *features.Features
	issuer              *oidcissuer.Issuer
	federatedIssuer     *oidcissuer.Issuer
	marketplaceURL      string
	jwks                oidcissuer.JWKS
	helpers             *cloudconnectionshelpers.Helpers
	enqueueVerification func(context.Context, *app.CloudConnection) error
	now                 func() time.Time
}

var _ apiPkg.Service = (*service)(nil)

func New(params Params) (*service, error) {
	issuer, jwks, err := cloudconnections.IssuerFromConfig(params.Cfg)
	if err != nil {
		return nil, err
	}
	federatedIssuer, err := cloudconnections.FederatedIssuerFromConfig(params.Cfg)
	if err != nil {
		return nil, err
	}
	return &service{
		RouteRegister:       apiPkg.RouteRegister{EndpointAudit: params.EndpointAudit},
		db:                  params.DB,
		featuresClient:      params.FeaturesClient,
		issuer:              issuer,
		federatedIssuer:     federatedIssuer,
		marketplaceURL:      params.Cfg.MarketplacePublicBaseURL(),
		jwks:                jwks,
		helpers:             params.Helpers,
		enqueueVerification: params.Helpers.EnqueueVerification,
		now:                 time.Now,
	}, nil
}

func (s *service) RegisterPublicRoutes(api *gin.Engine) error {
	routes := api.Group("/v1/cloud-connections")
	require.NativeRoute(routes, require.Organization(permissions.CloudConnectionRead)).GET("", s.List)
	require.NativeRoute(routes, require.Organization(permissions.CloudConnectionCreate)).POST("", s.Create)
	require.NativeRoute(routes, require.Organization(permissions.CloudConnectionRead)).GET("/:connection_id", s.Get)
	require.NativeRoute(routes, require.Organization(permissions.CloudConnectionDelete)).DELETE("/:connection_id", s.Delete)
	require.NativeRoute(routes, require.Organization(permissions.CloudConnectionVerify)).POST("/:connection_id/verify", s.Verify)
	require.NativeRoute(routes, require.Organization(permissions.CloudConnectionRead)).GET("/:connection_id/setup", s.Setup)
	require.NativeRoute(api.Group("/v1/apps/:app_id/cloud-connections"), require.Point(permissions.InstallCreate, s.appTarget)).GET("", s.ListAppCloudConnections)
	repositories := api.Group("/v1/image-repositories")
	require.NativeRoute(repositories, require.Organization(permissions.ImageRepositoryCreate)).POST("", s.CreateImageRepository)
	require.NativeRoute(repositories, require.Organization(permissions.ImageRepositoryRead)).GET("", s.ListImageRepositories)
	require.NativeRoute(repositories, require.Organization(permissions.ImageRepositoryRead)).GET("/:repository_id", s.GetImageRepository)
	require.NativeRoute(repositories, require.Organization(permissions.ImageRepositoryDelete)).DELETE("/:repository_id", s.DeleteImageRepository)
	return nil
}

func (s *service) RegisterAuthRoutes(*gin.Engine) error           { return nil }
func (s *service) RegisterInternalRoutes(*gin.Engine) error       { return nil }
func (s *service) RegisterRunnerRoutes(*gin.Engine) error         { return nil }
func (s *service) RegisterAdminDashboardRoutes(*gin.Engine) error { return nil }
func (s *service) RegisterSlackRoutes(*gin.Engine) error          { return nil }
