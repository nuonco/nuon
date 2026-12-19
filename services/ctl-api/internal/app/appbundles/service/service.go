package service

import (
	"context"
	"fmt"

	"github.com/gin-gonic/gin"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles/marketplacepackage"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles/transport"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	installshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/features"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
)

type Params struct {
	fx.In

	DB             *gorm.DB `name:"psql"`
	Store          transport.Store
	Config         *internal.Config
	AppsHelpers    *appshelpers.Helpers
	QueueClient    *queueclient.Client
	FeaturesClient *features.Features
	L              *zap.Logger

	InstallsHelpers *installshelpers.Helpers
	RunnersHelpers  *runnershelpers.Helpers
}

type service struct {
	db             *gorm.DB
	store          transport.Store
	cfg            *internal.Config
	appsHelpers    *appshelpers.Helpers
	queueClient    *queueclient.Client
	l              *zap.Logger
	featuresClient *features.Features

	installsHelpers     *installshelpers.Helpers
	runnersHelpers      *runnershelpers.Helpers
	marketplacePackager *marketplacepackage.Packager
	resolveArtifact     func(ctx context.Context, repo *app.AppRepository, buildID string) (string, error)
}

var _ api.Service = (*service)(nil)

func New(params Params) *service {
	s := &service{
		db: params.DB, store: params.Store, cfg: params.Config, appsHelpers: params.AppsHelpers, queueClient: params.QueueClient, l: params.L, featuresClient: params.FeaturesClient,
		installsHelpers:     params.InstallsHelpers,
		runnersHelpers:      params.RunnersHelpers,
		marketplacePackager: marketplacepackage.New(params.DB, params.Config, params.L, params.InstallsHelpers.MarketplaceSellerAWSConfig),
	}
	s.resolveArtifact = s.resolveOrgArtifact
	return s
}

// requireBundleExport is the per-org kill switch for the bundle export surface.
func (s *service) requireBundleExport(ctx *gin.Context) bool {
	enabled, err := s.featuresClient.FeatureEnabled(ctx, app.OrgFeatureAppBundleExport)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to check feature: %w", err))
		return false
	}
	if !enabled {
		ctx.Error(features.ErrFeatureNotEnabled(app.OrgFeatureAppBundleExport))
		return false
	}
	return true
}

func (s *service) RegisterPublicRoutes(api *gin.Engine) error {
	group := api.Group("/v1/apps/:app_id/bundles")
	s.bundleRoute(group, permissions.AppBundleCreate).POST("", s.CreateBundle)
	s.bundleRoute(group, permissions.AppBundleRead).GET("", s.ListBundles)
	s.bundleRoute(group, permissions.AppBundleRead).GET("/:bundle_id", s.GetBundle)
	s.bundleRoute(group, permissions.AppBundleDownload).POST("/:bundle_id/download-grants", s.CreateDownloadGrant)

	configs := api.Group("/v1/apps/:app_id/configs/:config_id")
	s.bundleRoute(configs, permissions.AppBundleRead).GET("/aws-marketplace-template", s.requireAWSMarketplace, s.GetAppConfigAWSMarketplaceTemplate)
	s.bundleRoute(configs, permissions.AppBundleRead).GET("/aws-marketplace-package", s.requireAWSMarketplace, s.GetAppConfigAWSMarketplacePackage)
	s.bundleRoute(configs, permissions.AppBundleCreate).POST("/aws-marketplace-stage", s.requireAWSMarketplace, s.StageAppConfigAWSMarketplacePackage)

	marketplace := api.Group("/v1/apps/:app_id/aws-marketplace")
	s.bundleRoute(marketplace, permissions.AppBundleRead).GET("/images", s.requireAWSMarketplace, s.GetAppAWSMarketplaceImages)
	s.bundleRoute(marketplace, permissions.AppBundleCreate).POST("/container-versions", s.requireAWSMarketplace, s.CreateAppAWSMarketplaceContainerVersion)
	s.bundleRoute(marketplace, permissions.AppBundleCreate).POST("/artifacts/:build_id", s.requireAWSMarketplace, s.CopyAppAWSMarketplaceArtifact)
	s.bundleRoute(marketplace, permissions.AppBundleRead).GET("/runner-image", s.requireAWSMarketplace, s.GetAppAWSMarketplaceRunnerImage)
	s.bundleRoute(marketplace, permissions.AppBundleCreate).POST("/runner-images", s.requireAWSMarketplace, s.CreateAppAWSMarketplaceRunnerImage)
	s.bundleRoute(marketplace, permissions.AppBundleRead).GET("/change-sets", s.requireAWSMarketplace, s.GetAppAWSMarketplaceChangeSets)
	s.bundleRoute(marketplace, permissions.AppBundleRead).GET("/change-sets/:change_set_id", s.requireAWSMarketplace, s.GetAppAWSMarketplaceChangeSet)
	s.bundleRoute(marketplace, permissions.AppBundleRead).GET("/listing", s.requireAWSMarketplace, s.GetAppAWSMarketplaceListing)
	s.bundleRoute(marketplace, permissions.AppBundleCreate).POST("/listing", s.requireAWSMarketplace, s.CreateAppAWSMarketplaceListing)
	s.bundleRoute(marketplace, permissions.AppBundleCreate).POST("/listing/publish", s.requireAWSMarketplace, s.PublishAppAWSMarketplaceListing)
	s.bundleRoute(marketplace, permissions.AppBundleRead).GET("/template-revisions", s.requireAWSMarketplace, s.GetAppAWSMarketplaceTemplateRevisions)
	s.bundleRoute(marketplace, permissions.AppBundleCreate).POST("/template-revisions/:revision_id/retire", s.requireAWSMarketplace, s.RetireAppAWSMarketplaceTemplateRevision)
	return nil
}

func (s *service) requireAWSMarketplace(ctx *gin.Context) {
	enabled, err := s.featuresClient.FeatureEnabled(ctx, app.OrgFeatureAWSMarketplace)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to check feature: %w", err))
		ctx.Abort()
		return
	}
	if !enabled {
		ctx.Error(features.ErrFeatureNotEnabled(app.OrgFeatureAWSMarketplace))
		ctx.Abort()
	}
}

func (s *service) RegisterRunnerRoutes(*gin.Engine) error         { return nil }
func (s *service) RegisterInternalRoutes(*gin.Engine) error       { return nil }
func (s *service) RegisterAuthRoutes(*gin.Engine) error           { return nil }
func (s *service) RegisterAdminDashboardRoutes(*gin.Engine) error { return nil }
func (s *service) RegisterSlackRoutes(*gin.Engine) error          { return nil }
