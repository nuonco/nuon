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
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/pkg/labels"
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
	describes  int
	onRead     func()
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
	f.describes++
	if f.onRead != nil {
		f.onRead()
	}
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
	if f.onRead != nil {
		f.onRead()
	}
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

func (s *ReconcileTestSuite) TestUnrecordedCreateSettles() {
	for name, status := range map[string]string{"succeeded": awsmarketplace.ChangeSetSucceeded, "failed": awsmarketplace.ChangeSetFailed} {
		s.Run(name, func() {
			l := listingConfig()
			f := s.newFixture(l, app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusCreating, CreateChangeSetID: "cs-unrecorded"})
			f.catalog.changeSets["cs-unrecorded"] = &awsmarketplace.ChangeSet{ID: "cs-unrecorded", Status: "APPLYING"}

			res := s.reconcile(f, "")
			s.Equal(listings.NextWait, res.Next)
			s.Equal("cs-unrecorded", res.ChangeSetID)
			cs := s.changeSet(f, "cs-unrecorded")
			s.Equal(app.AWSMarketplaceChangeSetKindListingCreate, cs.Kind)
			s.Equal(f.listing.ID, cs.EntityID)
			s.Equal(f.listing.CreatedByID, cs.CreatedByID)
			s.Equal(app.AWSMarketplaceChangeSetStatusApplying, cs.Status)

			f.catalog.changeSets["cs-unrecorded"] = &awsmarketplace.ChangeSet{ID: "cs-unrecorded", Status: status, Changes: []awsmarketplace.ChangeSummary{
				{ChangeType: "CreateProduct", ChangeName: awsmarketplace.CreateProductChangeName, EntityID: "prod-new"},
				{ChangeType: "CreateOffer", ChangeName: awsmarketplace.CreateOfferChangeName, EntityID: "offer-new"},
			}}
			f.catalog.entities["prod-new"] = liveProduct(l, awsmarketplace.ProductVisibilityLimited)
			f.catalog.entities["offer-new"] = liveOffer()

			s.Equal(listings.NextDone, s.reconcile(f, res.ChangeSetID).Next)
			got := s.reload(f)
			if status == awsmarketplace.ChangeSetSucceeded {
				s.Equal("prod-new", got.SaaSProductID)
				s.Equal(app.AWSMarketplaceListingStatusLimited, got.Status)
			} else {
				s.Empty(got.SaaSProductID)
				s.Equal(app.AWSMarketplaceListingStatusFailed, got.Status)
			}
			s.NotNil(s.changeSet(f, "cs-unrecorded").SettledAt)
		})
	}
}

func (s *ReconcileTestSuite) TestSettleCreateThrottlesReads() {
	recent := time.Now().Add(-time.Second)
	f := s.newFixture(listingConfig(), app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusCreating, CreateChangeSetID: "cs-create"})
	listings.RecordChangeSet(f.ctx, s.deps.DB, s.deps.L, &app.AppAWSMarketplaceChangeSet{
		OrgID: f.listing.OrgID, AppID: f.appID, ChangeSetID: "cs-create", Name: "nuon-listing-create-" + f.appID,
		EntityID: f.listing.ID, Kind: app.AWSMarketplaceChangeSetKindListingCreate, Status: app.AWSMarketplaceChangeSetStatusApplying,
		RefreshedAt: &recent,
	})
	f.catalog.changeSets["cs-create"] = &awsmarketplace.ChangeSet{ID: "cs-create", Status: "APPLYING"}

	s.Require().NoError(listings.SettleCreate(f.ctx, s.deps.DB, s.deps.L, f.catalog, s.reload(f), 20*time.Second))
	s.Zero(f.catalog.describes)
	s.Require().NoError(listings.SettleCreate(f.ctx, s.deps.DB, s.deps.L, f.catalog, s.reload(f), 0))
	s.Equal(1, f.catalog.describes)
}

