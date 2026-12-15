package listings_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	catalogtypes "github.com/aws/aws-sdk-go-v2/service/marketplacecatalog/types"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	"github.com/nuonco/nuon/services/ctl-api/tests"
	"github.com/nuonco/nuon/services/ctl-api/tests/testseed"
)

type fakeStart struct {
	name    string
	token   string
	changes []awsmarketplace.Change
}

type fakeCatalog struct {
	startErr   error
	started    []fakeStart
	changeSets map[string]*awsmarketplace.ChangeSet
	entities   map[string]map[string]any
	revision   string
}

func newFakeCatalog() *fakeCatalog {
	return &fakeCatalog{changeSets: map[string]*awsmarketplace.ChangeSet{}, entities: map[string]map[string]any{}, revision: "rev-1"}
}

func (f *fakeCatalog) StartChangeSet(_ context.Context, name, token string, changes []awsmarketplace.Change) (string, error) {
	if f.startErr != nil {
		return "", f.startErr
	}
	f.started = append(f.started, fakeStart{name: name, token: token, changes: changes})
	id := fmt.Sprintf("cs-%d-%d", time.Now().UnixNano(), len(f.started))
	f.changeSets[id] = &awsmarketplace.ChangeSet{ID: id, Status: "APPLYING"}
	return id, nil
}

func (f *fakeCatalog) DescribeChangeSet(_ context.Context, id string) (*awsmarketplace.ChangeSet, error) {
	cs, ok := f.changeSets[id]
	if !ok {
		return nil, fmt.Errorf("change set %s not found", id)
	}
	return cs, nil
}

func (f *fakeCatalog) DescribeEntity(ctx context.Context, id string) (map[string]any, error) {
	e, _, err := f.DescribeEntityRevision(ctx, id)
	return e, err
}

func (f *fakeCatalog) DescribeEntityRevision(_ context.Context, id string) (map[string]any, string, error) {
	e, ok := f.entities[id]
	if !ok {
		return nil, "", fmt.Errorf("entity %s not found", id)
	}
	return e, f.revision, nil
}

type reconcileDeps struct {
	fx.In

	DB     *gorm.DB `name:"psql"`
	L      *zap.Logger
	Seeder *testseed.Seeder
}

type ReconcileTestSuite struct {
	tests.BaseDBTestSuite

	app  *fxtest.App
	deps reconcileDeps
}

func TestReconcileSuite(t *testing.T) {
	tests.SkipIfNotIntegration(t)
	suite.Run(t, new(ReconcileTestSuite))
}

func (s *ReconcileTestSuite) SetupSuite() {
	s.BaseDBTestSuite.SetupSuite()
	s.app = fxtest.New(s.T(), append(tests.CtlApiFXOptions(s.T()), fx.Populate(&s.deps))...)
	s.app.RequireStart()
	s.SetDB(s.deps.DB)
}

func (s *ReconcileTestSuite) TearDownSuite() {
	s.app.RequireStop()
}

var urls = awsmarketplace.PlaneDeliveryURLs("https://api.acme.example.com")

func listingConfig() *config.AWSMarketplaceListingConfig {
	return &config.AWSMarketplaceListingConfig{
		Title:            "Acme Enterprise",
		ShortDescription: "Acme in your AWS account.",
		LongDescription:  "Acme runs in the buyer's AWS account.",
		LogoURL:          "https://example.com/logo.png",
		Highlights:       []string{"Runs in your account"},
		Categories:       []string{"Infrastructure Software"},
		Support:          "support@example.com",
		Visibility:       config.AWSMarketplaceListingVisibilityLimited,
		Allowlist:        []string{"111111111111"},
		Pricing: config.AWSMarketplaceListingPricing{
			Model:      "contract",
			Dimensions: []config.AWSMarketplaceListingPricingDimension{{Key: "installs", Name: "Installs", Unit: "Units"}},
		},
	}
}

