package listings_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
)

func quickLaunchOption(entity map[string]any) map[string]any {
	return entity["Versions"].([]any)[0].(map[string]any)["DeliveryOptions"].([]any)[0].(map[string]any)
}

func setLiveTemplates(f *autoPublishFixture, titles ...string) {
	var templates []any
	for i, title := range titles {
		templates = append(templates, map[string]any{
			"Type":        "CloudFormation@1.0",
			"Title":       title,
			"TemplateUrl": fmt.Sprintf("https://awsmp-cft.s3.amazonaws.com/live%d/template.json", i),
		})
	}
	quickLaunchOption(f.catalog.entities["prod-acme"])["DeploymentTemplates"] = templates
}

func (s *ReconcileTestSuite) applyStarted(f *autoPublishFixture) {
	s.Require().NotEmpty(f.catalog.started)
	last := f.catalog.started[len(f.catalog.started)-1]
	details := last.changes[0].Details.(map[string]any)["DeliveryOptions"].([]any)[0].(map[string]any)["Details"].(map[string]any)["SaaSUrlDeliveryOptionDetails"].(map[string]any)
	var templates []any
	for i, raw := range details["DeploymentTemplates"].([]any) {
		tpl := raw.(map[string]any)
		templates = append(templates, map[string]any{
			"Type":        "CloudFormation@1.0",
			"Title":       tpl["Title"],
			"TemplateUrl": fmt.Sprintf("https://awsmp-cft.s3.amazonaws.com/applied%d-%d/template.json", len(f.catalog.started), i),
		})
	}
	quickLaunchOption(f.catalog.entities["prod-acme"])["DeploymentTemplates"] = templates
	for id := range f.catalog.changeSets {
		f.catalog.changeSets[id].Status = awsmarketplace.ChangeSetSucceeded
	}
	s.Require().NoError(s.deps.DB.Model(&app.AppAWSMarketplaceChangeSet{}).
		Where(app.AppAWSMarketplaceChangeSet{AppID: f.mp.AppID}).
		Update("status", app.AWSMarketplaceChangeSetStatusSucceeded).Error)
}

func (s *ReconcileTestSuite) revisions(f *autoPublishFixture) []app.AppAWSMarketplaceTemplateRevision {
	revs, err := listings.Revisions(context.Background(), s.deps.DB, f.mp.AppID)
	s.Require().NoError(err)
	return revs
}

func (s *ReconcileTestSuite) appTitleBase(f *autoPublishFixture) string {
	base, err := listings.AppTemplateTitleBase(context.Background(), s.deps.DB, f.mp.AppID)
	s.Require().NoError(err)
	return base
}

func (s *ReconcileTestSuite) TestStageAddsDatedTemplateRevision() {
	f := s.newAutoPublishFixture(false)
	setLiveTemplates(f, "Acme install")

	staged := s.stage(f, listings.StageRequest{Submit: true})
	s.Require().Len(f.catalog.started, 1)
	details := f.catalog.started[0].changes[0].Details.(map[string]any)["DeliveryOptions"].([]any)[0].(map[string]any)["Details"].(map[string]any)["SaaSUrlDeliveryOptionDetails"].(map[string]any)
	templates := details["DeploymentTemplates"].([]any)
	s.Require().Len(templates, 2)
	today := s.appTitleBase(f) + " " + time.Now().UTC().Format(time.DateOnly)
	s.Equal(today, templates[0].(map[string]any)["Title"])
	s.Equal(staged.TemplateURL, templates[0].(map[string]any)["CloudFormationDetails"].(map[string]any)["TemplateUrl"])
	s.Equal("Acme install", templates[1].(map[string]any)["Title"])

	revs := s.revisions(f)
	s.Require().Len(revs, 2)
	s.Equal(today, revs[0].Title)
	s.Equal(app.AWSMarketplaceTemplateRevisionStatusPending, revs[0].Status)
	s.Equal(staged.ChangeSetID, revs[0].ChangeSetID)
	s.Equal(staged.KeyPrefix, revs[0].KeyPrefix)
	s.Equal(staged.Hash, revs[0].PackageHash)
	s.Equal("Acme install", revs[1].Title)
	s.Equal(app.AWSMarketplaceTemplateRevisionStatusLive, revs[1].Status)
	s.True(revs[1].Newest)

	s.applyStarted(f)
	revs = s.revisions(f)
	s.Equal(app.AWSMarketplaceTemplateRevisionStatusLive, revs[0].Status)
	s.True(revs[0].Newest)

	f.template = `{"Resources":{"Changed":{}}}`
	s.stage(f, listings.StageRequest{Submit: true})
	s.Require().Len(f.catalog.started, 2)
	revs = s.revisions(f)
	s.Require().Len(revs, 3)
	s.Equal(today+".2", revs[0].Title)
}

