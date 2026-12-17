package listings_test

import (
	"context"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
)

func (s *ReconcileTestSuite) stage(f *autoPublishFixture, req listings.StageRequest) *listings.StagedPackage {
	out, err := listings.Stage(context.Background(), listings.StageDeps{
		DB:          s.deps.DB,
		L:           s.deps.L,
		URLs:        listings.DeliveryURLs(urls, f.mp),
		CreatedByID: f.mp.CreatedByID,
		Compile: func(context.Context, string, string) ([]listings.PackageFile, error) {
			return []listings.PackageFile{{Key: listings.RootTemplateKey, Data: []byte(f.template)}}, nil
		},
		Seller: func(context.Context) (listings.Bucket, awsmarketplace.CatalogClient, error) {
			return f.bucket, f.catalog, nil
		},
	}, f.mp, req)
	s.Require().NoError(err)
	return out
}

func (s *ReconcileTestSuite) latestPackage(f *autoPublishFixture) *listings.LatestPackage {
	latest, err := listings.ReadLatestPackage(context.Background(), f.bucket)
	s.Require().NoError(err)
	s.Require().NotNil(latest)
	return latest
}

func (s *ReconcileTestSuite) recordCreate(f *autoPublishFixture, staged *listings.StagedPackage, cs app.AppAWSMarketplaceChangeSet) string {
	cs.OrgID, cs.AppID, cs.AppConfigID = f.mp.OrgID, f.mp.AppID, f.mp.AppConfigID
	if cs.ChangeSetID == "" {
		cs.ChangeSetID = "cs-create-" + f.mp.AppID
	}
	cs.Name = listings.CreateChangeSetPrefix + f.mp.AppID
	cs.Kind = app.AWSMarketplaceChangeSetKindListingCreate
	cs.PackageHash = staged.Hash
	if cs.TemplateURL == "" {
		cs.TemplateURL = staged.TemplateURL
	}
	if cs.EntityID == "" {
		cs.EntityID = f.mp.SaaSProductID
	}
	if cs.Status == "" {
		cs.Status = app.AWSMarketplaceChangeSetStatusSucceeded
	}
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(&cs).Error)
	return cs.ChangeSetID
}

func (s *ReconcileTestSuite) setChangeSetStatus(f *autoPublishFixture, id string, status app.AWSMarketplaceChangeSetStatus) {
	s.Require().NoError(s.deps.DB.
		Model(&app.AppAWSMarketplaceChangeSet{}).
		Where(app.AppAWSMarketplaceChangeSet{AppID: f.mp.AppID, ChangeSetID: id}).
		Update("status", status).Error)
}

func (s *ReconcileTestSuite) TestAutoPublishSkipsTemplateSubmittedByListingCreate() {
	f := s.newAutoPublishFixture(true)
	staged := s.stage(f, listings.StageRequest{})
	s.Empty(s.latestPackage(f).SubmittedHash)
	createID := s.recordCreate(f, staged, app.AppAWSMarketplaceChangeSet{})

	res := s.autoPublish(f)
	s.Equal(listings.NextDone, res.Next)
	s.Empty(f.catalog.started)
	s.Equal(createID, res.ChangeSetID)
	s.Empty(s.templateChangeSets(f))
}

func (s *ReconcileTestSuite) TestAutoPublishSubmitsWhenListingCreateDidNot() {
	cases := map[string]app.AppAWSMarketplaceChangeSet{
		"other template": {TemplateURL: "https://acme-pkg.s3.us-east-1.amazonaws.com/pkg/0000000000000000/template.json"},
		"other product":  {EntityID: "prod-other"},
		"failed create":  {Status: app.AWSMarketplaceChangeSetStatusFailed},
	}
	for name, cs := range cases {
		s.Run(name, func() {
			f := s.newAutoPublishFixture(true)
			staged := s.stage(f, listings.StageRequest{})
			s.recordCreate(f, staged, cs)

			res := s.autoPublish(f)
			s.Equal(listings.NextWait, res.Next)
			s.Require().Len(f.catalog.started, 1)
			s.Equal(res.ChangeSetID, s.latestPackage(f).ChangeSetID)
		})
	}
}

func (s *ReconcileTestSuite) TestAutoPublishWaitsForRunningListingCreate() {
	f := s.newAutoPublishFixture(true)
	staged := s.stage(f, listings.StageRequest{})
	id := s.recordCreate(f, staged, app.AppAWSMarketplaceChangeSet{Status: app.AWSMarketplaceChangeSetStatusApplying})
	f.catalog.changeSets[id] = &awsmarketplace.ChangeSet{ID: id, Status: "APPLYING"}

	res := s.autoPublish(f)
	s.Equal(listings.NextWait, res.Next)
	s.Empty(f.catalog.started)
}

