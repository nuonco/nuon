package service

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func listingTestConfig(visibility string) *config.AWSMarketplaceListingConfig {
	return &config.AWSMarketplaceListingConfig{
		Title:            "Acme Enterprise",
		ShortDescription: "Acme in your AWS account.",
		LongDescription:  "Acme runs in the buyer's AWS account.",
		LogoURL:          "https://example.com/logo.png",
		Highlights:       []string{"Runs in your account"},
		Categories:       []string{"Infrastructure Software"},
		Visibility:       visibility,
		Pricing: config.AWSMarketplaceListingPricing{
			Model:      "contract",
			Dimensions: []config.AWSMarketplaceListingPricingDimension{{Key: "installs", Name: "Installs", Unit: "Units"}},
		},
	}
}

type listingSetup struct {
	marketplace *app.AppAWSMarketplaceConfig
	listing     *app.AppAWSMarketplaceListing
}

func (s *AppBundlesServiceTestSuite) seedListingApp(setup listingSetup) string {
	a := s.service.Seeder.CreateApp(s.ctx, s.T())
	cfg := s.service.Seeder.CreateBareAppConfig(s.ctx, s.T(), a.ID)
	if setup.marketplace != nil {
		setup.marketplace.AppID, setup.marketplace.AppConfigID = a.ID, cfg.ID
		s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(setup.marketplace).Error)
	}
	if setup.listing != nil {
		setup.listing.AppID = a.ID
		s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(setup.listing).Error)
	}
	return a.ID
}

func (s *AppBundlesServiceTestSuite) TestCreateAppAWSMarketplaceListing() {
	sellerConfig := func(mutate func(*app.AppAWSMarketplaceConfig)) *app.AppAWSMarketplaceConfig {
		mp := &app.AppAWSMarketplaceConfig{
			SellerCloudConnectionID: "cc-acme",
			PackageBucketName:       "acme-marketplace-packages",
			Listing:                 listingTestConfig(config.AWSMarketplaceListingVisibilityLimited),
		}
		if mutate != nil {
			mutate(mp)
		}
		return mp
	}

	cases := []struct {
		name       string
		setup      listingSetup
		wantStatus int
		wantError  string
	}{
		{
			name:       "no seller config",
			wantStatus: http.StatusBadRequest,
			wantError:  "seller connection",
		},
		{
			name:       "no listing block",
			setup:      listingSetup{marketplace: sellerConfig(func(mp *app.AppAWSMarketplaceConfig) { mp.Listing = nil })},
			wantStatus: http.StatusBadRequest,
			wantError:  "aws_marketplace.listing block",
		},
		{
			name:       "no package bucket",
			setup:      listingSetup{marketplace: sellerConfig(func(mp *app.AppAWSMarketplaceConfig) { mp.PackageBucketName = "" })},
			wantStatus: http.StatusBadRequest,
			wantError:  "package_bucket_name",
		},
		{
			name:       "config sells an existing product",
			setup:      listingSetup{marketplace: sellerConfig(func(mp *app.AppAWSMarketplaceConfig) { mp.SaaSProductID = "prod-existing" })},
			wantStatus: http.StatusBadRequest,
			wantError:  "prod-existing",
		},
		{
			name: "listing product already created",
			setup: listingSetup{
				marketplace: sellerConfig(nil),
				listing:     &app.AppAWSMarketplaceListing{SaaSProductID: "prod-acme", Status: app.AWSMarketplaceListingStatusLimited},
			},
			wantStatus: http.StatusBadRequest,
			wantError:  "prod-acme",
		},
		{
			name: "create already running",
			setup: listingSetup{
				marketplace: sellerConfig(nil),
				listing:     &app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusCreating, CreateChangeSetID: "cs-create"},
			},
			wantStatus: http.StatusCreated,
		},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			appID := s.seedListingApp(tc.setup)
			rr := s.makeRequest(http.MethodPost, fmt.Sprintf("/v1/apps/%s/aws-marketplace/listing", appID), nil)
			if !s.Equal(tc.wantStatus, rr.Code) {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
				return
			}
			if tc.wantError != "" {
				s.Contains(rr.Body.String(), tc.wantError)
				return
			}

			var got app.AppAWSMarketplaceListing
			s.Require().NoError(json.Unmarshal(rr.Body.Bytes(), &got))
			s.Equal(tc.setup.listing.ID, got.ID)
			s.Equal("cs-create", got.CreateChangeSetID)

			var count int64
			s.Require().NoError(s.service.DB.Model(&app.AppAWSMarketplaceListing{}).Where(app.AppAWSMarketplaceListing{AppID: appID}).Count(&count).Error)
			s.Equal(int64(1), count)
		})
	}
}

func (s *AppBundlesServiceTestSuite) TestPublishAppAWSMarketplaceListing() {
	cases := []struct {
		name       string
		setup      listingSetup
		wantStatus int
		wantError  string
	}{
		{
			name:       "no listing",
			setup:      listingSetup{marketplace: &app.AppAWSMarketplaceConfig{SellerCloudConnectionID: "cc-acme", Listing: listingTestConfig(config.AWSMarketplaceListingVisibilityPublic)}},
			wantStatus: http.StatusBadRequest,
			wantError:  "nuon marketplace listing create",
		},
		{
			name: "listing still creating",
			setup: listingSetup{
				marketplace: &app.AppAWSMarketplaceConfig{SellerCloudConnectionID: "cc-acme", Listing: listingTestConfig(config.AWSMarketplaceListingVisibilityPublic)},
				listing:     &app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusCreating},
			},
			wantStatus: http.StatusBadRequest,
			wantError:  "nuon marketplace listing create",
		},
		{
			name: "config visibility is limited",
			setup: listingSetup{
				marketplace: &app.AppAWSMarketplaceConfig{SellerCloudConnectionID: "cc-acme", Listing: listingTestConfig(config.AWSMarketplaceListingVisibilityLimited)},
				listing:     &app.AppAWSMarketplaceListing{SaaSProductID: "prod-acme", Status: app.AWSMarketplaceListingStatusLimited},
			},
			wantStatus: http.StatusBadRequest,
			wantError:  `visibility = \"public\"`,
		},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			appID := s.seedListingApp(tc.setup)
			rr := s.makeRequest(http.MethodPost, fmt.Sprintf("/v1/apps/%s/aws-marketplace/listing/publish", appID), nil)
			if !s.Equal(tc.wantStatus, rr.Code) {
				s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
				return
			}
			s.Contains(rr.Body.String(), tc.wantError)

			if tc.setup.listing != nil {
				var got app.AppAWSMarketplaceListing
				s.Require().NoError(s.service.DB.First(&got, "id = ?", tc.setup.listing.ID).Error)
				s.False(got.PublishRequested)
			}
		})
	}
}
