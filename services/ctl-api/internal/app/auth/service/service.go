package service

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	"github.com/nuonco/nuon/pkg/nuonauth"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
)

// Cookie and session names
const (
	NuonAuthCookieName  string = "X-Nuon-Auth"
	NuonAuthSessionName string = "nuon-auth-session"

	failCountLimit int = 6
)

//go:embed templates
var tmplFS embed.FS

type Params struct {
	fx.In

	LC         fx.Lifecycle
	V          *validator.Validate
	Cfg        *internal.Config
	DB         *gorm.DB `name:"psql"`
	MW         metrics.Writer
	L          *zap.Logger
	AcctClient *account.Client
}

type service struct {
	v          *validator.Validate
	l          *zap.Logger
	db         *gorm.DB
	mw         metrics.Writer
	cfg        *internal.Config
	acctClient *account.Client

	domain         string   // domain the service is served at
	allowedDomains []string // email domains that are allowed to use this service for auth
	selfSignup     internal.SelfSignupConfig

	stopCleanup chan struct{}
}

var _ api.Service = (*service)(nil)

func (s *service) RegisterPublicRoutes(api *gin.Engine) error {
	// Note: /v1/auth/me is registered in accountsservice so it's available in PublicServicesModule
	return nil
}

func (s *service) RegisterRunnerRoutes(api *gin.Engine) error {
	return nil
}

func (s *service) RegisterInternalRoutes(api *gin.Engine) error {
	return nil
}

func (s *service) RegisterAuthRoutes(api *gin.Engine) error {
	// Load HTML templates
	sub, err := fs.Sub(tmplFS, "templates")
	if err != nil {
		return err
	}
	api.LoadHTMLFS(http.FS(sub), "*.tmpl")

	// Register routes
	// Session management is handled via signed cookies in session.go
	api.GET("/login", s.Login)
	api.GET("/auth", s.Auth)
	api.GET("/auth/:state", s.AuthState)
	api.GET("/logout", s.Logout)
	api.GET("/success", s.Success)
	api.GET("/validate", s.Validate)
	api.GET("/", s.Index)

	// Device authorization grant (RFC 8628) for CLI authentication
	api.POST("/device/authorize", s.DeviceAuthorize)
	api.GET("/device", s.DevicePage)
	api.POST("/device", s.DeviceLookup)
	api.POST("/device/approve", s.DeviceApprove)
	api.POST("/device/token", s.DeviceToken)
	api.GET("/device/code", s.LegacyDevicePage)
	api.GET("/device/token", s.LegacyDeviceToken)

	// OAuth 2.0 authorization server (authorization-code + PKCE + DCR) for MCP clients
	api.GET("/.well-known/oauth-authorization-server", s.OAuthAuthorizationServerMetadata)
	api.POST("/oauth/register", s.OAuthRegister)
	api.GET("/oauth/authorize", s.OAuthAuthorize)
	api.GET("/oauth/finish", s.OAuthFinish)
	api.POST("/oauth/consent", s.OAuthConsent)
	api.POST("/oauth/token", s.OAuthToken)

	api.GET(nuonauth.CLICompletePath, s.CLIComplete)

	return nil
}

func (s *service) RegisterAdminDashboardRoutes(api *gin.Engine) error {
	return nil
}

func New(params Params) (*service, error) {
	s := &service{
		cfg:         params.Cfg,
		l:           params.L,
		v:           params.V,
		db:          params.DB,
		mw:          params.MW,
		acctClient:  params.AcctClient,
		stopCleanup: make(chan struct{}),
	}

	// Validate required configs
	if s.cfg.RootDomain == "" {
		return nil, fmt.Errorf("nuon_root_domain is required")
	}

	// Validate required secrets
	if s.cfg.NuonAuthSessionKey == "" {
		return nil, fmt.Errorf("nuon_auth_session_key is required")
	}

	// NOTE(fd): an empty env var `""` produces [""] via StringToSliceHookFunc so we must
	// filter out the empty strings
	for _, domain := range s.cfg.NuonAuthAllowedDomains {
		domain = strings.TrimSpace(domain)
		if domain != "" {
			s.allowedDomains = append(s.allowedDomains, strings.ToLower(domain))
		}
	}

	selfSignup, err := s.cfg.SelfSignupConfig()
	if err != nil {
		return nil, fmt.Errorf("invalid self-signup config: %w", err)
	}
	s.selfSignup = selfSignup

	// configure domain name for the auth service.
	if s.cfg.RootDomain != "localhost" {
		// TODO: consider returning an error if the NuonRootDomain is localhost but the env is not dev
		s.domain = fmt.Sprintf("auth.%s", s.cfg.RootDomain)
	} else {
		s.domain = s.cfg.RootDomain
	}

	// Load and validate the default identity provider from env vars at startup.
	// This ensures the service won't start without valid provider configuration.
	// The config is validated inside getDefaultIdentityProvider() via cfg.Validate().
	// Providers are created dynamically at runtime via createProviderFromIdentityProvider()
	// when handling requests.
	defaultIP, err := s.getDefaultIdentityProvider()
	if err != nil {
		return nil, fmt.Errorf("failed to load default identity provider: %w", err)
	}

	s.l.Info("allowed domains configured",
		zap.Strings("domains", s.allowedDomains))

	if s.selfSignup.Enabled() {
		s.l.Info("self-signup org enrollment configured",
			zap.String("org_id", s.selfSignup.OrgID),
			zap.Strings("domains", s.selfSignup.Domains),
			zap.String("role", string(s.selfSignup.Role)))
	}

	s.l.Info("auth service initialized",
		zap.String("provider_type", string(defaultIP.ProviderType)),
		zap.String("provider_id", defaultIP.ID))

	params.LC.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if err := s.startCLIClient(ctx); err != nil {
				return fmt.Errorf("ensure cli oauth client: %w", err)
			}
			go s.runOAuthCleanup()
			return nil
		},
		OnStop: func(context.Context) error {
			close(s.stopCleanup)
			return nil
		},
	})

	return s, nil
}

func (s *service) RegisterSlackRoutes(api *gin.Engine) error {
	return nil
}
