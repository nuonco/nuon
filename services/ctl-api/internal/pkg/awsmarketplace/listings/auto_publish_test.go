package listings_test

import (
	"context"
	"errors"
	"fmt"
	"strings"

	catalogtypes "github.com/aws/aws-sdk-go-v2/service/marketplacecatalog/types"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/labels"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
)

type memBucket struct {
	objects map[string][]byte
	puts    int
	getErr  error
}

func (b *memBucket) Get(_ context.Context, key string, _ int64) ([]byte, error) {
	if b.getErr != nil {
		return nil, b.getErr
	}
	return b.objects[key], nil
}

func (b *memBucket) Put(_ context.Context, key string, data []byte) error {
	b.puts++
	b.objects[key] = append([]byte(nil), data...)
	return nil
}

type autoPublishFixture struct {
	ctx        context.Context
	mp         *app.AppAWSMarketplaceConfig
	catalog    *fakeCatalog
	bucket     *memBucket
	template   string
	compileErr error
	stages     int
	deps       listings.AutoPublishDeps
}

func quickLaunchProduct() map[string]any {
	return map[string]any{"Versions": []any{map[string]any{"DeliveryOptions": []any{
		map[string]any{
			"Id": "do-ql", "Type": "SoftwareRegistration", "Visibility": "Limited",
			"FulfillmentUrl":      urls.FulfillmentURL,
			"LaunchUrl":           urls.LaunchURL,
			"QuickLaunchEnabled":  true,
			"DeploymentTemplates": []any{map[string]any{"TemplateUrl": "https://awsmp-cft.s3.amazonaws.com/abc/template.json"}},
		},
	}}}}
}

// newAutoPublishFixture seeds an app whose active config sells prod-acme
// without a managed listing. Stage runs for real against an in-memory bucket.
func (s *ReconcileTestSuite) newAutoPublishFixture(auto bool) *autoPublishFixture {
	t := s.T()
	ctx, _ := s.deps.Seeder.EnsureAccount(context.Background(), t)
	ctx, org := s.deps.Seeder.EnsureOrg(ctx, t)
	a := s.deps.Seeder.CreateApp(ctx, t)
	cfg := s.deps.Seeder.CreateBareAppConfig(ctx, t, a.ID)
	mp := &app.AppAWSMarketplaceConfig{
		OrgID: org.ID, AppID: a.ID, AppConfigID: cfg.ID,
		SaaSProductID: "prod-acme", DeliveryOptionID: "do-ql", SellerCloudConnectionID: "cc-acme",
		PackageBucketName: "acme-pkg", AutoPublishTemplates: auto,
	}
	require.NoError(t, s.deps.DB.WithContext(ctx).Create(mp).Error)

	f := &autoPublishFixture{
		ctx:      ctx,
		mp:       mp,
		catalog:  newFakeCatalog(),
		bucket:   &memBucket{objects: map[string][]byte{}},
		template: `{"Resources":{}}`,
	}
	f.catalog.entities["prod-acme"] = quickLaunchProduct()
	f.deps = listings.AutoPublishDeps{
		DB: s.deps.DB,
		L:  s.deps.L,
		Catalog: func(context.Context, string, string) (awsmarketplace.CatalogClient, error) {
			return f.catalog, nil
		},
		Stage: func(ctx context.Context, mp *app.AppAWSMarketplaceConfig) (*listings.StagedPackage, error) {
			f.stages++
			return listings.Stage(ctx, listings.StageDeps{
				DB:          s.deps.DB,
				L:           s.deps.L,
				URLs:        urls,
				CreatedByID: mp.CreatedByID,
				Compile: func(context.Context, string, string) ([]listings.PackageFile, error) {
					if f.compileErr != nil {
						return nil, f.compileErr
					}
					return []listings.PackageFile{{Key: listings.RootTemplateKey, Data: []byte(f.template)}}, nil
				},
				Seller: func(context.Context) (listings.Bucket, awsmarketplace.CatalogClient, error) {
					return f.bucket, f.catalog, nil
				},
			}, mp, listings.StageRequest{Submit: true, RetireUnused: true})
		},
	}
	return f
}

// autoPublish runs a new workflow's first step without an account in the
// context, as the worker does.
func (s *ReconcileTestSuite) autoPublish(f *autoPublishFixture) *listings.ReconcileResult {
	return s.autoPublishOwned(f, "")
}

func (s *ReconcileTestSuite) autoPublishOwned(f *autoPublishFixture, owned string) *listings.ReconcileResult {
	res, err := listings.AutoPublish(context.Background(), f.deps, f.mp.AppID, owned)
	require.NoError(s.T(), err)
	return res
}

func (s *ReconcileTestSuite) templateChangeSets(f *autoPublishFixture) []app.AppAWSMarketplaceChangeSet {
	var sets []app.AppAWSMarketplaceChangeSet
	require.NoError(s.T(), s.deps.DB.
		Where(app.AppAWSMarketplaceChangeSet{AppID: f.mp.AppID, Kind: app.AWSMarketplaceChangeSetKindQuickLaunchTemplate}).
		Order("created_at ASC").
		Find(&sets).Error)
	return sets
}

