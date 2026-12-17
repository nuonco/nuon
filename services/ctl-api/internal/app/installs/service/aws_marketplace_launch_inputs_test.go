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
	asked, err := s.installsService.marketplaceLaunchInputs(ctx, page, cfg, install)
	require.NoError(s.T(), err)
	return page, asked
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
}