func (s *ReconcileTestSuite) TestSettleReadsAWSWithoutListingLock() {
	l := listingConfig()
	f := s.newFixture(l, app.AppAWSMarketplaceListing{Status: app.AWSMarketplaceListingStatusCreating, CreateChangeSetID: "cs-create"})
	listings.RecordChangeSet(f.ctx, s.deps.DB, s.deps.L, &app.AppAWSMarketplaceChangeSet{
		OrgID: f.listing.OrgID, AppID: f.appID, ChangeSetID: "cs-create", Name: "nuon-listing-create-" + f.appID,
		EntityID: f.listing.ID, Kind: app.AWSMarketplaceChangeSetKindListingCreate, Status: app.AWSMarketplaceChangeSetStatusSucceeded,
	})
	f.catalog.changeSets["cs-create"] = &awsmarketplace.ChangeSet{ID: "cs-create", Status: awsmarketplace.ChangeSetSucceeded, Changes: []awsmarketplace.ChangeSummary{
		{ChangeType: "CreateProduct", ChangeName: awsmarketplace.CreateProductChangeName, EntityID: "prod-new"},
	}}
	f.catalog.entities["prod-new"] = liveProduct(l, awsmarketplace.ProductVisibilityLimited)

	var lockErrs []error
	f.catalog.onRead = func() {
		lockErrs = append(lockErrs, s.deps.DB.Transaction(func(tx *gorm.DB) error {
			var locked app.AppAWSMarketplaceListing
			return tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "NOWAIT"}).
				Where(app.AppAWSMarketplaceListing{ID: f.listing.ID}).
				First(&locked).Error
		}))
	}

	s.Require().NoError(listings.SettleFinished(f.ctx, s.deps.DB, f.catalog, s.reload(f)))
	s.Require().NotEmpty(lockErrs)
	for _, err := range lockErrs {
		s.NoError(err)
	}
	s.Equal("prod-new", s.reload(f).SaaSProductID)
	s.NotNil(s.changeSet(f, "cs-create").SettledAt)
}

func (s *ReconcileTestSuite) newerAppConfig(f *fixture, source string) *app.AppConfig {
	cfg := &app.AppConfig{
		AppID:      f.appID,
		Status:     app.AppConfigStatusActive,
		StatusV2:   app.NewCompositeStatus(f.ctx, app.Status(app.AppConfigStatusActive)),
		CLIVersion: "development",
		Labeled:    labels.Labeled{Labels: labels.Labels{"source": source}},
	}
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(cfg).Error)
	return cfg
}

func (s *ReconcileTestSuite) TestPreviewConfigIgnored() {
	l := listingConfig()
	f := s.newFixture(l, createdListing())
	preview := *l
	preview.Title = "Acme Preview Title"
	previewCfg := s.newerAppConfig(f, string(app.AppBranchRunTypeGitPreview))
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(&app.AppAWSMarketplaceConfig{
		OrgID: f.mp.OrgID, AppID: f.appID, AppConfigID: previewCfg.ID, SellerCloudConnectionID: "cc-acme", Listing: &preview,
	}).Error)

	isPreview, err := listings.IsPreviewConfig(f.ctx, s.deps.DB, previewCfg.ID)
	s.Require().NoError(err)
	s.True(isPreview)
	current, err := listings.CurrentConfig(f.ctx, s.deps.DB, f.appID)
	s.Require().NoError(err)
	s.Equal(f.mp.ID, current.ID)

	res := s.reconcile(f, "")
	s.Equal(listings.NextDone, res.Next)
	s.Empty(f.catalog.started)
}

func (s *ReconcileTestSuite) TestLatestConfigWithoutMarketplace() {
	f := s.newFixture(listingConfig(), createdListing())
	latest := s.newerAppConfig(f, string(app.AppBranchRunTypeGit))

	isPreview, err := listings.IsPreviewConfig(f.ctx, s.deps.DB, latest.ID)
	s.Require().NoError(err)
	s.False(isPreview)
	_, err = listings.CurrentConfig(f.ctx, s.deps.DB, f.appID)
	s.ErrorIs(err, gorm.ErrRecordNotFound)

	res := s.reconcile(f, "")
	s.Equal(listings.NextDone, res.Next)
	s.Empty(f.catalog.started)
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
	s.Equal([]string{"111111111111"}, []string(s.reload(f).AppliedAllowlist))

	f.catalog.changeSets[res.ChangeSetID].Status = awsmarketplace.ChangeSetSucceeded
	productTargeting("111111111111", "222222222222", "999999999999")
	f.catalog.revision = "rev-2"
	done := s.reconcile(f, res.ChangeSetID)
	s.Equal(listings.NextDone, done.Next)
	s.Len(f.catalog.started, 1)
	s.Equal([]string{"111111111111", "222222222222"}, []string(s.reload(f).AppliedAllowlist))
}