func (s *ReconcileTestSuite) TestAutoPublishSubmitsChangedTemplateOnce() {
	f := s.newAutoPublishFixture(true)

	res := s.autoPublish(f)
	s.Equal(listings.NextWait, res.Next)
	s.Require().Len(f.catalog.started, 1)
	s.Equal(res.ChangeSetID, s.mustOnlyStartedID(f))
	s.True(strings.HasPrefix(f.catalog.started[0].name, "nuon-quick-launch-"))

	sets := s.templateChangeSets(f)
	s.Require().Len(sets, 1)
	s.Equal(res.ChangeSetID, sets[0].ChangeSetID)
	s.Equal("prod-acme", sets[0].EntityID)
	s.Equal(f.mp.AppConfigID, sets[0].AppConfigID)
	s.Equal(f.mp.CreatedByID, sets[0].CreatedByID)
	s.NotEmpty(sets[0].PackageHash)

	latest, err := listings.ReadLatestPackage(context.Background(), f.bucket)
	s.Require().NoError(err)
	s.Equal(sets[0].PackageHash, latest.SubmittedHash)
	s.Equal(res.ChangeSetID, latest.ChangeSetID)

	again := s.autoPublishOwned(f, res.ChangeSetID)
	s.Equal(listings.NextWait, again.Next)
	s.Equal(res.ChangeSetID, again.ChangeSetID)

	f.catalog.changeSets[res.ChangeSetID].Status = awsmarketplace.ChangeSetFailed
	f.catalog.changeSets[res.ChangeSetID].FailureCode = "CLIENT_ERROR"
	finished := s.autoPublishOwned(f, res.ChangeSetID)
	s.Equal(listings.NextDone, finished.Next)
	s.Len(f.catalog.started, 1)
	s.Equal(app.AWSMarketplaceChangeSetStatusFailed, s.templateChangeSets(f)[0].Status)
}

func (s *ReconcileTestSuite) mustOnlyStartedID(f *autoPublishFixture) string {
	s.Require().Len(f.catalog.changeSets, 1)
	for id := range f.catalog.changeSets {
		return id
	}
	return ""
}

func (s *ReconcileTestSuite) TestAutoPublishSkipsUnchangedTemplate() {
	f := s.newAutoPublishFixture(true)
	first := s.autoPublish(f)
	f.catalog.changeSets[first.ChangeSetID].Status = awsmarketplace.ChangeSetSucceeded
	puts := f.bucket.puts

	res := s.autoPublish(f)
	s.Equal(listings.NextDone, res.Next)
	s.Equal(first.ChangeSetID, res.ChangeSetID)
	s.Len(f.catalog.started, 1)
	s.Equal(puts, f.bucket.puts)
	s.Equal(app.AWSMarketplaceChangeSetStatusSucceeded, s.templateChangeSets(f)[0].Status)
}

func (s *ReconcileTestSuite) TestAutoPublishWaitsForPendingChangeSet() {
	f := s.newAutoPublishFixture(true)
	first := s.autoPublish(f)
	stages := f.stages

	f.template = `{"Resources":{"Queue":{"Type":"AWS::SQS::Queue"}}}`
	res := s.autoPublish(f)
	s.Equal(listings.NextWait, res.Next)
	s.Empty(res.ChangeSetID)
	s.Len(f.catalog.started, 1)
	s.Equal(stages, f.stages)

	f.catalog.changeSets[first.ChangeSetID].Status = awsmarketplace.ChangeSetSucceeded
	res = s.autoPublish(f)
	s.Equal(listings.NextWait, res.Next)
	s.Require().Len(f.catalog.started, 2)
	s.NotEqual(first.ChangeSetID, res.ChangeSetID)
}

func (s *ReconcileTestSuite) TestAutoPublishWaitsForListingChangeSet() {
	f := s.newAutoPublishFixture(true)
	s.Require().NoError(listings.InsertChangeSet(f.ctx, s.deps.DB, &app.AppAWSMarketplaceChangeSet{
		OrgID: f.mp.OrgID, AppID: f.mp.AppID, ChangeSetID: "cs-listing", Name: "nuon-listing-update",
		EntityID: "prod-acme", Kind: app.AWSMarketplaceChangeSetKindListingUpdate,
	}))
	f.catalog.changeSets["cs-listing"] = &awsmarketplace.ChangeSet{ID: "cs-listing", Status: "APPLYING"}

	res := s.autoPublish(f)
	s.Equal(listings.NextWait, res.Next)
	s.Zero(f.stages)
	s.Empty(f.catalog.started)

	f.catalog.changeSets["cs-listing"].Status = awsmarketplace.ChangeSetSucceeded
	res = s.autoPublish(f)
	s.Equal(listings.NextWait, res.Next)
	s.Len(f.catalog.started, 1)
}