// liveProduct is the product AWS reports once every listing change is applied.
func liveProduct(l *config.AWSMarketplaceListingConfig, visibility string) map[string]any {
	accounts := []any{}
	for _, a := range l.Allowlist {
		accounts = append(accounts, a)
	}
	anys := func(in []string) []any {
		out := []any{}
		for _, s := range in {
			out = append(out, s)
		}
		return out
	}
	return map[string]any{
		"Description": map[string]any{
			"ProductTitle":     l.Title,
			"ShortDescription": l.ShortDescription,
			"LongDescription":  l.LongDescription,
			"Highlights":       anys(l.Highlights),
			"Categories":       anys(l.Categories),
			"Visibility":       visibility,
		},
		"SupportInformation": map[string]any{"Description": l.Support},
		"Targeting":          map[string]any{"PositiveTargeting": map[string]any{"BuyerAccounts": accounts}},
		"Dimensions":         []any{map[string]any{"Key": "installs", "Name": "Installs", "Unit": "Units"}},
		"Versions": []any{map[string]any{"DeliveryOptions": []any{
			map[string]any{"Id": "do-plain", "Type": "SoftwareRegistration", "Visibility": "Public", "FulfillmentUrl": urls.FulfillmentURL},
			map[string]any{
				"Id": "do-ql", "Type": "SoftwareRegistration", "Visibility": "Limited",
				"FulfillmentUrl":      urls.FulfillmentURL,
				"QuickLaunchEnabled":  true,
				"Targeting":           map[string]any{"PositiveTargeting": map[string]any{"BuyerAccounts": accounts}},
				"DeploymentTemplates": []any{map[string]any{"TemplateUrl": "https://awsmp-cft.s3.amazonaws.com/abc/template.json"}},
			},
		}}},
	}
}

func liveOffer() map[string]any {
	return map[string]any{"Terms": []any{map[string]any{"Type": "LegalTerm", "Documents": []any{map[string]any{"Type": "StandardEula", "Version": "2022-07-14"}}}}}
}

type fixture struct {
	ctx     context.Context
	appID   string
	mp      *app.AppAWSMarketplaceConfig
	listing *app.AppAWSMarketplaceListing
	catalog *fakeCatalog
	deps    listings.ReconcileDeps
}

// newFixture seeds an app with a synced aws_marketplace config and a listing.
// A listing with a product has a matching live product and offer in the fake.
func (s *ReconcileTestSuite) newFixture(l *config.AWSMarketplaceListingConfig, listing app.AppAWSMarketplaceListing) *fixture {
	t := s.T()
	ctx, _ := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	a := s.deps.Seeder.CreateApp(ctx, t)
	cfg := s.deps.Seeder.CreateBareAppConfig(ctx, t, a.ID)

	mp := &app.AppAWSMarketplaceConfig{OrgID: org.ID, AppID: a.ID, AppConfigID: cfg.ID, SellerCloudConnectionID: "cc-acme", Listing: l}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(mp).Error)

	listing.OrgID, listing.AppID = org.ID, a.ID
	if listing.AppliedLogoURL == "" {
		listing.AppliedLogoURL = l.LogoURL
	}
	if listing.AppliedEULA == "" {
		listing.AppliedEULA = awsmarketplace.StandardEULA
	}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(&listing).Error)

	catalog := newFakeCatalog()
	if listing.SaaSProductID != "" {
		catalog.entities[listing.SaaSProductID] = liveProduct(l, awsmarketplace.ProductVisibilityLimited)
	}
	if listing.OfferID != "" {
		catalog.entities[listing.OfferID] = liveOffer()
	}
	return &fixture{
		ctx: ctx, appID: a.ID, mp: mp, listing: &listing, catalog: catalog,
		deps: listings.ReconcileDeps{
			DB: s.deps.DB, L: s.deps.L, URLs: urls,
			Catalog: func(context.Context, string, string) (awsmarketplace.CatalogClient, error) { return catalog, nil },
		},
	}
}

func createdListing() app.AppAWSMarketplaceListing {
	return app.AppAWSMarketplaceListing{
		SaaSProductID:               "prod-acme",
		OfferID:                     "offer-acme",
		PublicDeliveryOptionID:      "do-plain",
		QuickLaunchDeliveryOptionID: "do-ql",
		Status:                      app.AWSMarketplaceListingStatusLimited,
	}
}

func (s *ReconcileTestSuite) reconcile(f *fixture, owned string) *listings.ReconcileResult {
	res, err := listings.Reconcile(f.ctx, f.deps, f.appID, owned)
	require.NoError(s.T(), err)
	return res
}

func (s *ReconcileTestSuite) reload(f *fixture) *app.AppAWSMarketplaceListing {
	l, err := listings.Get(f.ctx, s.deps.DB, f.appID)
	require.NoError(s.T(), err)
	require.NotNil(s.T(), l)
	return l
}

