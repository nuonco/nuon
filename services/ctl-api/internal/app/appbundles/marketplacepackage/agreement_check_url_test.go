package marketplacepackage

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
)

func TestAgreementCheckURL(t *testing.T) {
	dedicated := &Packager{cfg: &internal.Config{PublicAPIURL: "https://api.example.com", MarketplacePublicURL: "https://marketplace.example.com/"}}
	require.Equal(t, "https://marketplace.example.com/v1/aws-marketplace/agreement-check", dedicated.agreementCheckURL(""))
	require.Equal(t, "https://custom.example.com/check", dedicated.agreementCheckURL("https://custom.example.com/check"))

	shared := &Packager{cfg: &internal.Config{PublicAPIURL: "https://api.example.com"}}
	require.Empty(t, shared.agreementCheckURL(""))
}

func TestStageDepsDeliveryURLs(t *testing.T) {
	p := New(nil, &internal.Config{PublicAPIURL: "https://api.acme.example.com"}, nil, nil)
	plane := awsmarketplace.PlaneDeliveryURLs("https://api.acme.example.com")
	const setup, launch = "https://app.acme.example.com/marketplace/setup", "https://app.acme.example.com/marketplace/launch"

	require.Equal(t, plane, p.StageDeps(&app.AppConfig{}, &app.AppAWSMarketplaceConfig{}).URLs)
	require.Equal(t, awsmarketplace.DeliveryURLs{FulfillmentURL: setup, LaunchURL: launch}, p.StageDeps(&app.AppConfig{}, &app.AppAWSMarketplaceConfig{
		FulfillmentURL: setup,
		LaunchURL:      launch,
	}).URLs)
}