func (s *ReconcileTestSuite) TestStageSkipsRevisionForUnchangedStack() {
	f := s.newAutoPublishFixture(false)
	f.template = fmt.Sprintf(`{"Resources":{},"Metadata":{"config":%q}}`, f.mp.AppConfigID)
	s.stage(f, listings.StageRequest{Submit: true})
	s.applyStarted(f)
	s.Require().Len(f.catalog.started, 1)
	before := len(s.revisions(f))

	next := s.deps.Seeder.CreateBareAppConfig(f.ctx, s.T(), f.mp.AppID)
	f.mp.AppConfigID = next.ID
	f.template = fmt.Sprintf(`{"Resources":{},"Metadata":{"config":%q}}`, next.ID)
	staged := s.stage(f, listings.StageRequest{Submit: true})
	s.False(staged.Changed)
	s.Len(f.catalog.started, 1)
	s.Len(s.revisions(f), before)

	forced := s.stage(f, listings.StageRequest{Submit: true, Force: true})
	s.Require().Len(f.catalog.started, 2)
	revs := s.revisions(f)
	s.Require().Len(revs, before+1)
	s.Equal(forced.ChangeSetID, revs[0].ChangeSetID)
	s.Equal(staged.Hash, revs[0].PackageHash)
}

func (s *ReconcileTestSuite) TestStageRepublishesRolledBackTemplate() {
	f := s.newAutoPublishFixture(false)
	good := s.stage(f, listings.StageRequest{Submit: true})
	s.applyStarted(f)

	f.template = `{"Resources":{"Bad":{}}}`
	bad := s.stage(f, listings.StageRequest{Submit: true})
	s.applyStarted(f)
	s.Require().Len(f.catalog.started, 2)
	revs := s.revisions(f)
	s.Require().True(revs[0].Newest)
	s.Equal(bad.Hash, revs[0].PackageHash)

	f.template = `{"Resources":{}}`
	rolledBack := s.stage(f, listings.StageRequest{Submit: true})
	s.Equal(good.Hash, rolledBack.Hash)
	s.Require().Len(f.catalog.started, 3, "an older package is published again instead of being skipped")
	revs = s.revisions(f)
	s.Equal(good.Hash, revs[0].PackageHash)
	s.Equal(app.AWSMarketplaceTemplateRevisionStatusPending, revs[0].Status)
	s.Equal(rolledBack.ChangeSetID, revs[0].ChangeSetID)

	s.applyStarted(f)
	revs = s.revisions(f)
	s.True(revs[0].Newest)
	s.Equal(good.Hash, revs[0].PackageHash)
	var badRev *app.AppAWSMarketplaceTemplateRevision
	for i := range revs {
		if revs[i].PackageHash == bad.Hash {
			badRev = &revs[i]
		}
	}
	s.Require().NotNil(badRev)
	s.False(badRev.Newest, "the bad template is no longer newest, so it can be retired")

	again := s.stage(f, listings.StageRequest{Submit: true})
	s.Len(f.catalog.started, 3, "the republished package is newest, so publishing it again is a no-op")
	s.Equal(rolledBack.ChangeSetID, again.ChangeSetID)
}

