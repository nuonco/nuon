package service

import (
	"fmt"
	"net/url"
	"strings"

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
	issuer          *oidcissuer.Issuer
	federatedIssuer *oidcissuer.Issuer
	federatedHost   string
	publicKeys      oidcissuer.JWKS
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
	if params.Cfg.OIDCIssuerURL == "" {
		return s, nil
	}
	issuerURL, err := url.Parse(params.Cfg.OIDCIssuerBaseURL())
	if err != nil {
		return nil, fmt.Errorf("parse OIDC issuer URL: %w", err)
	}
	s.federatedIssuer, _, err = oidcissuer.NewFromJWKS(params.Cfg.OIDCIssuerBaseURL(), params.Cfg.TelemetryJWKS)
	if err != nil {
		return nil, fmt.Errorf("initialize federated OIDC issuer: %w", err)
	}
	s.federatedHost = canonicalHost(issuerURL.Host)
	return s, nil
}

func canonicalHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(host, ":443"))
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