func (s *ReconcileTestSuite) TestAutoPublishOff() {
	f := s.newAutoPublishFixture(false)

	res := s.autoPublish(f)
	s.Equal(listings.NextDone, res.Next)
	s.Zero(f.stages)
	s.Empty(f.catalog.started)
	s.Empty(f.bucket.objects)
	s.Empty(s.templateChangeSets(f))
}

func (s *ReconcileTestSuite) TestAutoPublishPreviewConfigIgnored() {
	f := s.newAutoPublishFixture(false)
	preview := &app.AppConfig{
		OrgID:      f.mp.OrgID,
		AppID:      f.mp.AppID,
		Status:     app.AppConfigStatusActive,
		CLIVersion: "development",
		Labeled:    labels.Labeled{Labels: labels.Labels{"source": string(app.AppBranchRunTypeGitPreview)}},
	}
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(preview).Error)
	auto := *f.mp
	auto.ID, auto.AppConfigID, auto.AutoPublishTemplates = "", preview.ID, true
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(&auto).Error)

	res := s.autoPublish(f)
	s.Equal(listings.NextDone, res.Next)
	s.Zero(f.stages)
}

func (s *ReconcileTestSuite) TestAutoPublishRecordsFailure() {
	f := s.newAutoPublishFixture(true)
	f.compileErr = errors.New("nested template vpc.yaml has no URL")

	res := s.autoPublish(f)
	s.Equal(listings.NextDone, res.Next)
	f.compileErr = errors.New("nested template runner.yaml has no URL")
	s.autoPublish(f)

	sets := s.templateChangeSets(f)
	s.Require().Len(sets, 1)
	s.Equal(listings.AutoPublishChangeSetPrefix+f.mp.AppConfigID, sets[0].ChangeSetID)
	s.Equal(app.AWSMarketplaceChangeSetStatusFailed, sets[0].Status)
	s.Equal(listings.AutoPublishFailureCode, sets[0].FailureCode)
	s.Contains(sets[0].FailureDescription, "nested template runner.yaml has no URL")
	s.Empty(f.catalog.started)

	f.compileErr = nil
	res = s.autoPublish(f)
	s.Equal(listings.NextWait, res.Next)
	sets = s.templateChangeSets(f)
	s.Require().Len(sets, 1)
	s.Equal(res.ChangeSetID, sets[0].ChangeSetID)
}

func (s *ReconcileTestSuite) TestStageSubmitClearsAutoPublishFailureWhenUnchanged() {
	f := s.newAutoPublishFixture(true)
	first := s.autoPublish(f)
	f.catalog.changeSets[first.ChangeSetID].Status = awsmarketplace.ChangeSetSucceeded
	s.autoPublishOwned(f, first.ChangeSetID)

	f.bucket.getErr = errors.New("connection reset by peer")
	f.deps.FinalAttempt = func(context.Context) bool { return true }
	_, err := listings.AutoPublish(context.Background(), f.deps, f.mp.AppID, "")
	s.Require().ErrorContains(err, "connection reset by peer")
	s.Len(s.templateChangeSets(f), 2)

	f.bucket.getErr = nil
	res := s.autoPublish(f)
	s.Equal(listings.NextDone, res.Next)
	s.Len(f.catalog.started, 1)
	sets := s.templateChangeSets(f)
	s.Require().Len(sets, 1)
	s.Equal(first.ChangeSetID, sets[0].ChangeSetID)
}

func (s *ReconcileTestSuite) TestAutoPublishRetriesTransientFailure() {
	f := s.newAutoPublishFixture(true)
	f.catalog.startErr = errors.New("connection reset by peer")

	_, err := listings.AutoPublish(context.Background(), f.deps, f.mp.AppID, "")
	s.Require().ErrorContains(err, "connection reset by peer")
	s.Empty(s.templateChangeSets(f))

	f.deps.FinalAttempt = func(context.Context) bool { return true }
	_, err = listings.AutoPublish(context.Background(), f.deps, f.mp.AppID, "")
	s.Require().ErrorContains(err, "connection reset by peer")
	sets := s.templateChangeSets(f)
	s.Require().Len(sets, 1)
	s.Equal(listings.AutoPublishFailureCode, sets[0].FailureCode)

	f.catalog.startErr = nil
	res := s.autoPublish(f)
	s.Equal(listings.NextWait, res.Next)
	s.Len(f.catalog.started, 1)
	sets = s.templateChangeSets(f)
	s.Require().Len(sets, 1)
	s.Equal(res.ChangeSetID, sets[0].ChangeSetID)
}

func (s *ReconcileTestSuite) TestAutoPublishBusyProduct() {
	f := s.newAutoPublishFixture(true)
	f.catalog.startErr = fmt.Errorf("unable to start change set: %w", &catalogtypes.ResourceInUseException{Message: strPtr("busy")})

	res := s.autoPublish(f)
	s.Equal(listings.NextBusy, res.Next)
	s.Empty(s.templateChangeSets(f))
}
