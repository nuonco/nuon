package cloudconnections

import (
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/oidcissuer"
)

func NewVerifierFromConfig(cfg *internal.Config, l *zap.Logger) (Verifier, error) {
	issuer, _, err := IssuerFromConfig(cfg)
	if err != nil {
		return nil, err
	}
	sellerIssuer, err := SellerIssuerFromConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &providerVerifier{issuer: issuer, sellerIssuer: sellerIssuer, l: l, sleep: sleepWithContext, now: time.Now}, nil
}

func IssuerFromConfig(cfg *internal.Config) (*oidcissuer.Issuer, oidcissuer.JWKS, error) {
	if cfg == nil || cfg.TelemetryJWKS == "" {
		return nil, oidcissuer.JWKS{}, nil
	}
	issuer, publicKeys, err := oidcissuer.NewFromJWKS(cfg.PublicAPIURL, cfg.TelemetryJWKS)
	if err != nil {
		return nil, oidcissuer.JWKS{}, fmt.Errorf("initialize cloud connection issuer: %w", err)
	}
	return issuer, publicKeys, nil
}

// SellerIssuerFromConfig is the issuer AWS Marketplace seller connections trust.
func SellerIssuerFromConfig(cfg *internal.Config) (*oidcissuer.Issuer, error) {
	if cfg == nil || cfg.TelemetryJWKS == "" {
		return nil, nil
	}
	issuer, _, err := oidcissuer.NewFromJWKS(cfg.MarketplacePublicBaseURL(), cfg.TelemetryJWKS)
	if err != nil {
		return nil, fmt.Errorf("initialize marketplace seller issuer: %w", err)
	}
	return issuer, nil
}

// IssuerFor keeps every other connection on the issuer its cloud already trusts.
func IssuerFor(connection *app.CloudConnection, issuer, sellerIssuer *oidcissuer.Issuer) *oidcissuer.Issuer {
	if sellerIssuer != nil && connection.Preset == app.CloudConnectionPresetAWSMarketplaceSeller {
		return sellerIssuer
	}
	return issuer
}

const ForeignSubject = "org:foreign:connection:foreign"

func Subject(connection *app.CloudConnection) string {
	return fmt.Sprintf("org:%s:connection:%s", connection.OrgID, connection.ID)
}
