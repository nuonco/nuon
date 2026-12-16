package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/aws/aws-sdk-go-v2/aws"
	catalogtypes "github.com/aws/aws-sdk-go-v2/service/marketplacecatalog/types"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/apps/signals/marketplacelisting"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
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
	queue       bool
}

func (s *AppBundlesServiceTestSuite) seedListingApp(setup listingSetup) string {
	a := s.service.Seeder.CreateApp(s.ctx, s.T())
	cfg := s.service.Seeder.CreateBareAppConfig(s.ctx, s.T(), a.ID)
	if setup.queue {
		s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(&app.Queue{
			OwnerID: a.ID, OwnerType: "apps", Name: queuenames.AppSignalsQueueName,
		}).Error)
	}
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
			name: "create already running without a queue to resume it",
			setup: listingSetup{
				marketplace: sellerConfig(nil),
				listing:     &app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusCreating, CreateChangeSetID: "cs-create"},
			},
			wantStatus: http.StatusNotFound,
			wantError:  "unable to get app queue",
		},
		{
			name: "create already running",
			setup: listingSetup{
				marketplace: sellerConfig(nil),
				listing:     &app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusCreating, CreateChangeSetID: "cs-create"},
				queue:       true,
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

			var q app.Queue
			s.Require().NoError(s.service.DB.Where(app.Queue{OwnerID: appID, OwnerType: "apps"}).First(&q).Error)
			var queued []app.QueueSignal
			s.Require().NoError(s.service.DB.Where(app.QueueSignal{QueueID: q.ID, Type: marketplacelisting.SignalType}).Find(&queued).Error)
			s.Require().Len(queued, 1)
			signal, ok := queued[0].Signal.Signal.(*marketplacelisting.Signal)
			s.Require().True(ok, "%T", queued[0].Signal.Signal)
			s.Equal("cs-create", signal.ChangeSetID)
		})
	}
}

func (s *AppBundlesServiceTestSuite) TestEnqueueAfterSyncForAutoPublish() {
	for _, tc := range []struct {
		name        string
		autoPublish bool
		want        int64
	}{
		{name: "auto publish off", want: 0},
		{name: "auto publish on", autoPublish: true, want: 1},
	} {
		s.Run(tc.name, func() {
			mp := &app.AppAWSMarketplaceConfig{SellerCloudConnectionID: "cc-acme", SaaSProductID: "prod-acme", AutoPublishTemplates: tc.autoPublish}
			appID := s.seedListingApp(listingSetup{marketplace: mp, queue: true})

			s.Require().NoError(marketplacelisting.EnqueueIfManaged(s.ctx, s.service.DB, s.service.AppBundlesService.queueClient, appID, mp.AppConfigID))

			var q app.Queue
			s.Require().NoError(s.service.DB.Where(app.Queue{OwnerID: appID, OwnerType: "apps"}).First(&q).Error)
			var queued int64
			s.Require().NoError(s.service.DB.Model(&app.QueueSignal{}).Where(app.QueueSignal{QueueID: q.ID, Type: marketplacelisting.SignalType}).Count(&queued).Error)
			s.Equal(tc.want, queued)
		})
	}
}

func (s *AppBundlesServiceTestSuite) TestCreateAppAWSMarketplaceListingOrphanedCreate() {
	orphan := &app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusCreating}
	appID := s.seedListingApp(listingSetup{
		marketplace: &app.AppAWSMarketplaceConfig{
			SellerCloudConnectionID: "cc-acme",
			PackageBucketName:       "acme-marketplace-packages",
			Listing:                 listingTestConfig(config.AWSMarketplaceListingVisibilityLimited),
		},
		listing: orphan,
		queue:   true,
	})

	rr := s.makeRequest(http.MethodPost, fmt.Sprintf("/v1/apps/%s/aws-marketplace/listing", appID), nil)
	s.NotEqual(http.StatusCreated, rr.Code, rr.Body.String())

	var q app.Queue
	s.Require().NoError(s.service.DB.Where(app.Queue{OwnerID: appID, OwnerType: "apps"}).First(&q).Error)
	var queued int64
	s.Require().NoError(s.service.DB.Model(&app.QueueSignal{}).Where(app.QueueSignal{QueueID: q.ID, Type: marketplacelisting.SignalType}).Count(&queued).Error)
	s.Zero(queued)

	var got app.AppAWSMarketplaceListing
	s.Require().NoError(s.service.DB.Where(app.AppAWSMarketplaceListing{AppID: appID}).First(&got).Error)
	s.Equal(orphan.ID, got.ID)
}

type startCatalog struct {
	awsmarketplace.CatalogClient
	tokens []string
	errs   []error
}

