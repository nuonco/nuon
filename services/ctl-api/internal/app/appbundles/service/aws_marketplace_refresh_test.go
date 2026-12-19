package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
)

type describeOnlyCatalog struct {
	awsmarketplace.CatalogClient
	changeSet *awsmarketplace.ChangeSet
	err       error
}

func (c *describeOnlyCatalog) DescribeChangeSet(context.Context, string) (*awsmarketplace.ChangeSet, error) {
	return c.changeSet, c.err
}

func (s *AppBundlesServiceTestSuite) TestMarketplaceImageRelease() {
	seed, db := s.service.Seeder, s.service.DB.WithContext(s.ctx)
	a := seed.CreateApp(s.ctx, s.T())
	cfg := seed.CreateBareAppConfig(s.ctx, s.T(), a.ID)
	mp := &app.AppAWSMarketplaceConfig{AppID: a.ID, AppConfigID: cfg.ID, ContainerProductID: "prod-acme", RepositoryPrefix: "acme/addon"}
	s.Require().NoError(db.Create(mp).Error)
	component := seed.CreateComponent(s.ctx, s.T(), a.ID, app.ComponentTypeExternalImage)
	conn := seed.CreateExternalImageComponentConfigConnection(s.ctx, s.T(), component.ID, cfg.ID)
	build := seed.CreateComponentBuild(s.ctx, s.T(), conn.ID)
	digest := "sha256:" + strings.Repeat("b", 64)
	s.Require().NoError(db.Model(build).Updates(app.ComponentBuild{Status: app.ComponentBuildStatusActive, SourceImage: "nginx", SourceDigest: digest}).Error)
	rr := s.makeRequest(http.MethodGet, "/v1/apps/"+a.ID+"/aws-marketplace/images", nil)
	s.Require().Equal(http.StatusOK, rr.Code, rr.Body.String())
	var targets []AWSMarketplaceImageTarget
	s.Require().NoError(json.Unmarshal(rr.Body.Bytes(), &targets))
	repo := app.AWSMarketplaceECRDomain + "/acme/addon/" + component.Name
	s.Require().Equal([]AWSMarketplaceImageTarget{{BuildID: build.ID, Source: "docker.io/library/nginx@" + digest, Destination: repo + ":" + build.ID, Kind: AWSMarketplaceTargetKindImage, Digest: digest}}, targets)
	req := CreateAWSMarketplaceContainerVersionRequest{AppBuildIDs: []string{build.ID}, Images: []string{targets[0].Destination}}
	s.True(req.matchesTargets(targets))
	req.Images[0] = repo + ":wrong"
	s.False(req.matchesTargets(targets))
	read := func() app.ComponentBuild {
		var b app.ComponentBuild
		s.Require().NoError(db.First(&b, "id = ?", build.ID).Error)
		return b
	}
	for _, status := range []string{"FAILED", "SUCCEEDED"} {
		cs := &app.AppAWSMarketplaceChangeSet{OrgID: s.testOrg.ID, AppID: a.ID, AppConfigID: cfg.ID, ChangeSetID: "cs-" + a.ID + status, EntityID: mp.ContainerProductID, Kind: app.AWSMarketplaceChangeSetKindContainerVersion}
		s.Require().NoError(s.service.AppBundlesService.trackImageRelease(s.ctx, cs, targets))
		pending := read()
		s.Equal(cs.ChangeSetID, pending.MarketplaceChangeSetID)
		s.False(pending.MarketplaceScanFailed)
		s.Empty(pending.MarketplaceRepository)
		s.Empty(pending.MarketplaceDigest)
		catalog := &describeOnlyCatalog{changeSet: &awsmarketplace.ChangeSet{Status: status}}
		_, err := listings.RefreshChangeSet(s.ctx, db, s.service.L, catalog, cs, 0)
		s.Require().NoError(err)
		got := read()
		if status == "FAILED" {
			s.True(got.MarketplaceScanFailed)
			s.Empty(got.MarketplaceRepository)
			s.Empty(got.MarketplaceDigest)
			continue
		}
		s.Equal(repo, got.MarketplaceRepository)
		s.Equal(digest, got.MarketplaceDigest)
		s.Empty(got.MarketplaceChangeSetID)
	}
}

