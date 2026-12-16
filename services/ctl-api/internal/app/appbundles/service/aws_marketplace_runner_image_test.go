package service

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func (s *AppBundlesServiceTestSuite) seedRunnerGroup(installID string) *app.RunnerGroupSettings {
	group := &app.RunnerGroup{
		ID:        domains.NewRunnerGroupID(),
		OrgID:     s.testOrg.ID,
		OwnerID:   installID,
		OwnerType: "installs",
		Type:      app.RunnerGroupTypeInstall,
		Platform:  app.AppRunnerTypeAWS,
	}
	s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(group).Error)
	settings := &app.RunnerGroupSettings{
		OrgID:             s.testOrg.ID,
		RunnerGroupID:     group.ID,
		ContainerImageURL: "public.ecr.aws/nuon/runner",
		ContainerImageTag: "0.19.600",
		RunnerAPIURL:      "https://runner.example.com",
	}
	s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(settings).Error)
	return settings
}

func (s *AppBundlesServiceTestSuite) TestAWSMarketplaceRunnerImage() {
	a := s.service.Seeder.CreateApp(s.ctx, s.T())
	cfg := s.service.Seeder.CreateAppConfig(s.ctx, s.T(), a.ID)
	s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(&app.AppAWSMarketplaceConfig{
		AppID:              a.ID,
		AppConfigID:        cfg.ID,
		ContainerProductID: "prod-container",
		RepositoryPrefix:   "acme/enterprise",
	}).Error)

	marketplaceInstall := s.service.Seeder.CreateInstall(s.ctx, s.T(), a)
	s.Require().NoError(s.service.DB.Model(&app.Install{ID: marketplaceInstall.ID}).Update("labels", `{"aws-marketplace":"true"}`).Error)
	directInstall := s.service.Seeder.CreateInstall(s.ctx, s.T(), a)
	marketplaceSettings := s.seedRunnerGroup(marketplaceInstall.ID)
	directSettings := s.seedRunnerGroup(directInstall.ID)
	marketplaceInstall.Labels = map[string]string{app.InstallLabelAWSMarketplace: "true"}

	defaultURL, defaultTag, err := s.service.RunnersHelpers.InstallRunnerImage(s.ctx, marketplaceInstall)
	s.Require().NoError(err)
	s.False(app.IsAWSMarketplaceImage(defaultURL))
	s.NotEmpty(defaultTag)

	base := "/v1/apps/" + a.ID + "/aws-marketplace"
	rr := s.makeRequest(http.MethodGet, base+"/runner-image", nil)
	s.Require().Equal(http.StatusOK, rr.Code, rr.Body.String())
	var target AWSMarketplaceRunnerImageTarget
	s.Require().NoError(json.Unmarshal(rr.Body.Bytes(), &target))
	s.Equal(app.AWSMarketplaceECRDomain+"/acme/enterprise/runner", target.Repository)
	s.Equal("prod-container", target.ContainerProductID)
	s.Nil(target.Latest)

	digest := "sha256:" + strings.Repeat("a", 64)
	repository := app.AWSMarketplaceECRDomain + "/acme/enterprise/runner"
	for name, tc := range map[string]struct {
		req  CreateAWSMarketplaceRunnerImageRequest
		want string
	}{
		"outside marketplace": {CreateAWSMarketplaceRunnerImageRequest{Repository: "public.ecr.aws/nuon/runner", Tag: "0.19.700", Digest: digest}, "AWS Marketplace registry"},
		"outside prefix":      {CreateAWSMarketplaceRunnerImageRequest{Repository: app.AWSMarketplaceECRDomain + "/other/runner", Tag: "0.19.700", Digest: digest}, "repository_prefix"},
		"tag in repository":   {CreateAWSMarketplaceRunnerImageRequest{Repository: repository + ":0.19.700", Tag: "0.19.700", Digest: digest}, "without a tag"},
		"bad digest":          {CreateAWSMarketplaceRunnerImageRequest{Repository: repository, Tag: "0.19.700", Digest: "sha256:abc"}, "sha256 digest"},
		"bad tag":             {CreateAWSMarketplaceRunnerImageRequest{Repository: repository, Tag: "-bad", Digest: digest}, "valid image tag"},
	} {
		rr := s.makeRequest(http.MethodPost, base+"/runner-images", tc.req)
		s.Equal(http.StatusBadRequest, rr.Code, name)
		s.Contains(rr.Body.String(), tc.want, name)
	}

	req := CreateAWSMarketplaceRunnerImageRequest{
		Repository:   repository,
		Tag:          "0.19.700",
		Digest:       digest,
		SourceImage:  "public.ecr.aws/nuon/runner:0.19.700",
		SourceDigest: "sha256:" + strings.Repeat("b", 64),
	}
	rr = s.makeRequest(http.MethodPost, base+"/runner-images", req)
	s.Require().Equal(http.StatusCreated, rr.Code, rr.Body.String())
	var recorded AWSMarketplaceRunnerImageRecorded
	s.Require().NoError(json.Unmarshal(rr.Body.Bytes(), &recorded))
	s.Equal(int64(1), recorded.UpdatedRunnerGroups)
	s.Equal(s.testOrg.ID, recorded.RunnerImage.OrgID)
	s.Equal(digest, recorded.RunnerImage.Digest)

	var got app.RunnerGroupSettings
	s.Require().NoError(s.service.DB.Where(app.RunnerGroupSettings{ID: marketplaceSettings.ID}).First(&got).Error)
	s.Equal(repository, got.ContainerImageURL)
	s.Equal("0.19.700", got.ContainerImageTag)
	s.Equal("0.19.700", got.BinaryVersion)
	got = app.RunnerGroupSettings{}
	s.Require().NoError(s.service.DB.Where(app.RunnerGroupSettings{ID: directSettings.ID}).First(&got).Error)
	s.Equal("public.ecr.aws/nuon/runner", got.ContainerImageURL)
	s.Equal("0.19.600", got.ContainerImageTag)

	url, tag, err := s.service.RunnersHelpers.InstallRunnerImage(s.ctx, marketplaceInstall)
	s.Require().NoError(err)
	s.Equal(repository, url)
	s.Equal("0.19.700", tag)
	url, tag, err = s.service.RunnersHelpers.InstallRunnerImage(s.ctx, directInstall)
	s.Require().NoError(err)
	s.Equal(defaultURL, url)
	s.Equal(defaultTag, tag)

	sibling := req
	sibling.Repository = app.AWSMarketplaceECRDomain + "/acme/enterprise-other/runner"
	rr = s.makeRequest(http.MethodPost, base+"/runner-images", sibling)
	s.Equal(http.StatusBadRequest, rr.Code, rr.Body.String())
	s.Contains(rr.Body.String(), "repository_prefix")
	got = app.RunnerGroupSettings{}
	s.Require().NoError(s.service.DB.Where(app.RunnerGroupSettings{ID: marketplaceSettings.ID}).First(&got).Error)
	s.Equal(repository, got.ContainerImageURL)

	rr = s.makeRequest(http.MethodPost, base+"/runner-images", req)
	s.Require().Equal(http.StatusCreated, rr.Code, rr.Body.String())
	var again AWSMarketplaceRunnerImageRecorded
	s.Require().NoError(json.Unmarshal(rr.Body.Bytes(), &again))
	s.Equal(recorded.RunnerImage.ID, again.RunnerImage.ID)
	var count int64
	s.Require().NoError(s.service.DB.Model(&app.AppAWSMarketplaceRunnerImage{}).Where(app.AppAWSMarketplaceRunnerImage{AppID: a.ID}).Count(&count).Error)
	s.Equal(int64(1), count)

	rr = s.makeRequest(http.MethodGet, base+"/runner-image", nil)
	s.Require().Equal(http.StatusOK, rr.Code, rr.Body.String())
	target = AWSMarketplaceRunnerImageTarget{}
	s.Require().NoError(json.Unmarshal(rr.Body.Bytes(), &target))
	s.Require().NotNil(target.Latest)
	s.Equal(recorded.RunnerImage.ID, target.Latest.ID)
}

