package service

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
)

type revisionCatalog struct {
	awsmarketplace.CatalogClient
	entity  map[string]any
	started [][]awsmarketplace.Change
}

func (c *revisionCatalog) DescribeEntityRevision(context.Context, string) (map[string]any, string, error) {
	return c.entity, "rev-1", nil
}

func (c *revisionCatalog) StartChangeSet(_ context.Context, _, _ string, changes []awsmarketplace.Change) (string, error) {
	c.started = append(c.started, changes)
	return fmt.Sprintf("cs-retire-%d", len(c.started)), nil
}

func templatesEntity(titles ...string) map[string]any {
	var templates []any
	for i, title := range titles {
		templates = append(templates, map[string]any{
			"Type":        "CloudFormation@1.0",
			"Title":       title,
			"TemplateUrl": fmt.Sprintf("https://awsmp-cft.s3.amazonaws.com/rev%d/template.json", len(titles)-i),
		})
	}
	return map[string]any{"Versions": []any{map[string]any{"DeliveryOptions": []any{map[string]any{
		"Id": "do-ql", "QuickLaunchEnabled": true, "DeploymentTemplates": templates,
	}}}}}
}

func (s *AppBundlesServiceTestSuite) TestRecordMarketplaceTemplateIgnoresInvalidStackLocation() {
	mp := &app.AppAWSMarketplaceConfig{OrgID: s.testOrg.ID, SaaSProductID: "prod-acme", DeliveryOptionID: "do-ql", SellerCloudConnectionID: "cc-acme"}
	appID := s.seedListingApp(listingSetup{marketplace: mp})
	installApp := &app.App{}
	s.Require().NoError(s.service.DB.First(installApp, "id = ?", appID).Error)
	s.service.Seeder.CreateAppConfig(s.ctx, s.T(), appID)
	install := s.service.Seeder.CreateInstall(s.ctx, s.T(), installApp)
	helpers := s.service.AppBundlesService.installsHelpers
	stack := "arn:aws:cloudformation:us-west-2:111111111111:stack/nuon-install/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f"

	cases := map[string]struct {
		stackID, region       string
		wantStack, wantRegion string
	}{
		"valid":             {stack, "us-west-2", stack, "us-west-2"},
		"region only":       {"", "us-west-2", "", "us-west-2"},
		"host in region":    {"", "evil.example.com/", "", ""},
		"region disagrees":  {stack, "eu-west-1", "", ""},
		"not a stack arn":   {"arn:aws:s3:::acme-bucket", "us-west-2", "", ""},
		"host in stack arn": {"arn:aws:cloudformation:evil.example.com:111111111111:stack/a/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f", "", "", ""},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			s.Require().NoError(helpers.RecordMarketplaceTemplate(s.ctx, install.ID, map[string]any{
				cloudformation.MarketplaceTemplateKeyPrefixProp: "rev1/",
				cloudformation.MarketplaceStackIDProp:           tc.stackID,
				"region":                                        tc.region,
			}))
			var got app.Install
			s.Require().NoError(s.service.DB.Select("id", "aws_marketplace_template").First(&got, "id = ?", install.ID).Error)
			s.Require().NotNil(got.AWSMarketplaceTemplate)
			s.Equal("rev1/", got.AWSMarketplaceTemplate.KeyPrefix)
			s.Equal(tc.wantStack, got.AWSMarketplaceTemplate.StackID)
			s.Equal(tc.wantRegion, got.AWSMarketplaceTemplate.Region)
		})
	}
	s.Error(helpers.RecordMarketplaceTemplate(s.ctx, "", map[string]any{cloudformation.MarketplaceTemplateKeyPrefixProp: "rev1/"}))
}

