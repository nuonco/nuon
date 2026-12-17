package service

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (s *InstallsServiceTestSuite) launchPage(cfg *app.AppAWSMarketplaceConfig, install *app.Install, form url.Values) (*marketplacePage, bool) {
	s.T().Helper()
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode())).WithContext(s.ctx)
	ctx.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cctx.SetOrgGinContext(ctx, s.testOrg)
	cctx.SetOrgIDGinContext(ctx, s.testOrg.ID)
	cctx.SetAccountGinContext(ctx, s.testAcc)
	cctx.SetAccountIDGinContext(ctx, s.testAcc.ID)
	page := &marketplacePage{}
	launch, err := s.installsService.askMarketplaceLaunchInputs(ctx, cfg, install, postedLaunchInputs(ctx))
	require.NoError(s.T(), err)
	if launch == nil {
		return page, false
	}
	page.showLaunch(launch)
	return page, true
}

func (s *InstallsServiceTestSuite) TestMarketplaceLaunchInputs() {
	install := s.createTestInstallWithActiveRunner()
	install, err := s.installsService.getInstall(s.ctx, install.ID)
	require.NoError(s.T(), err)

	inputCfg, err := s.installsService.helpers.GetPinnedAppInputConfig(s.ctx, install.AppID, install.AppConfigID)
	require.NoError(s.T(), err)
	require.NotNil(s.T(), inputCfg)
	var group app.AppInputGroup
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Where(app.AppInputGroup{AppInputConfigID: inputCfg.ID}).First(&group).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&app.AppInput{
		AppInputConfigID: inputCfg.ID, AppInputGroupID: group.ID, Name: "setup_token", DisplayName: "Setup token", Sensitive: true,
	}).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.AppConfig{}).
		Where(app.AppConfig{ID: install.AppConfigID}).Update("state", "{}").Error)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&app.AppPermissionsConfig{
		AppID:       install.AppID,
		AppConfigID: install.AppConfigID,
		Roles: []app.AppAWSIAMRoleConfig{{
			AppConfigID:   install.AppConfigID,
			CloudPlatform: string(app.CloudPlatformAWS),
			Type:          app.AWSIAMRoleTypeRunnerProvision,
			Name:          "{{.nuon.install.id}}-provision",
			DisplayName:   "provision role",
			Policies: []app.AppAWSIAMPolicyConfig{{
				AppConfigID: install.AppConfigID,
				Name:        "launch-input-policy",
				Contents:    []byte(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::acme-{{ .nuon.install.inputs.setup_token }}/*"}]}`),
			}},
		}},
	}).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&app.InstallInputs{
		InstallID: install.ID, AppInputConfigID: inputCfg.ID, Values: map[string]*string{},
	}).Error)
	stackOnly := "true"
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&app.Workflow{
		OwnerID: install.ID, OwnerType: "installs", Type: app.WorkflowTypeProvision,
		Metadata: map[string]*string{app.WorkflowMetadataKeyStackOnly: &stackOnly},
	}).Error)

	_, asked := s.launchPage(&app.AppAWSMarketplaceConfig{}, install, nil)
	require.False(s.T(), asked, "an app without launch_inputs shows no form")

	cfg := &app.AppAWSMarketplaceConfig{LaunchInputs: []string{"setup_token"}}
	page, asked := s.launchPage(cfg, install, nil)
	require.True(s.T(), asked)
	require.Equal(s.T(), "inputs", page.View)
	require.Len(s.T(), page.Inputs, 1)

	page, asked = s.launchPage(cfg, install, url.Values{"step": {"deploy"}, "input.setup_token": {" "}})
	require.True(s.T(), asked)
	require.Equal(s.T(), http.StatusBadRequest, page.Status)

	page, asked = s.launchPage(cfg, install, url.Values{"step": {"deploy"}, "input.setup_token": {"bad*token"}})
	require.True(s.T(), asked)
	require.Equal(s.T(), http.StatusBadRequest, page.Status)
	require.Contains(s.T(), page.Message, "cannot contain")

	_, asked = s.launchPage(cfg, install, url.Values{"step": {"deploy"}, "input.setup_token": {"abc123"}})
	require.False(s.T(), asked)
	inputs, err := s.installsService.getLatestInstallInputs(s.ctx, install.ID)
	require.NoError(s.T(), err)
	require.Equal(s.T(), "abc123", *inputs.Values["setup_token"])

	deploys := func() int64 {
		var n int64
		require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Workflow{}).
			Where(app.Workflow{OwnerID: install.ID, Type: app.WorkflowTypeReprovision}).Count(&n).Error)
		return n
	}
	require.EqualValues(s.T(), 1, deploys())

	_, asked = s.launchPage(cfg, install, url.Values{"step": {"deploy"}, "input.setup_token": {"again"}})
	require.False(s.T(), asked)
	require.EqualValues(s.T(), 1, deploys(), "submitting again does not start a second deploy")

	var first app.Workflow
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).
		Where(app.Workflow{OwnerID: install.ID, Type: app.WorkflowTypeReprovision}).First(&first).Error)
	first.Status = app.NewCompositeStatus(s.ctx, app.StatusError)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Save(&first).Error)

	page, asked = s.launchPage(cfg, install, nil)
	require.True(s.T(), asked, "a failed deploy asks for launch inputs again")
	require.Equal(s.T(), "inputs", page.View)

	_, asked = s.launchPage(cfg, install, url.Values{"step": {"deploy"}, "input.setup_token": {"fresh456"}})
	require.False(s.T(), asked)
	inputs, err = s.installsService.getLatestInstallInputs(s.ctx, install.ID)
	require.NoError(s.T(), err)
	require.Equal(s.T(), "fresh456", *inputs.Values["setup_token"])
	require.EqualValues(s.T(), 2, deploys(), "retrying after a failed deploy starts a fresh reprovision")

	var parked app.Workflow
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).
		Where(app.Workflow{OwnerID: install.ID, Type: app.WorkflowTypeReprovision}).
		Order("created_at DESC").First(&parked).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Workflow{ID: parked.ID}).
		Select("status").Updates(app.Workflow{Status: app.NewCompositeStatus(s.ctx, app.StatusFailedPendingRetry)}).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).
		Where(app.QueueSignal{OwnerID: parked.ID}).Delete(&app.QueueSignal{}).Error)

	_, asked = s.launchPage(cfg, install, nil)
	require.True(s.T(), asked, "a deploy waiting for a retry asks for launch inputs again")
	_, asked = s.launchPage(cfg, install, url.Values{"step": {"deploy"}, "input.setup_token": {"third789"}})
	require.False(s.T(), asked)
	require.EqualValues(s.T(), 3, deploys())
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Where(app.Workflow{ID: parked.ID}).First(&parked).Error)
	require.Equal(s.T(), app.StatusCancelled, parked.Status.Status)
}
