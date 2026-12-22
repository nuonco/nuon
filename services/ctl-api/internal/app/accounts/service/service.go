package service

import (
	"github.com/gin-gonic/gin"
	"go.uber.org/fx"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	accountshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/accounts/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/productanalytics"
)

type Params struct {
	fx.In

	DB               *gorm.DB `name:"psql"`
	AcctClient       *account.Client
	AuthzClient      *authz.Client
	ProductAnalytics *productanalytics.Client
	EndpointAudit    *api.EndpointAudit
	Helpers          *accountshelpers.Helpers
}

type service struct {
	api.RouteRegister
	db               *gorm.DB
	acctClient       *account.Client
	authzClient      *authz.Client
	productAnalytics *productanalytics.Client
	helpers          *accountshelpers.Helpers
}

var _ api.Service = (*service)(nil)

func New(params Params) *service {
	return &service{
		RouteRegister:    api.RouteRegister{EndpointAudit: params.EndpointAudit},
		db:               params.DB,
		acctClient:       params.AcctClient,
		authzClient:      params.AuthzClient,
		productAnalytics: params.ProductAnalytics,
		helpers:          params.Helpers,
	}
}
func (s *service) RegisterPublicRoutes(ge *gin.Engine) error {
	// accounts
	account := ge.Group("/v1/account")
	{
		require.IdentityRoute(account).GET("", s.GetCurrentAccount)

		s.POST(require.NativeRoute(require.NotFederatedTokenRoute(account, "create API tokens"), require.Organization(permissions.TokenCreate)), "/static-token", s.CreateStaticToken, api.APIContextTypePublic, true)
		s.GET(require.NativeRoute(account, require.Organization(permissions.TokenRead)), "/static-tokens", s.ListStaticTokens, api.APIContextTypePublic, true)
		s.DELETE(require.NativeRoute(account, require.Organization(permissions.TokenDelete)), "/static-tokens/:token_id", s.DeleteStaticToken, api.APIContextTypePublic, true)

		signupOffers := require.IdentityRoute(account).Group("/signup-offers")
		{
			signupOffers.GET("", s.GetSignupOffers)
			signupOffers.POST("/:offer_id/accept", s.AcceptSignupOffer)
		}

		// user journeys
		userJourneys := require.IdentityRoute(account).Group("/user-journeys")
		{
			userJourneys.GET("", s.GetUserJourneys)
			userJourneys.POST("", s.CreateUserJourney)
			userJourneys.PATCH("/:journey_name/steps/:step_name", s.UpdateUserJourneyStep)
			userJourneys.POST("/:journey_name/reset", s.ResetUserJourney)
			userJourneys.POST("/:journey_name/complete", s.CompleteUserJourney)
		}
	}

	// roles
	require.NativeRoute(ge, require.Organization(permissions.RoleRead)).GET("/v1/roles", s.ListRoles)
	require.NativeRoute(ge, require.Organization(permissions.RoleRead)).GET("/v1/role-definitions", s.ListRoleDefinitions)
	bindings := ge.Group("/v1/accounts/:account_id/bindings")
	require.NativeRoute(bindings, require.AnyOrganization(permissions.MemberRead, permissions.ServiceAccountRead)).GET("", s.ListAccountBindings)
	bindingWrites := require.NativeRoute(bindings, require.AnyOrganization(permissions.MemberRoleUpdate, permissions.ServiceAccountRoleUpdate))
	bindingWrites.POST("", s.GrantAccountBinding)
	bindingWrites.PATCH("/:binding_id", s.ReplaceAccountBinding)
	bindingWrites.DELETE("/:binding_id", s.RevokeAccountBinding)
	access := ge.Group("/v1/accounts/:account_id/access")
	require.NativeRoute(access, require.AnyOrganization(permissions.MemberRead, permissions.ServiceAccountRead)).GET("", s.GetAccountAccess)
	require.NativeRoute(access, require.AnyOrganization(permissions.MemberRoleUpdate, permissions.ServiceAccountRoleUpdate)).PUT("", s.SetAccountAccess)

	// service accounts
	serviceAccounts := ge.Group("/v1/service-accounts")
	{
		require.NativeRoute(serviceAccounts, require.Organization(permissions.ServiceAccountRead)).GET("", s.ListServiceAccounts)
		require.NativeRoute(serviceAccounts, require.Organization(permissions.ServiceAccountRead)).GET("/purposes", s.ListServiceAccountPurposes)
		require.NativeRoute(serviceAccounts, require.Organization(permissions.ServiceAccountRead)).GET("/:account_id", s.GetServiceAccount)
		require.NativeRoute(serviceAccounts, require.Organization(permissions.ServiceAccountCreate)).POST("", s.CreateServiceAccount)
		require.NativeRoute(serviceAccounts, require.Organization(permissions.ServiceAccountUpdate)).PATCH("/:account_id", s.UpdateServiceAccount)
		require.NativeRoute(serviceAccounts, require.Organization(permissions.ServiceAccountRoleUpdate)).PATCH("/:account_id/role", s.UpdateServiceAccountRole)
		require.NativeRoute(serviceAccounts, require.Organization(permissions.ServiceAccountDelete)).DELETE("/:account_id", s.DeleteServiceAccount)
		s.POST(require.NativeRoute(require.NotFederatedTokenRoute(serviceAccounts, "create API tokens"), require.Organization(permissions.TokenCreate)), "/:account_id/tokens", s.CreateServiceAccountToken, api.APIContextTypePublic, true)
	}

	// auth/me - registered here instead of authservice so it's available in PublicServicesModule
	auth := require.IdentityRoute(ge).Group("/v1/auth")
	{
		auth.GET("/me", s.GetAuthMe)
		auth.GET("/validate", s.ValidateToken)
	}

	return nil
}

func (s *service) RegisterInternalRoutes(api *gin.Engine) error {
	// No internal routes for accounts service at this time
	return nil
}

func (s *service) RegisterRunnerRoutes(api *gin.Engine) error {
	// No runner routes for accounts service at this time
	return nil
}

func (s *service) RegisterAuthRoutes(api *gin.Engine) error {
	return nil
}

func (s *service) RegisterAdminDashboardRoutes(api *gin.Engine) error {
	return nil
}

func (s *service) getAccount(ctx *gin.Context, accountID string) (*app.Account, error) {
	account, err := s.acctClient.FetchNativeAccount(ctx.Request.Context(), accountID)
	if err != nil {
		return nil, err
	}
	// Preserve the legacy response field while membership comes from native grants.
	account.Roles = []app.Role{}
	return account, nil
}

func (s *service) RegisterSlackRoutes(api *gin.Engine) error {
	return nil
}