func (s *AppBundlesServiceTestSuite) TestRetireTemplateRevision() {
	mp := &app.AppAWSMarketplaceConfig{
		OrgID: s.testOrg.ID, SaaSProductID: "prod-acme", DeliveryOptionID: "do-ql",
		SellerCloudConnectionID: "cc-acme", PackageBucketName: "acme-pkg",
	}
	appID := s.seedListingApp(listingSetup{marketplace: mp})
	catalog := &revisionCatalog{entity: templatesEntity("Acme 2026-12-03", "Acme 2026-12-02", "Acme 2026-12-01")}
	svc := s.service.AppBundlesService

	_, err := svc.retireTemplateRevision(s.ctx, catalog, mp, s.testOrg.ID, "mtrmissing")
	var notFound stderr.ErrNotFound
	s.Require().ErrorAs(err, &notFound)

	revs, err := listings.Revisions(s.ctx, s.service.DB, appID)
	s.Require().NoError(err)
	s.Require().Len(revs, 3)
	byTitle := map[string]app.AppAWSMarketplaceTemplateRevision{}
	for _, r := range revs {
		s.Equal(app.AWSMarketplaceTemplateRevisionStatusLive, r.Status, r.Title)
		byTitle[r.Title] = r
	}
	newest, middle := byTitle["Acme 2026-12-03"], byTitle["Acme 2026-12-02"]
	s.True(newest.Newest)
	s.False(middle.Newest)

	_, err = svc.retireTemplateRevision(s.ctx, catalog, mp, s.testOrg.ID, newest.ID)
	var userErr stderr.ErrUser
	s.Require().ErrorAs(err, &userErr)
	s.Contains(userErr.Description, "newest")
	s.Empty(catalog.started)

	installApp := &app.App{}
	s.Require().NoError(s.service.DB.First(installApp, "id = ?", appID).Error)
	s.service.Seeder.CreateAppConfig(s.ctx, s.T(), appID)
	install := s.service.Seeder.CreateInstall(s.ctx, s.T(), installApp)
	s.Require().NoError(svc.installsHelpers.RecordMarketplaceTemplate(s.ctx, install.ID, map[string]any{
		cloudformation.MarketplaceTemplateKeyPrefixProp: "rev2/",
		cloudformation.MarketplaceStackIDProp:           "arn:aws:cloudformation:us-west-2:111111111111:stack/nuon-install/0b5e6a70-1d2c-11ef-9c1b-0a1b2c3d4e5f",
		"region":                                        "us-west-2",
	}))
	var recorded app.Install
	s.Require().NoError(s.service.DB.Select("id", "aws_marketplace_template").First(&recorded, "id = ?", install.ID).Error)
	s.Require().NotNil(recorded.AWSMarketplaceTemplate)
	s.Equal(middle.ID, recorded.AWSMarketplaceTemplate.RevisionID)

	revs, err = listings.Revisions(s.ctx, s.service.DB, appID)
	s.Require().NoError(err)
	s.Require().NoError(listings.CountInstalls(s.ctx, s.service.DB, s.testOrg.ID, appID, revs))
	for _, r := range revs {
		if r.ID == middle.ID {
			s.Equal(1, r.InstallCount)
		} else {
			s.Zero(r.InstallCount, r.Title)
		}
	}
	resolved := listings.ResolveInstallTemplate(revs, recorded.AWSMarketplaceTemplate)
	s.False(resolved.UpToDate)
	s.Contains(resolved.UpdateURL, "param_MPS3KeyPrefix=rev3%2F")

	retired, err := svc.retireTemplateRevision(s.ctx, catalog, mp, s.testOrg.ID, middle.ID)
	s.Require().NoError(err)
	s.Equal(app.AWSMarketplaceTemplateRevisionStatusRetiring, retired.Status)
	s.Require().Len(catalog.started, 1)
	details := catalog.started[0][0].Details.(map[string]any)["DeliveryOptions"].([]any)[0].(map[string]any)["Details"].(map[string]any)["SaaSUrlDeliveryOptionDetails"].(map[string]any)
	var kept []string
	for _, tpl := range details["DeploymentTemplates"].([]any) {
		kept = append(kept, tpl.(map[string]any)["Title"].(string))
	}
	s.Equal([]string{"Acme 2026-12-03", "Acme 2026-12-01"}, kept)

	var cs app.AppAWSMarketplaceChangeSet
	s.Require().NoError(s.service.DB.Where(app.AppAWSMarketplaceChangeSet{AppID: appID, ChangeSetID: retired.RetireChangeSetID}).First(&cs).Error)
	s.Equal(app.AWSMarketplaceChangeSetKindQuickLaunchRetire, cs.Kind)

	_, err = svc.retireTemplateRevision(s.ctx, catalog, mp, s.testOrg.ID, middle.ID)
	var conflict stderr.ErrConflict
	s.Require().ErrorAs(err, &conflict)

	catalog.entity = templatesEntity("Acme 2026-12-03", "Acme 2026-12-01")
	s.Require().NoError(s.service.DB.Model(&cs).Update("status", app.AWSMarketplaceChangeSetStatusSucceeded).Error)
	_, err = svc.retireTemplateRevision(s.ctx, catalog, mp, s.testOrg.ID, middle.ID)
	s.Require().ErrorAs(err, &userErr)
	s.Contains(userErr.Description, "already retired")
	revs, err = listings.Revisions(s.ctx, s.service.DB, appID)
	s.Require().NoError(err)
	for _, r := range revs {
		if r.ID == middle.ID {
			s.Equal(app.AWSMarketplaceTemplateRevisionStatusRetired, r.Status)
			s.NotNil(r.RetiredAt)
		}
	}
}