func (s *ReconcileTestSuite) changeSet(f *fixture, id string) *app.AppAWSMarketplaceChangeSet {
	var cs app.AppAWSMarketplaceChangeSet
	require.NoError(s.T(), s.deps.DB.Where(app.AppAWSMarketplaceChangeSet{AppID: f.appID, ChangeSetID: id}).First(&cs).Error)
	return &cs
}

func (s *ReconcileTestSuite) TestCreateSucceeded() {
	l := listingConfig()
	f := s.newFixture(l, app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusCreating, CreateChangeSetID: "cs-create"})
	listings.RecordChangeSet(f.ctx, s.deps.DB, s.deps.L, &app.AppAWSMarketplaceChangeSet{
		OrgID: f.listing.OrgID, AppID: f.appID, ChangeSetID: "cs-create", Name: "nuon-listing-create-" + f.appID,
		EntityID: f.listing.ID, Kind: app.AWSMarketplaceChangeSetKindListingCreate, Status: app.AWSMarketplaceChangeSetStatusApplying,
	})

	f.catalog.changeSets["cs-create"] = &awsmarketplace.ChangeSet{ID: "cs-create", Status: "APPLYING"}
	res := s.reconcile(f, "cs-create")
	s.Equal(listings.NextWait, res.Next)
	s.Equal("cs-create", res.ChangeSetID)

	f.catalog.changeSets["cs-create"] = &awsmarketplace.ChangeSet{ID: "cs-create", Status: awsmarketplace.ChangeSetSucceeded, Changes: []awsmarketplace.ChangeSummary{
		{ChangeType: "CreateProduct", ChangeName: awsmarketplace.CreateProductChangeName, EntityID: "prod-new"},
		{ChangeType: "CreateOffer", ChangeName: awsmarketplace.CreateOfferChangeName, EntityID: "offer-new"},
	}}
	f.catalog.entities["prod-new"] = liveProduct(l, awsmarketplace.ProductVisibilityLimited)
	f.catalog.entities["offer-new"] = liveOffer()

	res = s.reconcile(f, "cs-create")
	s.Equal(listings.NextDone, res.Next)
	s.Empty(f.catalog.started)

	got := s.reload(f)
	s.Equal("prod-new", got.SaaSProductID)
	s.Equal("offer-new", got.OfferID)
	s.Equal("do-ql", got.QuickLaunchDeliveryOptionID)
	s.Equal("do-plain", got.PublicDeliveryOptionID)
	s.Equal(app.AWSMarketplaceListingStatusLimited, got.Status)

	var mp app.AppAWSMarketplaceConfig
	s.Require().NoError(s.deps.DB.First(&mp, "id = ?", f.mp.ID).Error)
	s.Equal("prod-new", mp.SaaSProductID)
	s.Equal("do-ql", mp.DeliveryOptionID)

	cs := s.changeSet(f, "cs-create")
	s.Equal(app.AWSMarketplaceChangeSetStatusSucceeded, cs.Status)
	s.Equal("prod-new", cs.EntityID)
}

func (s *ReconcileTestSuite) TestCreateFailed() {
	f := s.newFixture(listingConfig(), app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusCreating, CreateChangeSetID: "cs-create"})
	listings.RecordChangeSet(f.ctx, s.deps.DB, s.deps.L, &app.AppAWSMarketplaceChangeSet{
		OrgID: f.listing.OrgID, AppID: f.appID, ChangeSetID: "cs-create", Name: "nuon-listing-create-" + f.appID,
		EntityID: f.listing.ID, Kind: app.AWSMarketplaceChangeSetKindListingCreate, Status: app.AWSMarketplaceChangeSetStatusApplying,
	})
	f.catalog.changeSets["cs-create"] = &awsmarketplace.ChangeSet{
		ID: "cs-create", Status: awsmarketplace.ChangeSetFailed, FailureCode: "CLIENT_ERROR",
		ErrorDetails: []awsmarketplace.ErrorDetail{{Code: "INVALID_INPUT", Message: "LogoUrl is not reachable."}},
	}

	res := s.reconcile(f, "cs-create")
	s.Equal(listings.NextDone, res.Next)
	got := s.reload(f)
	s.Equal(app.AWSMarketplaceListingStatusFailed, got.Status)
	s.Contains(got.StatusDescription, "LogoUrl is not reachable.")
	s.Empty(got.SaaSProductID)
}