func (s *ReconcileTestSuite) TestStageRetriesTemplateRejectedAfterPublish() {
	f := s.newAutoPublishFixture(false)
	first := s.stage(f, listings.StageRequest{Submit: true})
	s.Require().Len(f.catalog.started, 1)
	f.catalog.changeSets[first.ChangeSetID].Status = awsmarketplace.ChangeSetFailed

	retried := s.stage(f, listings.StageRequest{Submit: true})
	s.Require().Len(f.catalog.started, 2, "the change set is read from AWS, so its failure is seen without a separate refresh")
	s.NotEqual(first.ChangeSetID, retried.ChangeSetID)
	revs := s.revisions(f)
	s.Equal(retried.ChangeSetID, revs[0].ChangeSetID)
	s.Equal(app.AWSMarketplaceTemplateRevisionStatusPending, revs[0].Status)
	titles := map[string]int{}
	for _, r := range revs {
		titles[r.Title]++
	}
	s.Equal(1, titles[revs[0].Title], "the failed revision is reused, not duplicated")
}

func (s *ReconcileTestSuite) TestStageForceResubmitsStalePendingTemplate() {
	f := s.newAutoPublishFixture(false)
	first := s.stage(f, listings.StageRequest{Submit: true})
	delete(f.catalog.changeSets, first.ChangeSetID)

	again := s.stage(f, listings.StageRequest{Submit: true})
	s.Len(f.catalog.started, 1, "a pending change set that cannot be read is not resubmitted without force")
	s.Equal(first.ChangeSetID, again.ChangeSetID)

	forced := s.stage(f, listings.StageRequest{Submit: true, Force: true})
	s.Require().Len(f.catalog.started, 2)
	revs := s.revisions(f)
	s.Equal(forced.ChangeSetID, revs[0].ChangeSetID)
	pending := 0
	for _, r := range revs {
		if r.Status == app.AWSMarketplaceTemplateRevisionStatusPending {
			pending++
		}
	}
	s.Equal(1, pending, "force reuses the stale pending revision")
}

func (s *ReconcileTestSuite) liveTemplateTitles(f *autoPublishFixture) []string {
	var titles []string
	for _, raw := range quickLaunchOption(f.catalog.entities["prod-acme"])["DeploymentTemplates"].([]any) {
		titles = append(titles, raw.(map[string]any)["Title"].(string))
	}
	return titles
}

// seedTemplateInstalls moves the fixture to a full app config, which installs
// need, and seeds one install reporting each Quick Launch key prefix.
func (s *ReconcileTestSuite) seedTemplateInstalls(f *autoPublishFixture, keyPrefixes ...string) {
	a := &app.App{}
	s.Require().NoError(s.deps.DB.First(a, "id = ?", f.mp.AppID).Error)
	cfg := s.deps.Seeder.CreateAppConfig(f.ctx, s.T(), a.ID)
	mp := *f.mp
	mp.ID, mp.AppConfigID = "", cfg.ID
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(&mp).Error)
	f.mp = &mp
	for _, prefix := range keyPrefixes {
		install := s.deps.Seeder.CreateInstall(f.ctx, s.T(), a)
		s.Require().NoError(s.deps.DB.Model(&app.Install{ID: install.ID}).
			Update("aws_marketplace_template", &app.InstallAWSMarketplaceTemplate{KeyPrefix: prefix}).Error)
	}
}

func (s *ReconcileTestSuite) TestAutoPublishRetiresUnusedTemplateAtLimit() {
	f := s.newAutoPublishFixture(true)
	var titles []string
	for i := range awsmarketplace.MaxQuickLaunchTemplates {
		titles = append(titles, fmt.Sprintf("Acme 2026-11-%02d", awsmarketplace.MaxQuickLaunchTemplates-i))
	}
	setLiveTemplates(f, titles...)
	scope := listings.RevisionScope{OrgID: f.mp.OrgID, AppID: f.mp.AppID, ProductID: "prod-acme", DeliveryOptionID: "do-ql"}
	_, _, err := listings.SyncRevisions(f.ctx, s.deps.DB, scope, f.catalog.entities["prod-acme"])
	s.Require().NoError(err)

	s.seedTemplateInstalls(f, fmt.Sprintf("live%d/", awsmarketplace.MaxQuickLaunchTemplates-1))

	res := s.autoPublish(f)
	s.Equal(listings.NextWait, res.Next)
	s.Require().Len(f.catalog.started, 1)

	revs := s.revisions(f)
	retiring := map[string]app.AppAWSMarketplaceTemplateRevision{}
	for _, r := range revs {
		if r.Status == app.AWSMarketplaceTemplateRevisionStatusRetiring {
			retiring[r.Title] = r
		}
	}
	s.Require().Len(retiring, 1)
	s.Contains(retiring, "Acme 2026-11-02", "the oldest template an install runs is kept")
	s.Equal(res.ChangeSetID, retiring["Acme 2026-11-02"].RetireChangeSetID)

	s.applyStarted(f)
	live := s.liveTemplateTitles(f)
	s.Len(live, awsmarketplace.MaxQuickLaunchTemplates)
	s.NotContains(live, "Acme 2026-11-02")
	s.Contains(live, "Acme 2026-11-01")
	_, _, err = listings.SyncRevisions(f.ctx, s.deps.DB, scope, f.catalog.entities["prod-acme"])
	s.Require().NoError(err)
	for _, r := range s.revisions(f) {
		if r.Title == "Acme 2026-11-02" {
			s.Equal(app.AWSMarketplaceTemplateRevisionStatusRetired, r.Status)
		}
	}
}

