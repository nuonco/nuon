package service

import (
	"fmt"
	"net/url"

	"github.com/gin-gonic/gin"
	"go.uber.org/fx"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/oidcissuer"
)

type Params struct {
	fx.In

	Cfg *internal.Config
}

type service struct {
	issuer            *oidcissuer.Issuer
	marketplaceIssuer *oidcissuer.Issuer
	marketplaceHost   string
	publicKeys        oidcissuer.JWKS
}

var _ api.Service = (*service)(nil)

func New(params Params) (*service, error) {
	s := &service{}
	if params.Cfg == nil || params.Cfg.TelemetryJWKS == "" {
		return s, nil
	}
	issuer, publicKeys, err := oidcissuer.NewFromJWKS(params.Cfg.PublicAPIURL, params.Cfg.TelemetryJWKS)
	if err != nil {
		return nil, fmt.Errorf("initialize OIDC issuer: %w", err)
	}
	s.issuer = issuer
	s.publicKeys = publicKeys
	if params.Cfg.MarketplacePublicURL == "" {
		return s, nil
	}
	marketplaceURL, err := url.Parse(params.Cfg.MarketplacePublicBaseURL())
	if err != nil {
		return nil, fmt.Errorf("parse marketplace public URL: %w", err)
	}
	s.marketplaceIssuer, _, err = oidcissuer.NewFromJWKS(params.Cfg.MarketplacePublicBaseURL(), params.Cfg.TelemetryJWKS)
	if err != nil {
		return nil, fmt.Errorf("initialize marketplace OIDC issuer: %w", err)
	}
	s.marketplaceHost = marketplaceURL.Host
	return s, nil
}

func (s *service) RegisterPublicRoutes(api *gin.Engine) error {
	api.GET(oidcissuer.JWKSPath, s.GetJWKS)
	api.GET("/.well-known/openid-configuration", s.GetOpenIDConfiguration)
	return nil
}

func (s *service) RegisterRunnerRoutes(api *gin.Engine) error {
	return nil
}

func (s *service) RegisterInternalRoutes(api *gin.Engine) error {
	return nil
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
