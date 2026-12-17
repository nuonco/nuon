package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAWSMarketplaceConfigGracePeriod(t *testing.T) {
	for _, valid := range []string{"", "1m", "90m", "168h"} {
		require.NoError(t, (&AWSMarketplaceConfig{GracePeriod: valid}).Validate(), valid)
	}
	for _, invalid := range []string{"7d", "30s", "soon", "-1h"} {
		require.Error(t, (&AWSMarketplaceConfig{GracePeriod: invalid}).Validate(), invalid)
	}
}

func TestAWSMarketplaceConfigListingBranch(t *testing.T) {
	for _, valid := range []string{"", "main", "release/2026", "my branch"} {
		require.NoError(t, (&AWSMarketplaceConfig{ListingBranch: valid}).Validate(), valid)
	}
	for _, invalid := range []string{" main", "main ", "\tmain\n", " "} {
		require.Error(t, (&AWSMarketplaceConfig{ListingBranch: invalid}).Validate(), invalid)
	}
}

func TestAWSMarketplaceConfigResourceTagDomain(t *testing.T) {
	for _, valid := range []string{"", "example.com", "tags.acme.io", "a.co"} {
		require.NoError(t, (&AWSMarketplaceConfig{ResourceTagDomain: valid}).Validate(), valid)
	}
	for _, invalid := range []string{"Example.com", " example.com", "example.com ", "localhost", "nuon", ".com", "example..com"} {
		require.Error(t, (&AWSMarketplaceConfig{ResourceTagDomain: invalid}).Validate(), invalid)
	}
	require.Equal(t, DefaultAWSMarketplaceResourceTagDomain, (&AWSMarketplaceConfig{}).ResourceTagDomainOrDefault())
	require.Equal(t, "example.com", (&AWSMarketplaceConfig{ResourceTagDomain: "example.com"}).ResourceTagDomainOrDefault())
}

func TestAWSMarketplaceConfigPageURLs(t *testing.T) {
	setup, launch := "https://app.acme.example.com/marketplace/setup", "https://app.acme.example.com:8443/launch?src=aws"
	for _, valid := range []AWSMarketplaceConfig{{}, {FulfillmentURL: setup}, {LaunchURL: launch}, {FulfillmentURL: setup, LaunchURL: launch}} {
		require.NoError(t, valid.Validate())
	}
	for _, invalid := range []string{"http://app.acme.example.com", "app.acme.example.com/setup", "/setup", "https://", "https:///setup", "https://:443/setup", "https://user:pass@app.acme.example.com", "https://app.acme.example.com/#top", "https://app.acme.example.com/#", " https://app.acme.example.com", "javascript:alert(1)"} {
		require.Error(t, (&AWSMarketplaceConfig{FulfillmentURL: invalid}).Validate(), invalid)
		require.Error(t, (&AWSMarketplaceConfig{LaunchURL: invalid}).Validate(), invalid)
	}
}
