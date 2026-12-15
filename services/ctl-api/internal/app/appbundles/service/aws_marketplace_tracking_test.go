package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
)

const trackingEntityFixture = `{
  "Description": {"ProductTitle": "Acme Enterprise", "Visibility": "Limited"},
  "Versions": [{
    "DeliveryOptions": [
      {"Id": "do-plain", "Type": "SoftwareRegistration", "Visibility": "Public", "FulfillmentUrl": "https://api.stage.example.com/v1/aws-marketplace/fulfillment"},
      {
        "Id": "do-quicklaunch",
        "Type": "SoftwareRegistration",
        "Visibility": "Limited",
        "FulfillmentUrl": "https://api.acme.example.com/v1/aws-marketplace/fulfillment",
        "LaunchUrl": "https://api.acme.example.com/v1/aws-marketplace/launch",
        "DeploymentTemplates": [{"Title": "Acme install", "TemplateUrl": "https://awsmp-cft.s3.amazonaws.com/abc/template.json"}]
      }
    ]
  }]
}`

func TestApplyMarketplaceEntity(t *testing.T) {
	var entity map[string]any
	require.NoError(t, json.Unmarshal([]byte(trackingEntityFixture), &entity))
	urls := awsmarketplace.PlaneDeliveryURLs("https://api.acme.example.com")
	out := &AWSMarketplaceListing{}
	applyMarketplaceEntity(out, entity, urls)

	assert.Equal(t, "Acme Enterprise", out.ProductTitle)
	assert.Equal(t, "Limited", out.Visibility)
	require.Len(t, out.DeliveryOptions, 2)
	assert.False(t, out.DeliveryOptions[0].QuickLaunch)
	assert.True(t, out.DeliveryOptions[1].QuickLaunch)
	assert.Equal(t, "Acme install", out.DeliveryOptions[1].Title)
	assert.Equal(t, "https://awsmp-cft.s3.amazonaws.com/abc/template.json", out.DeliveryOptions[1].TemplateURL)
	assert.Equal(t, []AWSMarketplaceDrift{{
		DeliveryOptionID: "do-plain",
		Field:            "fulfillment_url",
		Expected:         urls.FulfillmentURL,
		Live:             "https://api.stage.example.com/v1/aws-marketplace/fulfillment",
	}}, out.Drift)
}

func TestMarketplaceListingStatus(t *testing.T) {
	cases := map[string]struct {
		listing AWSMarketplaceListing
		want    AWSMarketplaceListingStatus
	}{
		"in flight change set wins": {
			listing: AWSMarketplaceListing{SaaSProductID: "prod-acme", Visibility: "Public", LatestChangeSet: &app.AppAWSMarketplaceChangeSet{Status: app.AWSMarketplaceChangeSetStatusApplying}},
			want:    AWSMarketplaceListingStatusInProgress,
		},
		"in flight create before a product exists": {
			listing: AWSMarketplaceListing{LatestChangeSet: &app.AppAWSMarketplaceChangeSet{Status: app.AWSMarketplaceChangeSetStatusApplying}},
			want:    AWSMarketplaceListingStatusInProgress,
		},
		"failed change set": {
			listing: AWSMarketplaceListing{SaaSProductID: "prod-acme", Visibility: "Limited", LatestChangeSet: &app.AppAWSMarketplaceChangeSet{Status: app.AWSMarketplaceChangeSetStatusFailed}},
			want:    AWSMarketplaceListingStatusFailed,
		},
		"succeeded falls back to visibility": {
			listing: AWSMarketplaceListing{SaaSProductID: "prod-acme", Visibility: "Limited", LatestChangeSet: &app.AppAWSMarketplaceChangeSet{Status: app.AWSMarketplaceChangeSetStatusSucceeded}},
			want:    AWSMarketplaceListingStatusLimited,
		},
		"public":      {listing: AWSMarketplaceListing{SaaSProductID: "prod-acme", Visibility: "Public"}, want: AWSMarketplaceListingStatusPublic},
		"restricted":  {listing: AWSMarketplaceListing{SaaSProductID: "prod-acme", Visibility: "Restricted"}, want: AWSMarketplaceListingStatusRestricted},
		"unreadable":  {listing: AWSMarketplaceListing{SaaSProductID: "prod-acme", LiveError: "access denied"}, want: AWSMarketplaceListingStatusUnknown},
		"not created": {listing: AWSMarketplaceListing{}, want: AWSMarketplaceListingStatusNotCreated},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, desc := marketplaceListingStatus(&tc.listing)
			assert.Equal(t, tc.want, got)
			if got != AWSMarketplaceListingStatusUnknown || tc.listing.LiveError != "" {
				assert.NotEmpty(t, desc)
			}
		})
	}
}

func TestChangeSetStatusFromAWS(t *testing.T) {
	assert.Equal(t, app.AWSMarketplaceChangeSetStatusPreparing, app.AWSMarketplaceChangeSetStatusFromAWS("PREPARING"))
	assert.True(t, app.AWSMarketplaceChangeSetStatusFromAWS("SUCCEEDED").Terminal())
	assert.True(t, app.AWSMarketplaceChangeSetStatusFromAWS("CANCELLED").Terminal())
	assert.False(t, app.AWSMarketplaceChangeSetStatusFromAWS("APPLYING").Terminal())
}