func (s *AppBundlesServiceTestSuite) TestMarketplaceArtifactRelease() {
	seed, db := s.service.Seeder, s.service.DB.WithContext(s.ctx)
	a := seed.CreateApp(s.ctx, s.T())
	s.Require().NoError(db.Create(&app.AppRepository{OrgID: s.testOrg.ID, AppID: a.ID, RepositoryURI: "111122223333.dkr.ecr.us-west-2.amazonaws.com/acme/app", Region: "us-west-2"}).Error)
	cfg := seed.CreateBareAppConfig(s.ctx, s.T(), a.ID)
	mp := &app.AppAWSMarketplaceConfig{AppID: a.ID, AppConfigID: cfg.ID, ContainerProductID: "prod-acme", RepositoryPrefix: "acme/addon"}
	s.Require().NoError(db.Create(mp).Error)
	component := seed.CreateComponent(s.ctx, s.T(), a.ID, app.ComponentTypeTerraformModule)
	conn := seed.CreateTerraformComponentConfigConnection(s.ctx, s.T(), component.ID, cfg.ID)
	build := seed.CreateComponentBuild(s.ctx, s.T(), conn.ID)
	s.Require().NoError(db.Model(build).Updates(app.ComponentBuild{Status: app.ComponentBuildStatusActive}).Error)
	digest := "sha256:" + strings.Repeat("d", 64)
	svc := s.service.AppBundlesService
	prev := svc.resolveArtifact
	s.T().Cleanup(func() { svc.resolveArtifact = prev })
	svc.resolveArtifact = func(_ context.Context, repo *app.AppRepository, buildID string) (string, error) {
		s.Equal(build.ID, buildID)
		s.Equal("111122223333.dkr.ecr.us-west-2.amazonaws.com/acme/app", repo.RepositoryURI)
		return digest, nil
	}

	rr := s.makeRequest(http.MethodGet, "/v1/apps/"+a.ID+"/aws-marketplace/images", nil)
	s.Require().Equal(http.StatusOK, rr.Code, rr.Body.String())
	var targets []AWSMarketplaceImageTarget
	s.Require().NoError(json.Unmarshal(rr.Body.Bytes(), &targets))
	repo := app.AWSMarketplaceECRDomain + "/acme/addon/" + component.Name
	s.Require().Equal([]AWSMarketplaceImageTarget{{
		BuildID: build.ID, Source: "111122223333.dkr.ecr.us-west-2.amazonaws.com/acme/app@" + digest,
		Destination: repo + ":" + build.ID, Kind: AWSMarketplaceTargetKindArtifact, Digest: digest,
	}}, targets)

	rr = s.makeRequest(http.MethodPost, "/v1/apps/"+a.ID+"/aws-marketplace/artifacts/bldmissing", nil)
	s.Equal(http.StatusNotFound, rr.Code, rr.Body.String())

	cs := &app.AppAWSMarketplaceChangeSet{OrgID: s.testOrg.ID, AppID: a.ID, AppConfigID: cfg.ID, ChangeSetID: "cs-" + a.ID, EntityID: mp.ContainerProductID, Kind: app.AWSMarketplaceChangeSetKindContainerVersion}
	s.Require().NoError(svc.trackImageRelease(s.ctx, cs, targets))
	var pending app.ComponentBuild
	s.Require().NoError(db.First(&pending, "id = ?", build.ID).Error)
	s.Empty(pending.MarketplaceRepository)
	s.Equal(digest, pending.MarketplaceDigest)
	_, err := listings.RefreshChangeSet(s.ctx, db, s.service.L, &describeOnlyCatalog{changeSet: &awsmarketplace.ChangeSet{Status: "SUCCEEDED"}}, cs, 0)
	s.Require().NoError(err)
	var got app.ComponentBuild
	s.Require().NoError(db.First(&got, "id = ?", build.ID).Error)
	s.Equal(repo, got.MarketplaceRepository)
	s.Equal(digest, got.MarketplaceDigest)
}

