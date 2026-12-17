package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	catalogtypes "github.com/aws/aws-sdk-go-v2/service/marketplacecatalog/types"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/apps/signals/marketplacelisting"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
	signaldb "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/db"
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
	s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(&app.Queue{
		OwnerID: a.ID, OwnerType: "apps", Name: queuenames.AppMarketplaceListingQueueName, MaxInFlight: 1, MaxDepth: 10,
		Workflow: signaldb.WorkflowRef{Namespace: "apps"},
	}).Error)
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

func (s *AppBundlesServiceTestSuite) listingSignals(appID string) []app.QueueSignal {
	var signals []app.QueueSignal
	s.Require().NoError(s.service.DB.WithContext(s.ctx).
		Joins("JOIN queues ON queues.id = queue_signals.queue_id").
		Where("queues.owner_id = ? AND queues.owner_type = ?", appID, "apps").
		Where(app.QueueSignal{Type: marketplacelisting.SignalType}).
		Order("queue_signals.created_at ASC").
		Find(&signals).Error)
	return signals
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

			queued := s.listingSignals(appID)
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
		want        int
	}{
		{name: "auto publish off", want: 0},
		{name: "auto publish on", autoPublish: true, want: 1},
	} {
		s.Run(tc.name, func() {
			mp := &app.AppAWSMarketplaceConfig{SellerCloudConnectionID: "cc-acme", SaaSProductID: "prod-acme", AutoPublishTemplates: tc.autoPublish}
			appID := s.seedListingApp(listingSetup{marketplace: mp})

			s.Require().NoError(marketplacelisting.EnqueueIfManaged(s.ctx, s.service.DB, s.service.AppBundlesService.queueClient, appID, mp.AppConfigID))

			s.Len(s.listingSignals(appID), tc.want)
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
	})

	rr := s.makeRequest(http.MethodPost, fmt.Sprintf("/v1/apps/%s/aws-marketplace/listing", appID), nil)
	s.NotEqual(http.StatusCreated, rr.Code, rr.Body.String())

	s.Empty(s.listingSignals(appID))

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

		s.Error(s.service.AppBundlesService.startListingCreate(s.ctx, catalog, listing, changes, newChangeSet(appID), nil))
		var kept app.AppAWSMarketplaceListing
		s.Require().NoError(s.service.DB.Where(app.AppAWSMarketplaceListing{AppID: appID}).First(&kept).Error)
		s.Equal(listing.ID, kept.ID)
		s.Empty(kept.CreateChangeSetID)

		cs := newChangeSet(appID)
		rev := &app.AppAWSMarketplaceTemplateRevision{OrgID: s.testOrg.ID, AppID: appID, Title: "Acme 2026-12-16", PackageHash: "abc"}
		s.Require().NoError(s.service.AppBundlesService.startListingCreate(s.ctx, catalog, &kept, changes, cs, rev))
		s.Require().Len(catalog.tokens, 2)
		s.Equal(catalog.tokens[0], catalog.tokens[1])

		var got app.AppAWSMarketplaceListing
		s.Require().NoError(s.service.DB.First(&got, "id = ?", listing.ID).Error)
		s.Equal(cs.ChangeSetID, got.CreateChangeSetID)
		var recorded app.AppAWSMarketplaceChangeSet
		s.Require().NoError(s.service.DB.Where(app.AppAWSMarketplaceChangeSet{AppID: appID, ChangeSetID: got.CreateChangeSetID}).First(&recorded).Error)
		s.Equal(listing.ID, recorded.EntityID)
		s.Equal(app.AWSMarketplaceChangeSetKindListingCreate, recorded.Kind)

		var revision app.AppAWSMarketplaceTemplateRevision
		s.Require().NoError(s.service.DB.Where(app.AppAWSMarketplaceTemplateRevision{AppID: appID}).First(&revision).Error)
		s.Equal(got.CreateChangeSetID, revision.ChangeSetID)
		s.Equal("Acme 2026-12-16", revision.Title)
	})

	s.Run("rejected create clears the listing", func() {
		appID := s.seedListingApp(listingSetup{})
		catalog := &startCatalog{errs: []error{fmt.Errorf("start: %w", &catalogtypes.ValidationException{Message: aws.String("bad logo")})}}
		listing := &app.AppAWSMarketplaceListing{OrgID: s.testOrg.ID, AppID: appID, Status: app.AWSMarketplaceListingStatusCreating}

		err := s.service.AppBundlesService.startListingCreate(s.ctx, catalog, listing, changes, newChangeSet(appID), nil)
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

func (s *AppBundlesServiceTestSuite) TestListingSignalsAreSerializedAndCoalescedPerApp() {
	seedAutoPublish := func() (string, string) {
		mp := &app.AppAWSMarketplaceConfig{SellerCloudConnectionID: "cc-acme", SaaSProductID: "prod-acme", AutoPublishTemplates: true}
		return s.seedListingApp(listingSetup{marketplace: mp}), mp.AppConfigID
	}
	sync := func(appID, configID string) {
		s.Require().NoError(marketplacelisting.EnqueueIfManaged(s.ctx, s.service.DB, s.service.AppBundlesService.queueClient, appID, configID))
	}
	start := func(qs app.QueueSignal) {
		s.Require().NoError(s.service.DB.Model(&app.QueueSignal{}).Where("id = ?", qs.ID).
			Update("status", app.NewCompositeStatus(s.ctx, app.StatusInProgress)).Error)
	}

	appID, configID := seedAutoPublish()
	otherID, otherConfigID := seedAutoPublish()

	sync(appID, configID)
	sync(appID, configID)
	sync(appID, configID)
	s.Len(s.listingSignals(appID), 1, "back-to-back syncs coalesce into one queued signal")

	sync(otherID, otherConfigID)
	s.Len(s.listingSignals(otherID), 1, "another app is not blocked by the first")
	s.Len(s.listingSignals(appID), 1)

	start(s.listingSignals(appID)[0])
	sync(appID, configID)
	sync(appID, configID)
	signals := s.listingSignals(appID)
	s.Require().Len(signals, 2, "a sync during a running signal queues one follow-up")
	s.Equal(app.StatusInProgress, signals[0].Status.Status)
	s.Equal(app.StatusQueued, signals[1].Status.Status)

	var q app.Queue
	s.Require().NoError(s.service.DB.Where(app.Queue{ID: signals[0].QueueID}).First(&q).Error)
	s.Equal(queuenames.AppMarketplaceListingQueueName, q.Name)
	s.Equal(1, q.MaxInFlight)
	s.Equal(signals[0].QueueID, signals[1].QueueID)

	s.Require().NoError(marketplacelisting.Enqueue(s.ctx, s.service.DB, s.service.AppBundlesService.queueClient, appID, "cs-create"))
	s.Len(s.listingSignals(appID), 3, "a signal waiting on a change set is never coalesced")
}

func (s *AppBundlesServiceTestSuite) TestStaleQueuedListingSignalDoesNotDropSyncs() {
	mp := &app.AppAWSMarketplaceConfig{SellerCloudConnectionID: "cc-acme", SaaSProductID: "prod-acme", AutoPublishTemplates: true}
	appID := s.seedListingApp(listingSetup{marketplace: mp})
	sync := func() {
		s.Require().NoError(marketplacelisting.EnqueueIfManaged(s.ctx, s.service.DB, s.service.AppBundlesService.queueClient, appID, mp.AppConfigID))
	}

	sync()
	signals := s.listingSignals(appID)
	s.Require().Len(signals, 1)
	s.Require().NoError(s.service.DB.Model(&app.QueueSignal{}).Where("id = ?", signals[0].ID).
		Update("created_at", time.Now().Add(-16*time.Minute)).Error)

	sync()
	signals = s.listingSignals(appID)
	s.Require().Len(signals, 2, "a queued signal older than the freshness bound no longer suppresses a sync")
	s.Equal(app.StatusQueued, signals[1].Status.Status)

	sync()
	s.Len(s.listingSignals(appID), 2, "the fresh queued signal still coalesces later syncs")

	s.Error(marketplacelisting.Enqueue(s.ctx, s.service.DB, s.service.AppBundlesService.queueClient, "", ""))
	s.Error(marketplacelisting.EnqueueIfManaged(s.ctx, s.service.DB, s.service.AppBundlesService.queueClient, appID, ""))
}

func (s *AppBundlesServiceTestSuite) TestGetAppAWSMarketplaceListingExpectedURLs() {
	plane := awsmarketplace.PlaneDeliveryURLs(s.service.AppBundlesService.cfg.MarketplacePublicBaseURL())
	const vendorSetup, vendorLaunch = "https://app.acme.example.com/marketplace/setup", "https://app.acme.example.com/marketplace/launch"

	cases := map[string]struct {
		setup  string
		launch string
		want   awsmarketplace.DeliveryURLs
	}{
		"plane":  {want: plane},
		"vendor": {setup: vendorSetup, launch: vendorLaunch, want: awsmarketplace.DeliveryURLs{FulfillmentURL: vendorSetup, LaunchURL: vendorLaunch}},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			appID := s.seedListingApp(listingSetup{
				marketplace: &app.AppAWSMarketplaceConfig{
					SellerCloudConnectionID: "cc-missing",
					SaaSProductID:           "prod-acme",
					FulfillmentURL:          tc.setup,
					LaunchURL:               tc.launch,
				},
			})

			rr := s.makeRequest(http.MethodGet, fmt.Sprintf("/v1/apps/%s/aws-marketplace/listing", appID), nil)
			s.Require().Equal(http.StatusOK, rr.Code, rr.Body.String())

			var got AWSMarketplaceListing
			s.Require().NoError(json.Unmarshal(rr.Body.Bytes(), &got))
			s.Equal(tc.want.FulfillmentURL, got.ExpectedFulfillmentURL)
			s.Equal(tc.want.LaunchURL, got.ExpectedLaunchURL)
		})
	}
}