func (c *startCatalog) StartChangeSet(_ context.Context, _, token string, _ []awsmarketplace.Change) (string, error) {
	c.tokens = append(c.tokens, token)
	if len(c.errs) > 0 {
		err := c.errs[0]
		c.errs = c.errs[1:]
		if err != nil {
			return "", err
		}
	}
	return "cs-" + token[len(token)-12:], nil
}

func (s *AppBundlesServiceTestSuite) TestStartListingCreate() {
	changes := []awsmarketplace.Change{{ChangeType: "CreateProduct", EntityType: "SaaSProduct@1.0"}}
	newChangeSet := func(appID string) *app.AppAWSMarketplaceChangeSet {
		return &app.AppAWSMarketplaceChangeSet{OrgID: s.testOrg.ID, AppID: appID, Name: "nuon-listing-create-" + appID, Kind: app.AWSMarketplaceChangeSetKindListingCreate}
	}

	s.Run("retry after a lost response reuses the request token", func() {
		appID := s.seedListingApp(listingSetup{})
		catalog := &startCatalog{errs: []error{errors.New("connection reset")}}
		listing := &app.AppAWSMarketplaceListing{OrgID: s.testOrg.ID, AppID: appID, Status: app.AWSMarketplaceListingStatusCreating}

		s.Error(s.service.AppBundlesService.startListingCreate(s.ctx, catalog, listing, changes, newChangeSet(appID)))
		var kept app.AppAWSMarketplaceListing
		s.Require().NoError(s.service.DB.Where(app.AppAWSMarketplaceListing{AppID: appID}).First(&kept).Error)
		s.Equal(listing.ID, kept.ID)
		s.Empty(kept.CreateChangeSetID)

		cs := newChangeSet(appID)
		s.Require().NoError(s.service.AppBundlesService.startListingCreate(s.ctx, catalog, &kept, changes, cs))
		s.Require().Len(catalog.tokens, 2)
		s.Equal(catalog.tokens[0], catalog.tokens[1])

		var got app.AppAWSMarketplaceListing
		s.Require().NoError(s.service.DB.First(&got, "id = ?", listing.ID).Error)
		s.Equal(cs.ChangeSetID, got.CreateChangeSetID)
		var recorded app.AppAWSMarketplaceChangeSet
		s.Require().NoError(s.service.DB.Where(app.AppAWSMarketplaceChangeSet{AppID: appID, ChangeSetID: got.CreateChangeSetID}).First(&recorded).Error)
		s.Equal(listing.ID, recorded.EntityID)
		s.Equal(app.AWSMarketplaceChangeSetKindListingCreate, recorded.Kind)
	})

	s.Run("rejected create clears the listing", func() {
		appID := s.seedListingApp(listingSetup{})
		catalog := &startCatalog{errs: []error{fmt.Errorf("start: %w", &catalogtypes.ValidationException{Message: aws.String("bad logo")})}}
		listing := &app.AppAWSMarketplaceListing{OrgID: s.testOrg.ID, AppID: appID, Status: app.AWSMarketplaceListingStatusCreating}

		err := s.service.AppBundlesService.startListingCreate(s.ctx, catalog, listing, changes, newChangeSet(appID))
		var userErr stderr.ErrUser
		s.Require().ErrorAs(err, &userErr)
		var count int64
		s.Require().NoError(s.service.DB.Model(&app.AppAWSMarketplaceListing{}).Where(app.AppAWSMarketplaceListing{AppID: appID}).Count(&count).Error)
		s.Zero(count)
	})
}

func (s *AppBundlesServiceTestSuite) TestSettleListingChangeSetsFromChangeSetRead() {
	appID := s.seedListingApp(listingSetup{
		listing: &app.AppAWSMarketplaceListing{
			OrgID: s.testOrg.ID, SaaSProductID: "prod-acme", Status: app.AWSMarketplaceListingStatusAwaitingReview, PublishRequested: true,
		},
	})
	cs := &app.AppAWSMarketplaceChangeSet{
		OrgID: s.testOrg.ID, AppID: appID, ChangeSetID: "cs-publish-" + appID, EntityID: "prod-acme",
		Kind: app.AWSMarketplaceChangeSetKindListingPublish, Status: app.AWSMarketplaceChangeSetStatusSucceeded,
	}
	s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(cs).Error)
	s.True(unsettledListingChangeSet(cs))

	s.service.AppBundlesService.settleListingChangeSets(s.ctx, &describeOnlyCatalog{}, appID)

	var got app.AppAWSMarketplaceListing
	s.Require().NoError(s.service.DB.Where(app.AppAWSMarketplaceListing{AppID: appID}).First(&got).Error)
	s.Equal(app.AWSMarketplaceListingStatusPublic, got.Status)
	s.False(got.PublishRequested)
	var settled app.AppAWSMarketplaceChangeSet
	s.Require().NoError(s.service.DB.First(&settled, "id = ?", cs.ID).Error)
	s.NotNil(settled.SettledAt)
	s.False(unsettledListingChangeSet(&settled))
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
