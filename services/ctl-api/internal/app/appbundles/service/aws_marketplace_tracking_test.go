package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/smithy-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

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

func TestApplyMarketplaceEntityVendorURLs(t *testing.T) {
	const vendorSetup, vendorLaunch = "https://app.acme.example.com/marketplace/setup", "https://app.acme.example.com/marketplace/launch"
	vendorURLs := awsmarketplace.DeliveryURLs{FulfillmentURL: vendorSetup, LaunchURL: vendorLaunch}

	entity := map[string]any{
		"Description": map[string]any{"ProductTitle": "Acme Enterprise", "Visibility": "Limited"},
		"Versions": []any{map[string]any{"DeliveryOptions": []any{
			map[string]any{"Id": "do-plain", "Type": "SoftwareRegistration", "Visibility": "Public", "FulfillmentUrl": vendorSetup},
			map[string]any{
				"Id": "do-quicklaunch", "Type": "SoftwareRegistration", "Visibility": "Limited",
				"FulfillmentUrl":      vendorSetup,
				"LaunchUrl":           vendorLaunch,
				"DeploymentTemplates": []any{map[string]any{"Title": "Acme install", "TemplateUrl": "https://awsmp-cft.s3.amazonaws.com/abc/template.json"}},
			},
		}}},
	}
	out := &AWSMarketplaceListing{}
	applyMarketplaceEntity(out, entity, vendorURLs)
	assert.Empty(t, out.Drift)

	planeOut := &AWSMarketplaceListing{}
	applyMarketplaceEntity(planeOut, entity, awsmarketplace.PlaneDeliveryURLs("https://api.acme.example.com"))
	assert.Len(t, planeOut.Drift, 3)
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
		"failed managed listing with a later succeeded template change set": {
			listing: AWSMarketplaceListing{
				SaaSProductID:   "prod-acme",
				Visibility:      "Limited",
				ManagedListing:  &app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusFailed, StatusDescription: "AWS Marketplace rejected change set cs-update."},
				LatestChangeSet: &app.AppAWSMarketplaceChangeSet{Kind: app.AWSMarketplaceChangeSetKindQuickLaunchTemplate, Status: app.AWSMarketplaceChangeSetStatusSucceeded},
			},
			want: AWSMarketplaceListingStatusFailed,
		},
		"failed managed listing without a description": {
			listing: AWSMarketplaceListing{SaaSProductID: "prod-acme", Visibility: "Limited", ManagedListing: &app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusFailed}},
			want:    AWSMarketplaceListingStatusFailed,
		},
		"in flight change set over failed managed listing": {
			listing: AWSMarketplaceListing{
				SaaSProductID:   "prod-acme",
				ManagedListing:  &app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusFailed},
				LatestChangeSet: &app.AppAWSMarketplaceChangeSet{Status: app.AWSMarketplaceChangeSetStatusApplying},
			},
			want: AWSMarketplaceListingStatusInProgress,
		},
		"healthy managed listing falls back to visibility": {
			listing: AWSMarketplaceListing{SaaSProductID: "prod-acme", Visibility: "Limited", ManagedListing: &app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusLimited}},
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

	_, desc := marketplaceListingStatus(&AWSMarketplaceListing{
		SaaSProductID:  "prod-acme",
		ManagedListing: &app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusFailed, StatusDescription: "AWS Marketplace rejected change set cs-update."},
	})
	assert.Equal(t, "AWS Marketplace rejected change set cs-update.", desc)
}

func TestChangeSetStatusFromAWS(t *testing.T) {
	assert.Equal(t, app.AWSMarketplaceChangeSetStatusPreparing, app.AWSMarketplaceChangeSetStatusFromAWS("PREPARING"))
	assert.True(t, app.AWSMarketplaceChangeSetStatusFromAWS("SUCCEEDED").Terminal())
	assert.True(t, app.AWSMarketplaceChangeSetStatusFromAWS("CANCELLED").Terminal())
	assert.False(t, app.AWSMarketplaceChangeSetStatusFromAWS("APPLYING").Terminal())
}

func TestSellerConnectionProblem(t *testing.T) {
	verified := app.CloudConnection{Platform: app.CloudPlatformAWS, Preset: app.CloudConnectionPresetAWSMarketplaceSeller, Status: app.CloudConnectionStatusVerified}
	tests := map[string]struct {
		lookupErr error
		conn      app.CloudConnection
		want      string
	}{
		"usable":       {conn: verified},
		"missing":      {lookupErr: gorm.ErrRecordNotFound, want: "does not exist"},
		"wrong preset": {conn: app.CloudConnection{Platform: app.CloudPlatformAWS, Status: app.CloudConnectionStatusVerified}, want: "not an aws-marketplace-seller"},
		"unverified":   {conn: app.CloudConnection{Platform: app.CloudPlatformAWS, Preset: app.CloudConnectionPresetAWSMarketplaceSeller}, want: "not verified"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := sellerConnectionProblem(tc.lookupErr, &tc.conn)
			if tc.want == "" {
				assert.Empty(t, got)
				return
			}
			assert.Contains(t, got, tc.want)
		})
	}
}

func TestMarketplaceLiveError(t *testing.T) {
	awsErr := fmt.Errorf("unable to assume seller role: %w", &smithy.GenericAPIError{
		Code:    "AccessDenied",
		Message: "not authorized, token eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiJhY21lIn0.c2lnbmF0dXJl",
	})
	assert.True(t, isUpstreamError(awsErr))
	msg := marketplaceAWSErrorMessage(awsErr)
	assert.True(t, strings.HasPrefix(msg, "AccessDenied: not authorized"), msg)
	assert.NotContains(t, msg, "eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiJhY21lIn0.c2lnbmF0dXJl")
	assert.NotContains(t, msg, "Verification failed")

	assert.True(t, isUpstreamError(fmt.Errorf("read: %w", context.DeadlineExceeded)))
	assert.False(t, isUpstreamError(errors.New("unable to get seller cloud connection: pq: connection refused")))
	assert.False(t, isUpstreamError(errors.New("unable to sign oidc token")))
}

func TestHTTPSURLOrEmpty(t *testing.T) {
	assert.Equal(t, "https://acme-pkg.s3.us-east-1.amazonaws.com/pkg/abc/template.json", httpsURLOrEmpty("https://acme-pkg.s3.us-east-1.amazonaws.com/pkg/abc/template.json"))
	assert.Empty(t, httpsURLOrEmpty("javascript:alert(1)"))
	assert.Empty(t, httpsURLOrEmpty("http://acme-pkg.s3.amazonaws.com/x"))
	assert.Empty(t, httpsURLOrEmpty("https:///x"))
	assert.Empty(t, httpsURLOrEmpty(""))
}