func (s *AppBundlesServiceTestSuite) TestAWSMarketplaceRunnerImageWithoutRepositoryPrefix() {
	a := s.service.Seeder.CreateApp(s.ctx, s.T())
	cfg := s.service.Seeder.CreateAppConfig(s.ctx, s.T(), a.ID)
	s.Require().NoError(s.service.DB.WithContext(s.ctx).Create(&app.AppAWSMarketplaceConfig{
		AppID:              a.ID,
		AppConfigID:        cfg.ID,
		ContainerProductID: "prod-container",
	}).Error)
	marketplaceInstall := s.service.Seeder.CreateInstall(s.ctx, s.T(), a)
	s.Require().NoError(s.service.DB.Model(&app.Install{ID: marketplaceInstall.ID}).Update("labels", `{"aws-marketplace":"true"}`).Error)
	settings := s.seedRunnerGroup(marketplaceInstall.ID)

	rr := s.makeRequest(http.MethodPost, "/v1/apps/"+a.ID+"/aws-marketplace/runner-images", CreateAWSMarketplaceRunnerImageRequest{
		Repository: app.AWSMarketplaceECRDomain + "/acme/enterprise/runner",
		Tag:        "0.19.700",
		Digest:     "sha256:" + strings.Repeat("a", 64),
	})
	s.Equal(http.StatusBadRequest, rr.Code, rr.Body.String())
	s.Contains(rr.Body.String(), "no repository_prefix")

	var count int64
	s.Require().NoError(s.service.DB.Model(&app.AppAWSMarketplaceRunnerImage{}).Where(app.AppAWSMarketplaceRunnerImage{AppID: a.ID}).Count(&count).Error)
	s.Zero(count)
	var got app.RunnerGroupSettings
	s.Require().NoError(s.service.DB.Where(app.RunnerGroupSettings{ID: settings.ID}).First(&got).Error)
	s.Equal("public.ecr.aws/nuon/runner", got.ContainerImageURL)
}

