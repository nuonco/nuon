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
	federatedIssuer, err := FederatedIssuerFromConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &providerVerifier{issuer: issuer, federatedIssuer: federatedIssuer, l: l, sleep: sleepWithContext, now: time.Now}, nil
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

// FederatedIssuerFromConfig is the issuer for clouds that fetch the signing keys.
func FederatedIssuerFromConfig(cfg *internal.Config) (*oidcissuer.Issuer, error) {
	if cfg == nil || cfg.TelemetryJWKS == "" {
		return nil, nil
	}
	issuer, _, err := oidcissuer.NewFromJWKS(cfg.OIDCIssuerBaseURL(), cfg.TelemetryJWKS)
	if err != nil {
		return nil, fmt.Errorf("initialize federated cloud connection issuer: %w", err)
	}
	return issuer, nil
}

// IssuerFor keeps GCP on the public API issuer: GCP setup uploads the signing keys, so
// that issuer need not be reachable, and existing providers only accept it.
func IssuerFor(connection *app.CloudConnection, issuer, federated *oidcissuer.Issuer) *oidcissuer.Issuer {
	if federated == nil || connection.Platform == app.CloudPlatformGCP {
		return issuer
	}
	return federated
}

const ForeignSubject = "org:foreign:connection:foreign"

func Subject(connection *app.CloudConnection) string {
	return fmt.Sprintf("org:%s:connection:%s", connection.OrgID, connection.ID)
}
