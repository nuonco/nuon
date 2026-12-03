// Package service serves the runner API's `stacks` namespace: the authenticated
// endpoints an install stack uses to read its own configuration. Replaces the
// removed /v1/stack-runs/{phone_home_id}/config, where the path was the secret.
//
// Native capabilities scope each route to its install.
package service

import (
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	installlookup "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type Params struct {
	fx.In

	V               *validator.Validate
	DB              *gorm.DB `name:"psql"`
	MW              metrics.Writer
	L               *zap.Logger
	Cfg             *internal.Config
	EndpointAudit   *api.EndpointAudit
	InstallsHelpers *installshelpers.Helpers
	AcctClient      *account.Client
}

type service struct {
	api.RouteRegister
	v               *validator.Validate
	db              *gorm.DB
	mw              metrics.Writer
	l               *zap.Logger
	cfg             *internal.Config
	installsHelpers *installshelpers.Helpers
	acctClient      *account.Client
}

var _ api.Service = (*service)(nil)

func registerStackRoutes(s *service, ge *gin.Engine) {
	stacks := ge.Group("/v1/stacks/:install_id")
	{
		s.installRoute(stacks, permissions.StackConfigRead).GET("/config", s.GetStackConfig)
		s.installRoute(stacks, permissions.StackReport).POST("/phone-home", s.PostStackPhoneHome)
	}
}

func (s *service) RegisterRunnerRoutes(ge *gin.Engine) error {
	stacks := ge.Group("/v1/stacks/:install_id")
	config := s.installRoute(stacks, permissions.StackConfigRead)
	s.GET(config, "/config", s.GetStackConfigRunner, api.APIContextTypeRunner, true)
	phoneHome := s.installRoute(stacks, permissions.StackReport)
	s.POST(phoneHome, "/phone-home", s.PostStackPhoneHomeRunner, api.APIContextTypeRunner, true)
	return nil
}

func (s *service) RegisterStackRoutes(ge *gin.Engine) error {
	registerStackRoutes(s, ge)
	return nil
}

// Public API: the dashboard shows this before the customer has a credential.
// No create route — tokens come from POST /v1/service-accounts/{id}/tokens.
func (s *service) RegisterPublicRoutes(ge *gin.Engine) error {
	stacks := ge.Group("/v1/stacks/:install_id")
	{
		s.installRoute(stacks, permissions.InstallConfigRead).GET("/service-account", s.GetStackServiceAccount)
	}

	return nil
}

func (s *service) RegisterInternalRoutes(api *gin.Engine) error {
	return nil
}

func (s *service) installRoute(router gin.IRouter, operation permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		var install app.Install
		if err := s.db.WithContext(ctx.Request.Context()).Where(app.Install{ID: ctx.Param("install_id"), OrgID: orgID}, "ID", "OrgID").Take(&install).Error; err != nil {
			return permissions.Target{}, err
		}
		return installlookup.Target(ctx.Request.Context(), s.db, &install)
	}))
}

func (s *service) RegisterAuthRoutes(api *gin.Engine) error {
	return nil
}

func (s *service) RegisterAdminDashboardRoutes(api *gin.Engine) error {
	return nil
}

func (s *service) RegisterSlackRoutes(api *gin.Engine) error {
	return nil
}

func New(params Params) *service {
	return &service{
		RouteRegister: api.RouteRegister{
			EndpointAudit: params.EndpointAudit,
		},
		v:               params.V,
		db:              params.DB,
		mw:              params.MW,
		l:               params.L,
		cfg:             params.Cfg,
		installsHelpers: params.InstallsHelpers,
		acctClient:      params.AcctClient,
	}
}