func (s *ReconcileTestSuite) TestInSync() {
	f := s.newFixture(listingConfig(), createdListing())
	f.listing.Status = app.AWSMarketplaceListingStatusUpdating
	s.Require().NoError(listings.Save(f.ctx, s.deps.DB, f.listing))

	res := s.reconcile(f, "")
	s.Equal(listings.NextDone, res.Next)
	s.Empty(f.catalog.started)
	s.Equal(app.AWSMarketplaceListingStatusLimited, s.reload(f).Status)
}

func (s *ReconcileTestSuite) TestTitleDriftUpdate() {
	l := listingConfig()
	f := s.newFixture(l, createdListing())
	l.Title = "Acme Enterprise Edition"
	s.Require().NoError(s.deps.DB.Model(f.mp).Select("listing").Updates(&app.AppAWSMarketplaceConfig{Listing: l}).Error)

	res := s.reconcile(f, "")
	s.Equal(listings.NextWait, res.Next)
	s.Require().Len(f.catalog.started, 1)
	start := f.catalog.started[0]
	s.True(strings.HasPrefix(start.name, listings.UpdateChangeSetPrefix), start.name)
	s.True(strings.HasPrefix(start.token, listings.UpdateTokenPrefix), start.token)
	s.Require().Len(start.changes, 1)
	s.Equal("UpdateInformation", start.changes[0].ChangeType)
	s.Equal("prod-acme", start.changes[0].EntityID)

	cs := s.changeSet(f, res.ChangeSetID)
	s.Equal(app.AWSMarketplaceChangeSetKindListingUpdate, cs.Kind)
	s.Equal(f.listing.CreatedByID, cs.CreatedByID)
	s.Equal(app.AWSMarketplaceListingStatusUpdating, s.reload(f).Status)

	again := s.reconcile(f, res.ChangeSetID)
	s.Equal(listings.NextWait, again.Next)
	s.Len(f.catalog.started, 1)

	f.catalog.changeSets[res.ChangeSetID].Status = awsmarketplace.ChangeSetSucceeded
	f.catalog.entities["prod-acme"] = liveProduct(l, awsmarketplace.ProductVisibilityLimited)
	f.catalog.revision = "rev-2"
	done := s.reconcile(f, res.ChangeSetID)
	s.Equal(listings.NextDone, done.Next)
	s.Len(f.catalog.started, 1)
	s.Equal(app.AWSMarketplaceListingStatusLimited, s.reload(f).Status)
	s.Equal(app.AWSMarketplaceChangeSetStatusSucceeded, s.changeSet(f, res.ChangeSetID).Status)
}

func (s *ReconcileTestSuite) TestAllowlistIgnoresAWSAccounts() {
	l := listingConfig()
	listing := createdListing()
	listing.AppliedAllowlist = l.Allowlist
	f := s.newFixture(l, listing)
	productTargeting := func(accounts ...any) {
		f.catalog.entities["prod-acme"]["Targeting"] = map[string]any{"PositiveTargeting": map[string]any{"BuyerAccounts": accounts}}
	}
	productTargeting("111111111111", "999999999999")

	res := s.reconcile(f, "")
	s.Equal(listings.NextDone, res.Next)
	s.Empty(f.catalog.started)

	l.Allowlist = []string{"111111111111", "222222222222"}
	s.Require().NoError(s.deps.DB.Model(f.mp).Select("listing").Updates(&app.AppAWSMarketplaceConfig{Listing: l}).Error)
	f.catalog.entities["prod-acme"] = liveProduct(l, awsmarketplace.ProductVisibilityLimited)
	productTargeting("111111111111", "999999999999")

	res = s.reconcile(f, "")
	s.Equal(listings.NextWait, res.Next)
	s.Require().Len(f.catalog.started, 1)
	s.Require().Len(f.catalog.started[0].changes, 1)
	s.Equal("UpdateTargeting", f.catalog.started[0].changes[0].ChangeType)
	s.Equal([]string{"111111111111", "222222222222"}, []string(s.reload(f).AppliedAllowlist))

	f.catalog.changeSets[res.ChangeSetID].Status = awsmarketplace.ChangeSetSucceeded
	productTargeting("111111111111", "222222222222", "999999999999")
	f.catalog.revision = "rev-2"
	done := s.reconcile(f, res.ChangeSetID)
	s.Equal(listings.NextDone, done.Next)
	s.Len(f.catalog.started, 1)
}