func TestValidateMarketplaceRunnerImage(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	repo := func(path string) CreateAWSMarketplaceRunnerImageRequest {
		return CreateAWSMarketplaceRunnerImageRequest{Repository: app.AWSMarketplaceECRDomain + "/" + path, Tag: "0.19.700", Digest: digest}
	}
	cases := map[string]struct {
		req     CreateAWSMarketplaceRunnerImageRequest
		prefix  string
		wantErr string
	}{
		"under the prefix":              {req: repo("acme/enterprise/runner"), prefix: "acme/enterprise"},
		"prefix with slashes and space": {req: repo("acme/enterprise/runner"), prefix: " /acme/enterprise/ "},
		"nested under the prefix":       {req: repo("acme/enterprise/tools/runner"), prefix: "acme/enterprise"},
		"no prefix configured":          {req: repo("acme/enterprise/runner"), wantErr: "no repository_prefix"},
		"blank prefix configured":       {req: repo("acme/enterprise/runner"), prefix: " / ", wantErr: "no repository_prefix"},
		"sibling of the prefix":         {req: repo("acme/enterprise-other/runner"), prefix: "acme/enterprise", wantErr: "repository_prefix acme/enterprise"},
		"another seller":                {req: repo("other/runner"), prefix: "acme", wantErr: "repository_prefix acme"},
		"the prefix itself":             {req: repo("acme/enterprise"), prefix: "acme/enterprise", wantErr: "repository_prefix"},
		"outside marketplace":           {req: CreateAWSMarketplaceRunnerImageRequest{Repository: "123456789012.dkr.ecr.us-east-1.amazonaws.com/acme/enterprise/runner", Tag: "0.19.700", Digest: digest}, prefix: "acme/enterprise", wantErr: "AWS Marketplace registry"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := validateMarketplaceRunnerImage(&tc.req, tc.prefix)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}