func (s *ReconcileTestSuite) TestAutoPublishAtLimitWithEveryTemplateInUseIsVisible() {
	f := s.newAutoPublishFixture(true)
	var titles []string
	for i := range awsmarketplace.MaxQuickLaunchTemplates {
		titles = append(titles, fmt.Sprintf("Acme 2026-11-%02d", awsmarketplace.MaxQuickLaunchTemplates-i))
	}
	setLiveTemplates(f, titles...)
	scope := listings.RevisionScope{OrgID: f.mp.OrgID, AppID: f.mp.AppID, ProductID: "prod-acme", DeliveryOptionID: "do-ql"}
	_, _, err := listings.SyncRevisions(f.ctx, s.deps.DB, scope, f.catalog.entities["prod-acme"])
	s.Require().NoError(err)

	var prefixes []string
	for i := 1; i < awsmarketplace.MaxQuickLaunchTemplates; i++ {
		prefixes = append(prefixes, fmt.Sprintf("live%d/", i))
	}
	s.seedTemplateInstalls(f, prefixes...)

	res := s.autoPublish(f)
	s.Equal(listings.NextDone, res.Next)
	s.Empty(f.catalog.started)
	sets := s.templateChangeSets(f)
	s.Require().Len(sets, 1)
	s.Equal(listings.AutoPublishFailureCode, sets[0].FailureCode)
	s.Contains(sets[0].FailureDescription, "installs still run every older template")
	s.Contains(sets[0].FailureDescription, "nuon marketplace templates retire")
}

func (s *ReconcileTestSuite) TestSyncRevisionsAdoptsOnce() {
	f := s.newAutoPublishFixture(false)
	setLiveTemplates(f, "Acme 2026-12-02", "Acme 2026-12-01")
	scope := listings.RevisionScope{OrgID: f.mp.OrgID, AppID: f.mp.AppID, ProductID: "prod-acme", DeliveryOptionID: "do-ql"}

	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, errs[i] = listings.SyncRevisions(f.ctx, s.deps.DB, scope, f.catalog.entities["prod-acme"])
		}()
	}
	wg.Wait()
	for _, err := range errs {
		s.Require().NoError(err)
	}
	s.Len(s.revisions(f), 2)

	dup := app.AppAWSMarketplaceTemplateRevision{OrgID: f.mp.OrgID, AppID: f.mp.AppID, SaaSProductID: "prod-acme", Title: "Acme 2026-12-02"}
	s.Require().Error(s.deps.DB.WithContext(f.ctx).Create(&dup).Error, "a second live revision with the same title is rejected")
}

