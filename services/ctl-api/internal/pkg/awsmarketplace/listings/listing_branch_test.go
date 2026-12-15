package listings_test

import (
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/labels"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
)

type syncedConfig struct {
	appConfigID string
	mpConfigID  string
}

func (s *ReconcileTestSuite) newBranch(f *fixture, name string) *app.AppBranch {
	b := &app.AppBranch{OrgID: f.mp.OrgID, AppID: f.appID, Name: name}
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(b).Error)
	return b
}

func (s *ReconcileTestSuite) syncBranch(f *fixture, b *app.AppBranch, source, listingBranch, title string) syncedConfig {
	cfg := &app.AppConfig{
		AppID:       f.appID,
		AppBranchID: generics.NewNullString(b.ID),
		Status:      app.AppConfigStatusActive,
		StatusV2:    app.NewCompositeStatus(f.ctx, app.Status(app.AppConfigStatusActive)),
		CLIVersion:  "development",
		Labeled:     labels.Labeled{Labels: labels.Labels{"source": source}},
	}
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(cfg).Error)

	l := listingConfig()
	l.Title = title
	mp := &app.AppAWSMarketplaceConfig{
		OrgID: f.mp.OrgID, AppID: f.appID, AppConfigID: cfg.ID,
		SellerCloudConnectionID: "cc-acme", ListingBranch: listingBranch, Listing: l,
	}
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(mp).Error)
	return syncedConfig{appConfigID: cfg.ID, mpConfigID: mp.ID}
}

func (s *ReconcileTestSuite) syncBranchWithoutMarketplace(f *fixture, b *app.AppBranch) string {
	cfg := &app.AppConfig{
		AppID:       f.appID,
		AppBranchID: generics.NewNullString(b.ID),
		Status:      app.AppConfigStatusActive,
		StatusV2:    app.NewCompositeStatus(f.ctx, app.Status(app.AppConfigStatusActive)),
		CLIVersion:  "development",
		Labeled:     labels.Labeled{Labels: labels.Labels{"source": string(app.AppBranchRunTypeGit)}},
	}
	s.Require().NoError(s.deps.DB.WithContext(f.ctx).Create(cfg).Error)
	return cfg.ID
}

func (s *ReconcileTestSuite) currentMPConfigID(f *fixture) string {
	cur, err := listings.CurrentConfig(f.ctx, s.deps.DB, f.appID)
	s.Require().NoError(err)
	return cur.ID
}

func (s *ReconcileTestSuite) drives(f *fixture, appConfigID string) bool {
	ok, err := listings.DrivesListing(f.ctx, s.deps.DB, f.appID, appConfigID)
	s.Require().NoError(err)
	return ok
}

func (s *ReconcileTestSuite) TestListingBranchSurvivesAlternatingSyncs() {
	f := s.newFixture(listingConfig(), createdListing())
	main := s.newBranch(f, "main")
	staging := s.newBranch(f, "staging")
	git := string(app.AppBranchRunTypeGit)

	for i, stagingListingBranch := range []string{"", "main"} {
		mainCfg := s.syncBranch(f, main, git, "main", "Acme Enterprise")
		stagingCfg := s.syncBranch(f, staging, git, stagingListingBranch, "Acme Staging")

		s.Equal(mainCfg.mpConfigID, s.currentMPConfigID(f), "round %d: staging synced last", i)
		s.False(s.drives(f, stagingCfg.appConfigID))
		s.True(s.drives(f, mainCfg.appConfigID))

		res := s.reconcile(f, "")
		s.Equal(listings.NextDone, res.Next)
		s.Empty(f.catalog.started, "round %d: the listing must not follow the staging title", i)
	}
}

func (s *ReconcileTestSuite) TestListingBranchNewestOnBranchWins() {
	f := s.newFixture(listingConfig(), createdListing())
	main := s.newBranch(f, "main")
	staging := s.newBranch(f, "staging")
	git := string(app.AppBranchRunTypeGit)

	s.syncBranch(f, main, git, "main", "Acme Enterprise")
	newest := s.syncBranch(f, main, git, "main", "Acme Enterprise Renamed")
	s.syncBranch(f, staging, git, "main", "Acme Staging")

	s.Equal(newest.mpConfigID, s.currentMPConfigID(f))
	s.True(s.drives(f, newest.appConfigID))
}

func (s *ReconcileTestSuite) TestListingBranchIgnoresPreview() {
	f := s.newFixture(listingConfig(), createdListing())
	main := s.newBranch(f, "main")

	live := s.syncBranch(f, main, string(app.AppBranchRunTypeGit), "main", "Acme Enterprise")
	preview := s.syncBranch(f, main, string(app.AppBranchRunTypeGitPreview), "main", "Acme Preview")

	s.Equal(live.mpConfigID, s.currentMPConfigID(f))
	s.True(s.drives(f, live.appConfigID))
	s.False(s.drives(f, preview.appConfigID))
}

