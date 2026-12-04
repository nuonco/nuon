package service

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	appbundles "github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles"
	installsactivities "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
)

// Sentinels are 26 characters so every physical name derived from them, such as
// `<install_id>-provision`, keeps the length a real install ID gives it.
const (
	marketplaceInstallIDSentinel   = "mpinstall0000000000000000a"
	marketplaceRunnerIDSentinel    = "mprunner00000000000000000a"
	marketplacePhoneHomeIDSentinel = "mpphonehome00000000000000a"

	marketplacePhoneHomeSecretARNSentinel = "mpphsecretarn0000000000000"
)

var marketplaceIdentities = []cloudformation.MarketplaceIdentity{
	{Sentinel: marketplaceInstallIDSentinel, SecretKey: "InstallId"},
	{Sentinel: marketplaceRunnerIDSentinel, SecretKey: "RunnerId"},
	{Sentinel: marketplacePhoneHomeIDSentinel, SecretKey: "PhoneHomeId"},
}

var marketplacePhoneHomeSecretIdentity = cloudformation.MarketplaceIdentity{
	Sentinel: marketplacePhoneHomeSecretARNSentinel, SecretKey: "PhoneHomeSecretArn",
}

// @ID			GetAppConfigAWSMarketplaceTemplate
// @Summary		get the AWS Marketplace install stack template for an app config
// @Description	Renders one static CloudFormation template for every install of this app config. Install identity is read at deploy time from the Secrets Manager secret passed as NuonDeploymentParameters.
// @Tags			app-bundles
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id			path	string	true	"app ID"
// @Param			config_id		path	string	true	"app config ID"
// @Success		200	{object}	map[string]any
// @Failure		400	{object}	stderr.ErrResponse
// @Failure		404	{object}	stderr.ErrResponse
// @Failure		500	{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/configs/{config_id}/aws-marketplace-template [get]
func (s *service) GetAppConfigAWSMarketplaceTemplate(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	cfg, err := s.appsHelpers.GetAppBundleAppConfig(ctx, org.ID, ctx.Param("app_id"), ctx.Param("config_id"))
	if err != nil {
		ctx.Error(err)
		return
	}
	if cfg.StackConfig.Type != app.StackTypeAWS {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("app config stack type is %q", cfg.StackConfig.Type),
			Description: "AWS Marketplace templates require an aws-cloudformation stack",
		})
		return
	}

	contents, err := s.compileMarketplaceTemplate(ctx, cfg)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}

	ctx.Data(http.StatusOK, "application/json", contents)
}