func (s *ReconcileTestSuite) TestResourceInUse() {
	l := listingConfig()
	f := s.newFixture(l, createdListing())
	f.catalog.entities["prod-acme"]["Description"].(map[string]any)["ProductTitle"] = "Old title"
	f.catalog.startErr = fmt.Errorf("unable to start change set: %w", &catalogtypes.ResourceInUseException{Message: strPtr("busy")})

	res := s.reconcile(f, "")
	s.Equal(listings.NextBusy, res.Next)
	pending, err := listings.PendingListingChangeSet(f.ctx, s.deps.DB, f.appID)
	s.Require().NoError(err)
	s.Nil(pending)
	s.Equal(app.AWSMarketplaceListingStatusLimited, s.reload(f).Status)
}

func (s *ReconcileTestSuite) TestValidationFailure() {
	l := listingConfig()
	l.LogoURL = "https://example.com/logo-v2.png"
	f := s.newFixture(l, app.AppAWSMarketplaceListing{
		SaaSProductID: "prod-acme", OfferID: "offer-acme", Status: app.AWSMarketplaceListingStatusLimited,
		AppliedLogoURL: "https://example.com/logo.png",
	})
	f.catalog.startErr = fmt.Errorf("unable to start change set: %w", &catalogtypes.ValidationException{Message: strPtr("LogoUrl must be a PNG")})

	res := s.reconcile(f, "")
	s.Equal(listings.NextDone, res.Next)
	got := s.reload(f)
	s.Equal(app.AWSMarketplaceListingStatusFailed, got.Status)
	s.Contains(got.StatusDescription, "LogoUrl must be a PNG")
	s.Empty(got.AppliedLogoURL)
}

func (s *ReconcileTestSuite) TestPublish() {
	l := listingConfig()
	l.Visibility = config.AWSMarketplaceListingVisibilityPublic
	listing := createdListing()
	listing.PublishRequested = true
	f := s.newFixture(l, listing)

	res := s.reconcile(f, "")
	s.Equal(listings.NextDone, res.Next)
	s.Require().Len(f.catalog.started, 1)
	start := f.catalog.started[0]
	s.True(strings.HasPrefix(start.name, listings.PublishChangeSetPrefix), start.name)
	s.Equal([]string{"UpdateVisibility", "UpdateDeliveryOptionsVisibility"}, []string{start.changes[0].ChangeType, start.changes[1].ChangeType})
	s.Equal(app.AWSMarketplaceListingStatusAwaitingReview, s.reload(f).Status)

	pending, err := listings.PendingListingChangeSet(f.ctx, s.deps.DB, f.appID)
	s.Require().NoError(err)
	s.Require().NotNil(pending)
	s.Equal(app.AWSMarketplaceChangeSetKindListingPublish, pending.Kind)

	s.Equal(listings.NextDone, s.reconcile(f, "").Next)
	s.Len(f.catalog.started, 1)

	var publishID string
	for id := range f.catalog.changeSets {
		publishID = id
	}
	f.catalog.changeSets[publishID].Status = awsmarketplace.ChangeSetSucceeded
	f.catalog.entities["prod-acme"] = liveProduct(l, awsmarketplace.ProductVisibilityPublic)

	s.Equal(listings.NextDone, s.reconcile(f, "").Next)
	s.Len(f.catalog.started, 1)
	got := s.reload(f)
	s.Equal(app.AWSMarketplaceListingStatusPublic, got.Status)
	s.False(got.PublishRequested)
}

func (s *ReconcileTestSuite) TestLeavesAnotherReconcilesChangeSet() {
	f := s.newFixture(listingConfig(), createdListing())
	listings.RecordChangeSet(f.ctx, s.deps.DB, s.deps.L, &app.AppAWSMarketplaceChangeSet{
		OrgID: f.listing.OrgID, AppID: f.appID, ChangeSetID: "cs-other", Name: "nuon-listing-update-other",
		EntityID: "prod-acme", Kind: app.AWSMarketplaceChangeSetKindListingUpdate, Status: app.AWSMarketplaceChangeSetStatusApplying,
	})
	f.catalog.entities["prod-acme"]["Description"].(map[string]any)["ProductTitle"] = "Old title"

	res := s.reconcile(f, "")
	s.Equal(listings.NextDone, res.Next)
	s.Empty(f.catalog.started)
	s.Equal(app.AWSMarketplaceChangeSetStatusApplying, s.changeSet(f, "cs-other").Status)
}

func strPtr(s string) *string { return &s }