func (s *ReconcileTestSuite) TestListingBranchNamingOtherBranchNeverWinsFallback() {
	f := s.newFixture(listingConfig(), createdListing())
	main := s.newBranch(f, "main")
	staging := s.newBranch(f, "staging")
	git := string(app.AppBranchRunTypeGit)

	mainCfg := s.syncBranch(f, main, git, "", "Acme Enterprise")
	stagingCfg := s.syncBranch(f, staging, git, "main", "Acme Staging")

	s.Equal(mainCfg.mpConfigID, s.currentMPConfigID(f))
	s.True(s.drives(f, mainCfg.appConfigID))
	s.False(s.drives(f, stagingCfg.appConfigID))
}

func (s *ReconcileTestSuite) TestListingBranchNamedBeforeOwnerSyncsDoesNotDrive() {
	f := s.newFixture(listingConfig(), createdListing())
	main := s.newBranch(f, "main")
	staging := s.newBranch(f, "staging")
	git := string(app.AppBranchRunTypeGit)

	stagingCfg := s.syncBranch(f, staging, git, "main", "Acme Staging")

	s.NotEqual(stagingCfg.mpConfigID, s.currentMPConfigID(f))
	s.False(s.drives(f, stagingCfg.appConfigID))

	res := s.reconcile(f, "")
	s.Equal(listings.NextDone, res.Next)
	s.Empty(f.catalog.started)

	mainCfg := s.syncBranch(f, main, git, "main", "Acme Enterprise")
	s.Equal(mainCfg.mpConfigID, s.currentMPConfigID(f))
	s.True(s.drives(f, mainCfg.appConfigID))
	s.False(s.drives(f, stagingCfg.appConfigID))
}

func (s *ReconcileTestSuite) TestListingBranchNamingOtherBranchSkippedForOlderEligible() {
	f := s.newFixture(listingConfig(), createdListing())
	main := s.newBranch(f, "main")
	staging := s.newBranch(f, "staging")
	git := string(app.AppBranchRunTypeGit)

	older := s.syncBranch(f, staging, git, "", "Acme Staging")
	hijack := s.syncBranch(f, main, git, "staging", "Acme Hijack")

	s.Equal(older.mpConfigID, s.currentMPConfigID(f))
	s.True(s.drives(f, older.appConfigID))
	s.False(s.drives(f, hijack.appConfigID))
}

func (s *ReconcileTestSuite) TestUnsetListingBranchKeepsNewestWins() {
	f := s.newFixture(listingConfig(), createdListing())
	main := s.newBranch(f, "main")
	staging := s.newBranch(f, "staging")
	git := string(app.AppBranchRunTypeGit)

	for _, title := range []string{"Acme Enterprise", "Acme Staging"} {
		s.syncBranch(f, main, git, "", "Acme Enterprise")
		stagingCfg := s.syncBranch(f, staging, git, "", title)

		s.Equal(stagingCfg.mpConfigID, s.currentMPConfigID(f))
		s.True(s.drives(f, stagingCfg.appConfigID))
	}

	res := s.reconcile(f, "")
	s.NotEqual(listings.NextDone, res.Next)
	s.NotEmpty(f.catalog.started)
}

func (s *ReconcileTestSuite) TestListingBranchDroppedDoesNotHandListingToOtherBranch() {
	f := s.newFixture(listingConfig(), createdListing())
	main := s.newBranch(f, "main")
	staging := s.newBranch(f, "staging")
	git := string(app.AppBranchRunTypeGit)

	s.syncBranch(f, main, git, "main", "Acme Enterprise")
	stagingCfg := s.syncBranch(f, staging, git, "main", "Acme Staging")
	s.NotEqual(stagingCfg.mpConfigID, s.currentMPConfigID(f))

	mainNoMP := s.syncBranchWithoutMarketplace(f, main)
	_, err := listings.CurrentConfig(f.ctx, s.deps.DB, f.appID)
	s.ErrorIs(err, gorm.ErrRecordNotFound)
	s.True(s.drives(f, mainNoMP))
	s.False(s.drives(f, stagingCfg.appConfigID))

	stagingCfg = s.syncBranch(f, staging, git, "main", "Acme Staging")
	_, err = listings.CurrentConfig(f.ctx, s.deps.DB, f.appID)
	s.ErrorIs(err, gorm.ErrRecordNotFound)
	s.False(s.drives(f, stagingCfg.appConfigID))
}

func (s *ReconcileTestSuite) TestListingBranchDroppedFallsBackToUnsetConfig() {
	f := s.newFixture(listingConfig(), createdListing())
	main := s.newBranch(f, "main")
	staging := s.newBranch(f, "staging")
	git := string(app.AppBranchRunTypeGit)

	s.syncBranch(f, main, git, "main", "Acme Enterprise")
	s.syncBranchWithoutMarketplace(f, main)
	s.syncBranch(f, staging, git, "main", "Acme Hijack")
	unset := s.syncBranch(f, staging, git, "", "Acme Staging")

	s.Equal(unset.mpConfigID, s.currentMPConfigID(f))
	s.True(s.drives(f, unset.appConfigID))
}
