package cloudconnections

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func testSigningJWKS(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	encode := func(value *big.Int) string { return base64.RawURLEncoding.EncodeToString(value.Bytes()) }
	keySet, err := json.Marshal(map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "kid": "key-1", "use": "sig", "alg": "RS256",
		"n": encode(key.N), "e": encode(big.NewInt(int64(key.E))),
		"d": encode(key.D), "p": encode(key.Primes[0]), "q": encode(key.Primes[1]),
	}}})
	require.NoError(t, err)
	return string(keySet)
}

func TestIssuerForConnection(t *testing.T) {
	const api, oidc = "https://api.example.com", "https://oidc.example.com"
	keySet := testSigningJWKS(t)

	for name, test := range map[string]struct {
		issuerURL string
		federated string
	}{
		"issuer url set":   {issuerURL: oidc, federated: oidc},
		"issuer url unset": {federated: api},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := &internal.Config{PublicAPIURL: api, OIDCIssuerURL: test.issuerURL, MarketplacePublicURL: "https://marketplace.example.com", TelemetryJWKS: keySet}
			issuer, _, err := IssuerFromConfig(cfg)
			require.NoError(t, err)
			federated, err := FederatedIssuerFromConfig(cfg)
			require.NoError(t, err)

			for _, connection := range []app.CloudConnection{
				{Platform: app.CloudPlatformAWS, Preset: app.CloudConnectionPresetStacks},
				{Platform: app.CloudPlatformAWS, Preset: app.CloudConnectionPresetECR},
				{Platform: app.CloudPlatformAWS, Preset: app.CloudConnectionPresetCustom},
				{Platform: app.CloudPlatformAWS, Preset: app.CloudConnectionPresetAWSMarketplaceSeller},
				{Platform: app.CloudPlatformAzure, Preset: app.CloudConnectionPresetACR},
			} {
				require.Equal(t, test.federated, IssuerFor(&connection, issuer, federated).Issuer(), connection.Preset)
			}
			gar := &app.CloudConnection{Platform: app.CloudPlatformGCP, Preset: app.CloudConnectionPresetGAR}
			require.Equal(t, api, IssuerFor(gar, issuer, federated).Issuer())
		})
	}
}