func (s *ReconcileTestSuite) TestStageRefusesOverTemplateLimit() {
	f := s.newAutoPublishFixture(false)
	var titles []string
	for i := range awsmarketplace.MaxQuickLaunchTemplates {
		titles = append(titles, fmt.Sprintf("Acme 2026-11-%02d", i+1))
	}
	setLiveTemplates(f, titles...)

	_, err := listings.Stage(context.Background(), listings.StageDeps{
		DB:          s.deps.DB,
		L:           s.deps.L,
		URLs:        urls,
		CreatedByID: f.mp.CreatedByID,
		Compile: func(context.Context, string, string) ([]listings.PackageFile, error) {
			return []listings.PackageFile{{Key: listings.RootTemplateKey, Data: []byte(f.template)}}, nil
		},
		Seller: func(context.Context) (listings.Bucket, awsmarketplace.CatalogClient, error) {
			return f.bucket, f.catalog, nil
		},
	}, f.mp, listings.StageRequest{Submit: true})
	var userErr stderr.ErrUser
	s.Require().ErrorAs(err, &userErr)
	s.Contains(userErr.Description, "nuon marketplace templates retire")
	s.Empty(f.catalog.started)

	revs := s.revisions(f)
	s.Len(revs, awsmarketplace.MaxQuickLaunchTemplates)
	for _, r := range revs {
		s.Equal(app.AWSMarketplaceTemplateRevisionStatusLive, r.Status)
	}
}

func (s *ReconcileTestSuite) TestSyncRevisionsAdoptsAndRetires() {
	f := s.newAutoPublishFixture(false)
	setLiveTemplates(f, "Acme 2026-12-02", "Acme 2026-12-01")
	scope := listings.RevisionScope{OrgID: f.mp.OrgID, AppID: f.mp.AppID, ProductID: "prod-acme", DeliveryOptionID: "do-ql"}

	revs, live, err := listings.SyncRevisions(f.ctx, s.deps.DB, scope, f.catalog.entities["prod-acme"])
	s.Require().NoError(err)
	s.Len(live, 2)
	s.Require().Len(revs, 2)
	s.Equal("Acme 2026-12-02", revs[0].Title)
	s.True(revs[0].Newest)
	s.Equal("do-ql", revs[1].DeliveryOptionID)
	s.True(strings.HasSuffix(revs[1].MarketplaceTemplateURL, "/live1/template.json"))

	setLiveTemplates(f, "Acme 2026-12-02")
	revs, _, err = listings.SyncRevisions(f.ctx, s.deps.DB, scope, f.catalog.entities["prod-acme"])
	s.Require().NoError(err)
	s.Require().Len(revs, 2)
	s.Equal(app.AWSMarketplaceTemplateRevisionStatusLive, revs[0].Status)
	s.Equal(app.AWSMarketplaceTemplateRevisionStatusRetired, revs[1].Status)
	s.NotNil(revs[1].RetiredAt)

	setLiveTemplates(f, "Acme 2026-12-02", "Acme 2026-12-01")
	revs, _, err = listings.SyncRevisions(f.ctx, s.deps.DB, scope, f.catalog.entities["prod-acme"])
	s.Require().NoError(err)
	s.Equal(app.AWSMarketplaceTemplateRevisionStatusLive, revs[1].Status)
	s.Nil(revs[1].RetiredAt)
}

func (s *ReconcileTestSuite) TestStageSubmitDeliveryURLs() {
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
			f := s.newAutoPublishFixture(false)
			f.mp.FulfillmentURL = tc.setup
			f.mp.LaunchURL = tc.launch

			staged := s.stage(f, listings.StageRequest{Submit: true})
			s.Require().Len(f.catalog.started, 1)
			details := f.catalog.started[0].changes[0].Details.(map[string]any)["DeliveryOptions"].([]any)[0].(map[string]any)["Details"].(map[string]any)["SaaSUrlDeliveryOptionDetails"].(map[string]any)
			s.Equal(tc.want.FulfillmentURL, details["FulfillmentUrl"])
			s.Equal(tc.want.LaunchURL, details["LaunchUrl"])

			var cs app.AppAWSMarketplaceChangeSet
			s.Require().NoError(s.deps.DB.Where(app.AppAWSMarketplaceChangeSet{AppID: f.mp.AppID, ChangeSetID: staged.ChangeSetID}).First(&cs).Error)
			s.Equal(tc.want.FulfillmentURL, cs.FulfillmentURL)
			s.Equal(tc.want.LaunchURL, cs.LaunchURL)

			s.applyStarted(f)
			ql := quickLaunchOption(f.catalog.entities["prod-acme"])
			ql["FulfillmentUrl"] = tc.want.FulfillmentURL
			ql["LaunchUrl"] = tc.want.LaunchURL

			s.stage(f, listings.StageRequest{Submit: true})
			s.Len(f.catalog.started, 1)
		})
	}
}
