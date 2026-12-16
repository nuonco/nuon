package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func validMarketplaceListing() *AWSMarketplaceListingConfig {
	return &AWSMarketplaceListingConfig{
		Title:            "Acme Enterprise",
		ShortDescription: "Run Acme in your cloud",
		LongDescription:  "Acme runs in your own AWS account.",
		LogoURL:          "https://acme-assets.s3.us-east-1.amazonaws.com/logo.png",
		Highlights:       []string{"Runs in your account"},
		Categories:       []string{"Infrastructure Software"},
		Visibility:       AWSMarketplaceListingVisibilityLimited,
		Allowlist:        []string{"111122223333"},
		Pricing: AWSMarketplaceListingPricing{
			Model: AWSMarketplaceListingPricingContract,
			Dimensions: []AWSMarketplaceListingPricingDimension{
				{Key: "enterprise", Name: "Enterprise", Unit: "Units"},
			},
		},
	}
}

func TestAWSMarketplaceListingValidate(t *testing.T) {
	require.NoError(t, validMarketplaceListing().Validate())

	var unset *AWSMarketplaceListingConfig
	require.NoError(t, unset.Validate())

	cases := map[string]func(l *AWSMarketplaceListingConfig){
		"missing title":             func(l *AWSMarketplaceListingConfig) { l.Title = " " },
		"missing short description": func(l *AWSMarketplaceListingConfig) { l.ShortDescription = "" },
		"missing long description":  func(l *AWSMarketplaceListingConfig) { l.LongDescription = "" },
		"http logo":                 func(l *AWSMarketplaceListingConfig) { l.LogoURL = "http://example.com/logo.png" },
		"missing logo":              func(l *AWSMarketplaceListingConfig) { l.LogoURL = "" },
		"logo outside s3":           func(l *AWSMarketplaceListingConfig) { l.LogoURL = "https://example.com/logo.png" },
		"logo on a lookalike host": func(l *AWSMarketplaceListingConfig) {
			l.LogoURL = "https://s3.amazonaws.com.example.com/logo.png"
		},
		"no highlights":             func(l *AWSMarketplaceListingConfig) { l.Highlights = nil },
		"limited without allowlist": func(l *AWSMarketplaceListingConfig) { l.Allowlist = nil },
		"default visibility without allowlist": func(l *AWSMarketplaceListingConfig) {
			l.Visibility, l.Allowlist = "", nil
		},
		"too many highlights": func(l *AWSMarketplaceListingConfig) {
			l.Highlights = []string{"a", "b", "c", "d"}
		},
		"no categories": func(l *AWSMarketplaceListingConfig) { l.Categories = nil },
		"four categories": func(l *AWSMarketplaceListingConfig) {
			l.Categories = []string{"a", "b", "c", "d"}
		},
		"eula not standard or https": func(l *AWSMarketplaceListingConfig) { l.EULA = "custom" },
		"unknown visibility":         func(l *AWSMarketplaceListingConfig) { l.Visibility = "private" },
		"allowlist not an account":   func(l *AWSMarketplaceListingConfig) { l.Allowlist = []string{"not-an-account"} },
		"unsupported pricing model":  func(l *AWSMarketplaceListingConfig) { l.Pricing.Model = "usage" },
		"no dimensions":              func(l *AWSMarketplaceListingConfig) { l.Pricing.Dimensions = nil },
		"bad dimension key": func(l *AWSMarketplaceListingConfig) {
			l.Pricing.Dimensions[0].Key = "Enterprise Tier"
		},
		"duplicate dimension key": func(l *AWSMarketplaceListingConfig) {
			l.Pricing.Dimensions = append(l.Pricing.Dimensions, l.Pricing.Dimensions[0])
		},
		"paid dimension": func(l *AWSMarketplaceListingConfig) {
			l.Pricing.Dimensions[0].Price12Month = 100
		},
	}
	for name, mutate := range cases {
		l := validMarketplaceListing()
		mutate(l)
		require.Error(t, l.Validate(), name)
	}
}

func TestAWSMarketplaceListingAcceptsHTTPSEULAAndPublic(t *testing.T) {
	l := validMarketplaceListing()
	l.EULA = "https://example.com/eula.pdf"
	l.Visibility = AWSMarketplaceListingVisibilityPublic
	l.Allowlist = nil
	require.NoError(t, l.Validate())
}

func TestAWSMarketplaceListingAcceptsS3LogoHosts(t *testing.T) {
	for _, logo := range []string{
		"https://acme-assets.s3.amazonaws.com/logo.png",
		"https://acme-assets.s3.us-west-2.amazonaws.com/logo.png",
		"https://acme-assets.s3-us-west-2.amazonaws.com/logo.png",
		"https://s3.amazonaws.com/acme-assets/logo.png",
		"https://s3.eu-central-1.amazonaws.com/acme-assets/logo.png",
	} {
		l := validMarketplaceListing()
		l.LogoURL = logo
		require.NoError(t, l.Validate(), logo)
	}
}

func TestAWSMarketplaceConfigValidatesListing(t *testing.T) {
	cfg := &AWSMarketplaceConfig{Listing: validMarketplaceListing()}
	require.NoError(t, cfg.Validate())

	cfg.Listing.Title = ""
	require.Error(t, cfg.Validate())
}