func (s *service) compileMarketplaceTemplate(ctx context.Context, cfg *app.AppConfig) ([]byte, error) {
	cfg, err := appbundles.RenderConfigForStackCompile(ctx, s.db, cfg, marketplaceInstallIDSentinel)
	if err != nil {
		return nil, fmt.Errorf("render app config for stack compile: %w", err)
	}

	phoneHomeScript, err := installsactivities.FetchPhoneHomeScriptRaw(
		installsactivities.WithPhoneHomeRedirectCheck(ctx, s.cfg.URLPolicy, cfg.RunnerConfig.PhoneHomeScriptURL),
		cfg.RunnerConfig.PhoneHomeScriptURL, s.cfg.PhoneHomeScriptURL,
	)
	if err != nil {
		return nil, err
	}
	phoneHomeScript, err = phoneHomeURLFromEnv(phoneHomeScript)
	if err != nil {
		return nil, err
	}

	instanceType := cfg.RunnerConfig.InstanceType
	if instanceType == "" {
		instanceType = app.DefaultInstanceTypeForPlatform(cfg.RunnerConfig.CloudPlatform)
	}
	runnerAPIURL := cfg.RunnerConfig.RunnerAPIURL
	if runnerAPIURL == "" {
		runnerAPIURL = s.cfg.RunnerAPIURL
	}
	publicAPIURL := cfg.RunnerConfig.PublicAPIURL
	if publicAPIURL == "" {
		publicAPIURL = s.cfg.PublicAPIURL
	}

	input := &stacks.TemplateInput{
		Install:      &app.Install{ID: marketplaceInstallIDSentinel, OrgID: cfg.OrgID, AppID: cfg.AppID, AppConfigID: cfg.ID},
		InstallState: &state.State{},
		AppCfg:       cfg,
		Runner:       &app.Runner{ID: marketplaceRunnerIDSentinel, OrgID: cfg.OrgID},
		Settings:     &app.RunnerGroupSettings{AWSInstanceType: instanceType, RunnerAPIURL: runnerAPIURL},
		CloudFormationStackVersion: &app.InstallStackVersion{
			InstallID:    marketplaceInstallIDSentinel,
			AppConfigID:  cfg.ID,
			PhoneHomeID:  marketplacePhoneHomeIDSentinel,
			PhoneHomeURL: fmt.Sprintf("%s/v1/installs/%s/phone-home/%s", publicAPIURL, marketplaceInstallIDSentinel, marketplacePhoneHomeIDSentinel),
			StackName:    cfg.StackConfig.Name,
		},
		APIToken:                     "marketplace",
		ConfiguredRunnerInstanceType: cfg.RunnerConfig.InstanceType,
		RunnerEnvVars:                stacks.FormatRunnerEnvVars(&cfg.RunnerConfig, ""),
		RunnerInitScriptURL:          cfg.RunnerConfig.InitScriptURL,
		PhonehomeScript:              string(phoneHomeScript),
		VPCNestedStackTemplateURL:    cfg.StackConfig.VPCNestedTemplateURL,
		RunnerNestedStackTemplateURL: cfg.StackConfig.RunnerNestedTemplateURL,
		BundleCompile:                true,
	}

	// A marketplace stack always runs a cloud runner, even on a control plane that
	// renders install stacks for local runners.
	tmplCfg := *s.cfg
	tmplCfg.UseLocalRunners = false

	identities := marketplaceIdentities
	phoneHomeAuth, err := s.featuresClient.OrgHasFeature(ctx, cfg.OrgID, app.OrgFeaturePhoneHomeAuth)
	if err != nil {
		return nil, fmt.Errorf("check phone home auth feature: %w", err)
	}
	if phoneHomeAuth && s.cfg.ManagementSecretsCreds() != nil {
		input.PhoneHomeSecretARN = marketplacePhoneHomeSecretARNSentinel
		input.PhoneHomeSecretRegion = s.cfg.ManagementRegion
		identities = append(slices.Clone(identities), marketplacePhoneHomeSecretIdentity)
	}

	template, _, err := cloudformation.NewTemplates(cloudformation.Params{Cfg: &tmplCfg}).Template(input)
	if err != nil {
		return nil, fmt.Errorf("compile install stack template: %w", err)
	}
	if len(cloudformation.ExtractAndStripCustomStacksInputParameters(template)) > 0 {
		return nil, fmt.Errorf("custom nested stacks reference install inputs, which a marketplace template cannot resolve")
	}

	contents, err := template.JSON()
	if err != nil {
		return nil, fmt.Errorf("marshal install stack template: %w", err)
	}
	return cloudformation.ToMarketplaceTemplate(contents, identities)
}

// CloudFormation does not resolve a dynamic reference in a custom resource property,
// so the marketplace template hands the phone-home URL to the function as an
// environment variable. The stock script reads the property.
func phoneHomeURLFromEnv(script []byte) ([]byte, error) {
	const readProp = `url = props["url"]`
	if !bytes.Contains(script, []byte(readProp)) {
		return nil, fmt.Errorf("phone home script does not read its url property, so a marketplace template cannot redirect it")
	}
	return bytes.Replace(script, []byte(readProp), []byte(`url = os.environ.get("NUON_PHONE_HOME_URL") or props["url"]`), 1), nil
}