func (s *AppBundlesServiceTestSuite) TestMarketplaceSandboxRelease() {
	seed, db := s.service.Seeder, s.service.DB.WithContext(s.ctx)
	a := seed.CreateApp(s.ctx, s.T())
	s.Require().NoError(db.Create(&app.AppRepository{OrgID: s.testOrg.ID, AppID: a.ID, RepositoryURI: "111122223333.dkr.ecr.us-west-2.amazonaws.com/acme/app", Region: "us-west-2"}).Error)
	cfg := seed.CreateBareAppConfig(s.ctx, s.T(), a.ID)
	mp := &app.AppAWSMarketplaceConfig{AppID: a.ID, AppConfigID: cfg.ID, ContainerProductID: "prod-acme", RepositoryPrefix: "acme/addon"}
	s.Require().NoError(db.Create(mp).Error)
	sandboxCfg := seed.CreateAppSandboxConfig(s.ctx, s.T(), a.ID, cfg.ID)
	build := &app.AppSandboxBuild{OrgID: s.testOrg.ID, AppID: a.ID, AppConfigID: cfg.ID, AppSandboxConfigID: sandboxCfg.ID, Status: app.AppSandboxBuildStatusActive, StatusDescription: "built"}
	s.Require().NoError(db.Create(build).Error)
	digest := "sha256:" + strings.Repeat("e", 64)
	svc := s.service.AppBundlesService
	prev := svc.resolveArtifact
	s.T().Cleanup(func() { svc.resolveArtifact = prev })
	svc.resolveArtifact = func(context.Context, *app.AppRepository, string) (string, error) { return digest, nil }

	targets, err := svc.marketplaceImageTargets(s.ctx, mp)
	s.Require().NoError(err)
	repo := app.AWSMarketplaceECRDomain + "/acme/addon/nuon-sandbox"
	s.Require().Len(targets, 1)
	s.Equal(repo+":"+build.ID, targets[0].Destination)
	s.Equal(AWSMarketplaceTargetKindArtifact, targets[0].Kind)

	read := func() app.AppSandboxBuild {
		var b app.AppSandboxBuild
		s.Require().NoError(db.First(&b, "id = ?", build.ID).Error)
		return b
	}
	for _, status := range []string{"FAILED", "SUCCEEDED"} {
		cs := &app.AppAWSMarketplaceChangeSet{OrgID: s.testOrg.ID, AppID: a.ID, AppConfigID: cfg.ID, ChangeSetID: "cs-" + a.ID + status, EntityID: mp.ContainerProductID, Kind: app.AWSMarketplaceChangeSetKindContainerVersion}
		s.Require().NoError(svc.trackImageRelease(s.ctx, cs, targets))
		s.Empty(read().MarketplaceRepository)
		s.Equal(cs.ChangeSetID, read().MarketplaceChangeSetID)
		_, err = listings.RefreshChangeSet(s.ctx, db, s.service.L, &describeOnlyCatalog{changeSet: &awsmarketplace.ChangeSet{Status: status}}, cs, 0)
		s.Require().NoError(err)
		s.Equal(status == "FAILED", read().MarketplaceScanFailed)
	}
	s.Equal(repo, read().MarketplaceRepository)
	s.Equal(digest, read().MarketplaceDigest)
	s.Empty(read().MarketplaceChangeSetID)

	again := &app.AppAWSMarketplaceChangeSet{OrgID: s.testOrg.ID, AppID: a.ID, AppConfigID: cfg.ID, ChangeSetID: "cs-" + a.ID + "again", EntityID: mp.ContainerProductID, Kind: app.AWSMarketplaceChangeSetKindContainerVersion}
	s.Require().NoError(svc.trackImageRelease(s.ctx, again, targets))
	s.Equal(repo, read().MarketplaceRepository)
}

func (s *AppBundlesServiceTestSuite) TestRefreshMarketplaceChangeSetReleasesClaimOnError() {
	previous := time.Now().Add(-time.Minute).Truncate(time.Microsecond)
	cases := map[string]struct {
		refreshedAt *time.Time
		catalog     *describeOnlyCatalog
		wantErr     bool
		wantStatus  app.AWSMarketplaceChangeSetStatus
	}{
		"never refreshed": {
			catalog:    &describeOnlyCatalog{err: errors.New("throttled")},
			wantErr:    true,
			wantStatus: app.AWSMarketplaceChangeSetStatusApplying,
		},
		"refreshed before": {
			refreshedAt: &previous,
			catalog:     &describeOnlyCatalog{err: errors.New("throttled")},
			wantErr:     true,
			wantStatus:  app.AWSMarketplaceChangeSetStatusApplying,
		},
		"read succeeds": {
			refreshedAt: &previous,
			catalog:     &describeOnlyCatalog{changeSet: &awsmarketplace.ChangeSet{Status: awsmarketplace.ChangeSetSucceeded}},
			wantStatus:  app.AWSMarketplaceChangeSetStatusSucceeded,
		},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			a := s.service.Seeder.CreateApp(s.ctx, s.T())
			cs := &app.AppAWSMarketplaceChangeSet{
				OrgID: s.testOrg.ID, AppID: a.ID, ChangeSetID: "cs-" + a.ID, EntityID: "prod-acme",
				Kind: app.AWSMarketplaceChangeSetKindListingUpdate, Status: app.AWSMarketplaceChangeSetStatusApplying,
				RefreshedAt: tc.refreshedAt,
			}
			s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(cs).Error)

			err := s.service.AppBundlesService.refreshMarketplaceChangeSet(s.ctx, tc.catalog, cs)
			if tc.wantErr {
				s.Error(err)
			} else {
				s.NoError(err)
			}

			var got app.AppAWSMarketplaceChangeSet
			s.Require().NoError(s.service.DB.First(&got, "id = ?", cs.ID).Error)
			s.Equal(tc.wantStatus, got.Status)
			switch {
			case !tc.wantErr:
				s.Require().NotNil(got.RefreshedAt)
				s.True(got.RefreshedAt.After(previous))
			case tc.refreshedAt == nil:
				s.Nil(got.RefreshedAt)
			default:
				s.Require().NotNil(got.RefreshedAt)
				s.True(got.RefreshedAt.Equal(previous), "refreshed_at %s, want %s", got.RefreshedAt, previous)
			}
		})
	}
}