func (s *ReconcileTestSuite) TestFailedUpdateKeepsAppliedValuesAndRetriesWithNewToken() {
	l := listingConfig()
	l.LogoURL = "https://acme-assets.s3.amazonaws.com/logo-v2.png"
	f := s.newFixture(l, app.AppAWSMarketplaceListing{
		SaaSProductID: "prod-acme", OfferID: "offer-acme", Status: app.AWSMarketplaceListingStatusLimited,
		AppliedLogoURL: "https://acme-assets.s3.amazonaws.com/logo.png",
	})

	res := s.reconcile(f, "")
	s.Equal(listings.NextWait, res.Next)
	s.Require().Len(f.catalog.started, 1)
	s.Equal("https://acme-assets.s3.amazonaws.com/logo.png", s.reload(f).AppliedLogoURL)

	f.catalog.changeSets[res.ChangeSetID].Status = awsmarketplace.ChangeSetFailed
	res = s.reconcile(f, res.ChangeSetID)
	s.Equal(listings.NextDone, res.Next)
	got := s.reload(f)
	s.Equal(app.AWSMarketplaceListingStatusFailed, got.Status)
	s.Equal("https://acme-assets.s3.amazonaws.com/logo.png", got.AppliedLogoURL)

	res = s.reconcile(f, "")
	s.Equal(listings.NextWait, res.Next)
	s.Require().Len(f.catalog.started, 2)
	s.NotEqual(f.catalog.started[0].token, f.catalog.started[1].token)

	f.catalog.changeSets[res.ChangeSetID].Status = awsmarketplace.ChangeSetSucceeded
	f.catalog.revision = "rev-2"
	s.reconcile(f, res.ChangeSetID)
	s.Equal("https://acme-assets.s3.amazonaws.com/logo-v2.png", s.reload(f).AppliedLogoURL)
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

func (s *ReconcileTestSuite) TestWaitsForTemplateChangeSetOnProduct() {
	l := listingConfig()
	f := s.newFixture(l, createdListing())
	f.catalog.entities["prod-acme"]["Description"].(map[string]any)["ProductTitle"] = "Old title"
	s.Require().NoError(listings.InsertChangeSet(f.ctx, s.deps.DB, &app.AppAWSMarketplaceChangeSet{
		OrgID: f.mp.OrgID, AppID: f.appID, ChangeSetID: "cs-template", Name: "nuon-quick-launch-abc",
		EntityID: "prod-acme", Kind: app.AWSMarketplaceChangeSetKindQuickLaunchTemplate,
	}))
	f.catalog.changeSets["cs-template"] = &awsmarketplace.ChangeSet{ID: "cs-template", Status: "APPLYING"}

	res := s.reconcile(f, "")
	s.Equal(listings.NextWait, res.Next)
	s.Empty(res.ChangeSetID)
	s.Empty(f.catalog.started)

	f.catalog.changeSets["cs-template"].Status = awsmarketplace.ChangeSetFailed
	res = s.reconcile(f, "")
	s.Equal(listings.NextWait, res.Next)
	s.Require().Len(f.catalog.started, 1)
	s.Equal(app.AWSMarketplaceChangeSetKindListingUpdate, s.changeSet(f, res.ChangeSetID).Kind)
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
	s.Equal("https://example.com/logo.png", got.AppliedLogoURL)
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

// logoUpdateFixture has a config logo that differs from the applied one, so the
// first reconcile submits a listing update.
func (s *ReconcileTestSuite) logoUpdateFixture() (*fixture, string) {
	l := listingConfig()
	l.LogoURL = "https://acme-assets.s3.amazonaws.com/logo-v2.png"
	f := s.newFixture(l, app.AppAWSMarketplaceListing{
		SaaSProductID: "prod-acme", OfferID: "offer-acme", Status: app.AWSMarketplaceListingStatusLimited,
		AppliedLogoURL: "https://acme-assets.s3.amazonaws.com/logo.png",
	})
	res := s.reconcile(f, "")
	s.Require().Equal(listings.NextWait, res.Next)
	s.Require().Len(f.catalog.started, 1)
	return f, res.ChangeSetID
}

// apiRead refreshes the change set the way the change set endpoints do, before
// the reconcile that owns it wakes up.
func (s *ReconcileTestSuite) apiRead(f *fixture, id string) {
	_, err := listings.RefreshChangeSet(f.ctx, s.deps.DB, s.deps.L, f.catalog, s.changeSet(f, id), 0)
	s.Require().NoError(err)
}

func (s *ReconcileTestSuite) TestUpdateSucceededSeenByAPIRead() {
	f, id := s.logoUpdateFixture()
	f.catalog.changeSets[id].Status = awsmarketplace.ChangeSetSucceeded
	f.catalog.revision = "rev-2"
	s.apiRead(f, id)

	res := s.reconcile(f, id)
	s.Equal(listings.NextDone, res.Next)
	s.Len(f.catalog.started, 1)
	got := s.reload(f)
	s.Equal("https://acme-assets.s3.amazonaws.com/logo-v2.png", got.AppliedLogoURL)
	s.Equal(app.AWSMarketplaceListingStatusLimited, got.Status)
	s.NotNil(s.changeSet(f, id).SettledAt)

	s.Equal(listings.NextDone, s.reconcile(f, "").Next)
	s.Len(f.catalog.started, 1)
}

func (s *ReconcileTestSuite) TestUpdateFailedSeenByAPIRead() {
	f, id := s.logoUpdateFixture()
	f.catalog.changeSets[id].Status = awsmarketplace.ChangeSetFailed
	s.apiRead(f, id)

	res := s.reconcile(f, id)
	s.Equal(listings.NextDone, res.Next)
	s.Len(f.catalog.started, 1)
	got := s.reload(f)
	s.Equal(app.AWSMarketplaceListingStatusFailed, got.Status)
	s.Equal("https://acme-assets.s3.amazonaws.com/logo.png", got.AppliedLogoURL)
	s.NotNil(s.changeSet(f, id).SettledAt)
}

func (s *ReconcileTestSuite) TestSettleFinishedFromAPIRead() {
	for name, status := range map[string]string{"succeeded": awsmarketplace.ChangeSetSucceeded, "failed": awsmarketplace.ChangeSetFailed} {
		s.Run(name, func() {
			f, id := s.logoUpdateFixture()
			f.catalog.changeSets[id].Status = status
			f.catalog.revision = "rev-2"
			s.apiRead(f, id)

			listing := s.reload(f)
			s.Require().NoError(listings.SettleFinished(f.ctx, s.deps.DB, f.catalog, listing))
			s.NotNil(s.changeSet(f, id).SettledAt)
			if status == awsmarketplace.ChangeSetSucceeded {
				s.Equal("https://acme-assets.s3.amazonaws.com/logo-v2.png", s.reload(f).AppliedLogoURL)
			} else {
				s.Equal(app.AWSMarketplaceListingStatusFailed, s.reload(f).Status)
			}

			s.Equal(listings.NextDone, s.reconcile(f, id).Next)
			s.Len(f.catalog.started, 1)
		})
	}
}

func (s *ReconcileTestSuite) recordFinished(f *fixture, id string, status app.AWSMarketplaceChangeSetStatus, createdAt time.Time, logo string, allowlist []string) {
	listings.RecordChangeSet(f.ctx, s.deps.DB, s.deps.L, &app.AppAWSMarketplaceChangeSet{
		OrgID: f.listing.OrgID, AppID: f.appID, ChangeSetID: id, Name: "nuon-listing-update-" + id,
		EntityID: "prod-acme", Kind: app.AWSMarketplaceChangeSetKindListingUpdate, Status: status, CreatedAt: createdAt,
		AppliedLogoURL: logo, AppliedEULA: awsmarketplace.StandardEULA, AppliedAllowlist: allowlist,
	})
}

func (s *ReconcileTestSuite) TestUnsettledHistoryAppliesInOrder() {
	l := listingConfig()
	l.Allowlist = []string{"111111111111", "222222222222"}
	l.LogoURL = "https://example.com/logo-v2.png"
	listing := createdListing()
	listing.AppliedLogoURL = "https://example.com/logo-v0.png"
	f := s.newFixture(l, listing)
	now := time.Now()
	s.recordFinished(f, "cs-new-"+f.appID, app.AWSMarketplaceChangeSetStatusSucceeded, now.Add(-time.Hour), "https://example.com/logo-v2.png", []string{"222222222222"})
	s.recordFinished(f, "cs-old-"+f.appID, app.AWSMarketplaceChangeSetStatusSucceeded, now.Add(-2*time.Hour), "https://example.com/logo-v1.png", []string{"111111111111"})

	s.Equal(listings.NextDone, s.reconcile(f, "").Next)
	s.Empty(f.catalog.started)
	got := s.reload(f)
	s.Equal("https://example.com/logo-v2.png", got.AppliedLogoURL)
	s.Equal([]string{"111111111111", "222222222222"}, []string(got.AppliedAllowlist))
	s.NotNil(s.changeSet(f, "cs-old-"+f.appID).SettledAt)
	s.NotNil(s.changeSet(f, "cs-new-"+f.appID).SettledAt)
}

func (s *ReconcileTestSuite) TestStaleFailureDoesNotFailListing() {
	f := s.newFixture(listingConfig(), createdListing())
	s.recordFinished(f, "cs-failed-"+f.appID, app.AWSMarketplaceChangeSetStatusFailed, time.Now().Add(-time.Hour), "", nil)

	s.Equal(listings.NextDone, s.reconcile(f, "").Next)
	s.Empty(f.catalog.started)
	s.Equal(app.AWSMarketplaceListingStatusLimited, s.reload(f).Status)
	s.NotNil(s.changeSet(f, "cs-failed-"+f.appID).SettledAt)
}

func (s *ReconcileTestSuite) TestAbandonedIgnoresAPIReads() {
	recent := time.Now()
	for name, tc := range map[string]struct {
		workerPolledAt *time.Time
		wantAdopted    bool
	}{
		"never polled by a reconcile": {wantAdopted: true},
		"polled by a live reconcile":  {workerPolledAt: &recent},
	} {
		s.Run(name, func() {
			f := s.newFixture(listingConfig(), createdListing())
			id := "cs-orphan-" + f.appID
			listings.RecordChangeSet(f.ctx, s.deps.DB, s.deps.L, &app.AppAWSMarketplaceChangeSet{
				OrgID: f.listing.OrgID, AppID: f.appID, ChangeSetID: id, Name: "nuon-listing-update-orphan",
				EntityID: "prod-acme", Kind: app.AWSMarketplaceChangeSetKindListingUpdate, Status: app.AWSMarketplaceChangeSetStatusApplying,
				CreatedAt: time.Now().Add(-time.Hour), RefreshedAt: &recent, WorkerPolledAt: tc.workerPolledAt,
			})
			f.catalog.changeSets[id] = &awsmarketplace.ChangeSet{ID: id, Status: "APPLYING"}

			res := s.reconcile(f, "")
			s.Empty(f.catalog.started)
			if !tc.wantAdopted {
				s.Equal(listings.NextDone, res.Next)
				return
			}
			s.Equal(listings.NextWait, res.Next)
			s.Equal(id, res.ChangeSetID)
			polled := s.changeSet(f, id).WorkerPolledAt
			s.Require().NotNil(polled)
			s.WithinDuration(time.Now(), *polled, time.Minute)
		})
	}
}

func (s *ReconcileTestSuite) TestReconcileDeliveryURLs() {
	const vendorSetup, vendorLaunch = "https://app.acme.example.com/marketplace/setup", "https://app.acme.example.com/marketplace/launch"
	cases := map[string]struct {
		setup  string
		launch string
		want   awsmarketplace.DeliveryURLs
	}{
		"plane":  {want: urls},
		"vendor": {setup: vendorSetup, launch: vendorLaunch, want: awsmarketplace.DeliveryURLs{FulfillmentURL: vendorSetup, LaunchURL: vendorLaunch}},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			l := listingConfig()
			f := s.newFixture(l, createdListing())
			if tc.setup != "" || tc.launch != "" {
				s.Require().NoError(s.deps.DB.Model(f.mp).Select("fulfillment_url", "launch_url").Updates(&app.AppAWSMarketplaceConfig{
					FulfillmentURL: tc.setup,
					LaunchURL:      tc.launch,
				}).Error)
			}
			versions := f.catalog.entities["prod-acme"]["Versions"].([]any)
			version := versions[0].(map[string]any)
			version["DeliveryOptions"] = version["DeliveryOptions"].([]any)[1:]

			res := s.reconcile(f, "")
			s.Equal(listings.NextWait, res.Next)
			s.Require().Len(f.catalog.started, 1)
			s.Require().Len(f.catalog.started[0].changes, 1)
			s.Equal("AddDeliveryOptions", f.catalog.started[0].changes[0].ChangeType)
			details := f.catalog.started[0].changes[0].Details.(map[string]any)["DeliveryOptions"].([]any)[0].(map[string]any)["Details"].(map[string]any)["SaaSUrlDeliveryOptionDetails"].(map[string]any)
			s.Equal(tc.want.FulfillmentURL, details["FulfillmentUrl"])
			s.Equal(tc.want.LaunchURL, details["LaunchUrl"])

			cs := s.changeSet(f, res.ChangeSetID)
			s.Equal(tc.want.FulfillmentURL, cs.FulfillmentURL)
			s.Equal(tc.want.LaunchURL, cs.LaunchURL)
		})
	}
}

func strPtr(s string) *string { return &s }
