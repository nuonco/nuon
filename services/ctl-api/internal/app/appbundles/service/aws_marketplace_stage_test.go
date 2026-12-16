package service

import (
	"fmt"
	"net/http"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func (s *AppBundlesServiceTestSuite) seedStageConfig(appID string, branch *app.AppBranch, listingBranch string) *app.AppConfig {
	cfg := s.service.Seeder.CreateBareAppConfig(s.ctx, s.T(), appID)
	s.service.Seeder.CreateAppStackConfig(s.ctx, s.T(), appID, cfg.ID)
	s.Require().NoError(s.service.DB.WithContext(s.ctx).Model(cfg).Updates(map[string]any{
		"state":         "{}",
		"app_branch_id": generics.NewNullString(branch.ID),
	}).Error)
	s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(&app.AppAWSMarketplaceConfig{
		AppID: appID, AppConfigID: cfg.ID, ListingBranch: listingBranch,
		SellerCloudConnectionID: "cc-acme", PackageBucketName: "acme-marketplace-packages",
	}).Error)
	return cfg
}

func (s *AppBundlesServiceTestSuite) TestStageAWSMarketplacePackageGuardsSubmit() {
	a := s.service.Seeder.CreateApp(s.ctx, s.T())
	staging := &app.AppBranch{OrgID: s.testOrg.ID, AppID: a.ID, Name: "staging"}
	s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(staging).Error)
	cfg := s.seedStageConfig(a.ID, staging, "main")

	stage := func(req StageAWSMarketplacePackageRequest) (int, string) {
		rr := s.makeRequest(http.MethodPost, fmt.Sprintf("/v1/apps/%s/configs/%s/aws-marketplace-stage", a.ID, cfg.ID), req)
		return rr.Code, rr.Body.String()
	}

	code, body := stage(StageAWSMarketplacePackageRequest{Submit: true})
	s.Equal(http.StatusBadRequest, code)
	s.Contains(body, "does not drive the listing")
	s.Contains(body, "listing_branch")
	s.Contains(body, "force")

	code, body = stage(StageAWSMarketplacePackageRequest{Submit: true, Force: true})
	s.NotContains(body, "does not drive the listing")
	s.Contains(body, "saas_product_id", "forced submit reaches the later checks")
	s.Equal(http.StatusBadRequest, code)

	_, body = stage(StageAWSMarketplacePackageRequest{})
	s.NotContains(body, "does not drive the listing")
}
