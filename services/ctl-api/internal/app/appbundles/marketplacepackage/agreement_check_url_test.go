package marketplacepackage

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal"
)

func TestAgreementCheckURL(t *testing.T) {
	dedicated := &Packager{cfg: &internal.Config{PublicAPIURL: "https://api.example.com", MarketplacePublicURL: "https://marketplace.example.com/"}}
	require.Equal(t, "https://marketplace.example.com/v1/aws-marketplace/agreement-check", dedicated.agreementCheckURL(""))
	require.Equal(t, "https://custom.example.com/check", dedicated.agreementCheckURL("https://custom.example.com/check"))

	shared := &Packager{cfg: &internal.Config{PublicAPIURL: "https://api.example.com"}}
	require.Empty(t, shared.agreementCheckURL(""))
}
