package service

import (
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go.temporal.io/sdk/converter"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	temporal "github.com/nuonco/nuon/pkg/temporal/client"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/adminops"
	generalhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/general/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	apiPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/productanalytics"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
)

type service struct {
	apiPkg.RouteRegister
	v              *validator.Validate
	l              *zap.Logger
	db             *gorm.DB
	mw             metrics.Writer
	cfg            *internal.Config
	temporalClient temporal.Client
	authzClient    *authz.Client
	acctClient     *account.Client
	queueClient    *queueclient.Client
	generalHelpers *generalhelpers.Helpers
	adminOps       *adminops.Ops
	codecs         []converter.PayloadCodec

	productAnalytics *productanalytics.Client

	latestCLI latestCLICache
}

var _ apiPkg.Service = (*service)(nil)

func (s *service) RegisterPublicRoutes(api *gin.Engine) error {
	general := api.Group("/v1/general")
	{
		require.IdentityRoute(general).GET("/current-user", s.GetCurrentUser)
		general.GET("/cli-config", s.GetCLIConfig)
		general.GET("/cloud-platform/:cloud_platform/regions", s.GetCloudPlatformRegions)
		general.GET("/config-schema", s.GetConfigSchema)
		general.GET("/config-schema/:type", s.GetConfigSchemaByType)
		require.IdentityRoute(general).POST("/waitlist", s.CreateWaitlist)
		require.IdentityRoute(general).POST("/cli-events", s.CreateCLIEvent)
	}

	return nil
}

func (s *service) RegisterInternalRoutes(api *gin.Engine) error {
	general := api.Group("/v1/general")
	{
		// manage canaries
		s.POST(general, "/provision-canary", s.ProvisionCanary, apiPkg.APIContextTypeInternal, true)
		s.POST(general, "/deprovision-canary", s.DeprovisionCanary, apiPkg.APIContextTypeInternal, true)
		s.POST(general, "/start-canary-cron", s.StartCanaryCron, apiPkg.APIContextTypeInternal, true)
		s.POST(general, "/stop-canary-cron", s.StopCanaryCron, apiPkg.APIContextTypeInternal, true)
		s.POST(general, "/canary-user", s.CreateCanaryUser, apiPkg.APIContextTypeInternal, true)

		// manage infra tests
		infraTests := general.Group("/infra-tests")
		{
			infraTests.POST("", s.InfraTests)
			infraTests.POST("/deprovision", s.InfraTestsDeprovision)
		}

		// create users for testing/seeding
		general.POST("/integration-user", s.CreateIntegrationUser)
		general.POST("/seed-user", s.CreateSeedUser)

		// migrations
		general.GET("/migrations", s.GetMigrations)

		// admin operations
		general.POST("/admin-static-token", s.AdminCreateStaticToken)
		general.POST("/admin-delete-account", s.AdminDeleteAccount)
		general.POST("/promotion", s.AdminPromotion)
		general.POST("/slack-auto-link", s.AdminSlackAutoLink)
		general.GET("/waitlist", s.AdminGetWaitlist)
		general.POST("/backfill-blobs", s.AdminBackfillBlobs)
		general.GET("/backfill-blobs", s.GetBackfillBlobsStatus)
		general.POST("/verify-blobs", s.AdminVerifyBlobs)
		general.GET("/verify-blobs", s.GetVerifyBlobsStatus)

		// temporal codec
		general.POST("/temporal-codec/decode", s.TemporalCodecDecode)
	}

	return nil
}

func (s *service) RegisterRunnerRoutes(api *gin.Engine) error {
	require.CredentialIdentityRoute(api).POST("/v1/general/metrics", s.PublishMetrics)

	return nil
}

func (s *service) RegisterAuthRoutes(api *gin.Engine) error {
	return nil
}

func (s *service) RegisterAdminDashboardRoutes(api *gin.Engine) error {
	return nil
}

type Params struct {
	fx.In

	V              *validator.Validate
	Mw             metrics.Writer
	L              *zap.Logger
	TemporalClient temporal.Client
	Cfg            *internal.Config
	AuthzClient    *authz.Client
	AcctClient     *account.Client
	QueueClient    *queueclient.Client
	GeneralHelpers *generalhelpers.Helpers
	AdminOps       *adminops.Ops
	DB             *gorm.DB `name:"psql"`
	MW             metrics.Writer

	TemporalCodecGzip         converter.PayloadCodec `name:"gzip"`
	TemporalCodecLargePayload converter.PayloadCodec `name:"largepayload"`
	EndpointAudit             *apiPkg.EndpointAudit
	ProductAnalytics          *productanalytics.Client
}

func New(params Params) *service {
	return &service{
		RouteRegister: apiPkg.RouteRegister{
			EndpointAudit: params.EndpointAudit,
		},
		l:                params.L,
		v:                params.V,
		mw:               params.Mw,
		db:               params.DB,
		temporalClient:   params.TemporalClient,
		cfg:              params.Cfg,
		authzClient:      params.AuthzClient,
		acctClient:       params.AcctClient,
		queueClient:      params.QueueClient,
		generalHelpers:   params.GeneralHelpers,
		adminOps:         params.AdminOps,
		productAnalytics: params.ProductAnalytics,
		codecs: []converter.PayloadCodec{
			params.TemporalCodecGzip,
			params.TemporalCodecLargePayload,
		},
	}
}

func (s *service) RegisterSlackRoutes(api *gin.Engine) error {
	return nil
}