func (s *ReconcileTestSuite) TestAutoPublishResubmitsRejectedTemplate() {
	for _, status := range []string{awsmarketplace.ChangeSetFailed, awsmarketplace.ChangeSetCancelled} {
		s.Run(status, func() {
			f := s.newAutoPublishFixture(true)
			first := s.autoPublish(f)
			s.Require().Len(f.catalog.started, 1)
			f.catalog.changeSets[first.ChangeSetID].Status = status

			res := s.autoPublish(f)
			s.Equal(listings.NextWait, res.Next)
			s.Require().Len(f.catalog.started, 2)
			s.NotEqual(first.ChangeSetID, res.ChangeSetID)
			s.NotEqual(f.catalog.started[0].token, f.catalog.started[1].token)

			latest := s.latestPackage(f)
			s.Equal(latest.Hash, latest.SubmittedHash)
			s.Equal(res.ChangeSetID, latest.ChangeSetID)
		})
	}
}

func (s *ReconcileTestSuite) TestStageSubmitKeepsAcceptedSubmission() {
	f := s.newAutoPublishFixture(false)
	first := s.stage(f, listings.StageRequest{Submit: true})
	s.Require().Len(f.catalog.started, 1)

	for _, status := range []app.AWSMarketplaceChangeSetStatus{
		app.AWSMarketplaceChangeSetStatusPreparing,
		app.AWSMarketplaceChangeSetStatusApplying,
		app.AWSMarketplaceChangeSetStatusSucceeded,
	} {
		s.setChangeSetStatus(f, first.ChangeSetID, status)
		again := s.stage(f, listings.StageRequest{Submit: true})
		s.Len(f.catalog.started, 1, status)
		s.Equal(first.ChangeSetID, again.ChangeSetID, status)
	}

	s.setChangeSetStatus(f, first.ChangeSetID, app.AWSMarketplaceChangeSetStatusFailed)
	retried := s.stage(f, listings.StageRequest{Submit: true})
	s.Require().Len(f.catalog.started, 2)
	s.NotEqual(first.ChangeSetID, retried.ChangeSetID)
	s.Equal(retried.ChangeSetID, s.latestPackage(f).ChangeSetID)
}

func (s *ReconcileTestSuite) TestResolveSubmission() {
	f := s.newAutoPublishFixture(false)
	staged := s.stage(f, listings.StageRequest{})
	createID := s.recordCreate(f, staged, app.AppAWSMarketplaceChangeSet{})

	created := s.latestPackage(f)
	s.Require().NoError(listings.ResolveSubmission(f.ctx, s.deps.DB, f.mp.AppID, f.mp.SaaSProductID, created))
	s.Equal(created.Hash, created.SubmittedHash)
	s.Equal(f.mp.SaaSProductID, created.SubmittedProductID)
	s.Equal(createID, created.ChangeSetID)

	noProduct := s.latestPackage(f)
	s.Require().NoError(listings.ResolveSubmission(f.ctx, s.deps.DB, f.mp.AppID, "", noProduct))
	s.Empty(noProduct.SubmittedHash)

	submitted := s.stage(f, listings.StageRequest{Submit: true, Force: true})
	s.Require().NotEqual(createID, submitted.ChangeSetID)
	accepted := s.latestPackage(f)
	s.Require().NoError(listings.ResolveSubmission(f.ctx, s.deps.DB, f.mp.AppID, f.mp.SaaSProductID, accepted))
	s.Equal(submitted.ChangeSetID, accepted.ChangeSetID)

	s.setChangeSetStatus(f, submitted.ChangeSetID, app.AWSMarketplaceChangeSetStatusCancelled)
	rejected := s.latestPackage(f)
	s.Require().NoError(listings.ResolveSubmission(f.ctx, s.deps.DB, f.mp.AppID, f.mp.SaaSProductID, rejected))
	s.Equal(createID, rejected.ChangeSetID)
	s.Equal(rejected.Hash, rejected.SubmittedHash)

	s.setChangeSetStatus(f, createID, app.AWSMarketplaceChangeSetStatusFailed)
	none := s.latestPackage(f)
	s.Require().NoError(listings.ResolveSubmission(f.ctx, s.deps.DB, f.mp.AppID, f.mp.SaaSProductID, none))
	s.Empty(none.SubmittedHash)
	s.Empty(none.SubmittedProductID)
	s.Empty(none.ChangeSetID)
}
