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

func TestMarketplaceURLOnlyChangesSellerIssuer(t *testing.T) {
	const api, marketplace = "https://api.example.com", "https://marketplace.example.com"
	keySet := testSigningJWKS(t)

	for name, test := range map[string]struct {
		marketplaceURL string
		sellerIssuer   string
	}{
		"marketplace url set":   {marketplaceURL: marketplace, sellerIssuer: marketplace},
		"marketplace url unset": {sellerIssuer: api},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := &internal.Config{PublicAPIURL: api, MarketplacePublicURL: test.marketplaceURL, TelemetryJWKS: keySet}
			issuer, _, err := IssuerFromConfig(cfg)
			require.NoError(t, err)
			seller, err := SellerIssuerFromConfig(cfg)
			require.NoError(t, err)

			for _, preset := range []app.CloudConnectionPreset{
				app.CloudConnectionPresetStacks, app.CloudConnectionPresetECR,
				app.CloudConnectionPresetGAR, app.CloudConnectionPresetACR,
			} {
				require.Equal(t, api, IssuerFor(&app.CloudConnection{Preset: preset}, issuer, seller).Issuer(), preset)
			}
			connection := &app.CloudConnection{ID: "clc1", Preset: app.CloudConnectionPresetAWSMarketplaceSeller}
			require.Equal(t, test.sellerIssuer, IssuerFor(connection, issuer, seller).Issuer())

			require.True(t, VerifyMarketplaceEventsToken(issuer, connection.ID, MarketplaceEventsToken(seller, connection)))
		})
	}
}
