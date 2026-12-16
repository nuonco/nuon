package service

import (
	"bytes"
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	pkgappbundle "github.com/nuonco/nuon/pkg/appbundle"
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
)

var marketplaceIdentities = []cloudformation.MarketplaceIdentity{
	{Sentinel: marketplaceInstallIDSentinel, SecretKey: "install_id"},
	{Sentinel: marketplaceRunnerIDSentinel, SecretKey: "runner_id"},
	{Sentinel: marketplacePhoneHomeIDSentinel, SecretKey: "phone_home_id"},
}

// @ID			GetAppConfigAWSMarketplaceTemplate
// @Summary		get the AWS Marketplace install stack template for an app config
// @Description	Renders one static CloudFormation template for every install of this app config. Install identity is read at deploy time from the Secrets Manager secret passed as NuonInstallSecretArn.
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

	contents, _, err := s.compileMarketplaceTemplate(ctx, cfg, nil)
	if err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}

	ctx.Data(http.StatusOK, "application/json", contents)
}

// compileMarketplaceTemplate returns the nested templates the root loads. With a package,
// their keys are filled into pkg and the root loads them through the MPS3 parameters.
func (s *service) compileMarketplaceTemplate(ctx context.Context, cfg *app.AppConfig, pkg *cloudformation.MarketplacePackage) ([]byte, []marketplaceNestedTemplate, error) {
	inputSpecs, err := appbundles.ExportInputSpecs(ctx, s.db, cfg.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("load app inputs for stack compile: %w", err)
	}
	cfg, err = appbundles.RenderConfigForStackCompile(ctx, s.db, cfg, marketplaceInstallIDSentinel)
	if err != nil {
		return nil, nil, fmt.Errorf("render app config for stack compile: %w", err)
	}

	identities := make([]cloudformation.MarketplaceIdentity, 0, len(marketplaceIdentities)+len(inputSpecs))
	identities = append(identities, marketplaceIdentities...)
	var sensitiveKeys []string
	for _, in := range inputSpecs {
		identities = append(identities, cloudformation.MarketplaceIdentity{
			Sentinel:  pkgappbundle.InputPlaceholder(in.Name),
			SecretKey: cloudformation.MarketplaceInputSecretKey(in.Name),
		})
		if in.Secret {
			sensitiveKeys = append(sensitiveKeys, cloudformation.MarketplaceInputSecretKey(in.Name))
		}
	}

	nested, err := s.marketplaceNestedTemplates(cfg)
	if err != nil {
		return nil, nil, err
	}
	if pkg != nil {
		pkg.NestedKeys = make(map[string]string, len(nested))
		for _, n := range nested {
			pkg.NestedKeys[n.source] = n.key
		}
	}

	phoneHomeScript, err := installsactivities.FetchPhoneHomeScriptRaw(
		installsactivities.WithPhoneHomeRedirectCheck(ctx, s.cfg.URLPolicy, cfg.RunnerConfig.PhoneHomeScriptURL),
		cfg.RunnerConfig.PhoneHomeScriptURL, s.cfg.PhoneHomeScriptURL,
	)
	if err != nil {
		return nil, nil, err
	}
	phoneHomeScript, err = phoneHomeURLFromEnv(phoneHomeScript)
	if err != nil {
		return nil, nil, err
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
		MarketplaceCompile:           true,
	}

	// A marketplace stack always runs a cloud runner, even on a control plane that
	// renders install stacks for local runners.
	tmplCfg := *s.cfg
	tmplCfg.UseLocalRunners = false
	template, _, err := cloudformation.NewTemplates(cloudformation.Params{Cfg: &tmplCfg}).Template(input)
	if err != nil {
		return nil, nil, fmt.Errorf("compile install stack template: %w", err)
	}
	_ = cloudformation.ExtractAndStripCustomStacksInputParameters(template)

	contents, err := template.JSON()
	if err != nil {
		return nil, nil, fmt.Errorf("marshal install stack template: %w", err)
	}
	contents, err = cloudformation.ToMarketplaceTemplate(contents, identities, pkg)
	if err != nil {
		return nil, nil, err
	}
	if err := s.validateMarketplaceNestedTemplates(ctx, contents, nested, sensitiveKeys); err != nil {
		return nil, nil, err
	}
	return contents, nested, nil
}

// validateMarketplaceNestedTemplates fetches every nested template once and keeps its
// contents on nested, so the package ships exactly what was checked.
func (s *service) validateMarketplaceNestedTemplates(ctx context.Context, root []byte, nested []marketplaceNestedTemplate, sensitiveKeys []string) error {
	secretParamsByStack, err := cloudformation.NestedStackSecretParameters(root)
	if err != nil {
		return err
	}
	sensitiveParamsByStack, err := cloudformation.NestedStackSensitiveParameters(root, sensitiveKeys)
	if err != nil {
		return err
	}
	identityParamsByStack, err := cloudformation.NestedStackIdentityParameters(root)
	if err != nil {
		return err
	}
	for i := range nested {
		n := &nested[i]
		data, err := s.fetchMarketplaceNestedTemplate(ctx, *n)
		if err != nil {
			return err
		}
		if n.custom {
			err = cloudformation.ValidateMarketplaceCustomNestedTemplate(n.key, data)
		} else {
			err = cloudformation.ValidateMarketplaceNuonNestedTemplate(n.key, data, identityParamsByStack[n.logicalID])
		}
		if err != nil {
			return err
		}
		if err := cloudformation.ValidateNestedTemplateSecretParams(n.key, data, secretParamsByStack[n.logicalID]); err != nil {
			return err
		}
		if err := cloudformation.ValidateNestedTemplateNoEcho(n.key, data, sensitiveParamsByStack[n.logicalID]); err != nil {
			return err
		}
		n.data = data
	}
	return nil
}

const maxInlineLambdaZipFileBytes = 4096

const marketplacePhoneHomeResolverPy = `
def _nuon_mp_resolve(obj):
    arn = os.environ.get("NUON_PHONE_HOME_SECRET_ARN")
    if not arn:
        return obj
    try:
        import boto3, re
        sm = boto3.client("secretsmanager", region_name=os.environ["NUON_PHONE_HOME_SECRET_REGION"])
        vals = json.loads(sm.get_secret_value(SecretId=arn)["SecretString"])
    except Exception:
        return obj
    pat = re.compile(r"__NUON_MP_SECRET_([A-Za-z0-9_]+)__")
    def walk(v):
        if isinstance(v, str):
            return pat.sub(lambda m: str(vals.get(m.group(1), m.group(0))), v)
        if isinstance(v, dict):
            return {walk(k): walk(val) for k, val in v.items()}
        if isinstance(v, list):
            return [walk(x) for x in v]
        return v
    return walk(obj)
`

func stripPythonCommentLines(script []byte) []byte {
	lines := bytes.Split(script, []byte("\n"))
	kept := make([][]byte, 0, len(lines))
	for _, line := range lines {
		if bytes.HasPrefix(bytes.TrimSpace(line), []byte("#")) {
			continue
		}
		kept = append(kept, line)
	}
	return bytes.Join(kept, []byte("\n"))
}

// CloudFormation does not resolve a dynamic reference in a custom resource property,
// so the marketplace template hands the phone-home URL to the function as an
// environment variable and resolves sentinel tokens in properties from the secret.
func phoneHomeURLFromEnv(script []byte) ([]byte, error) {
	const (
		readProp   = `url = props["url"]`
		encodeProp = `encoded_data = json.dumps(props).encode("utf-8")`
		handlerDef = `def lambda_handler(event, context):`
	)
	if !bytes.Contains(script, []byte(readProp)) {
		return nil, fmt.Errorf("phone home script does not read its url property, so a marketplace template cannot redirect it")
	}
	out := bytes.Replace(script, []byte(readProp), []byte(`url = os.environ.get("NUON_PHONE_HOME_URL") or props["url"]`), 1)
	if bytes.Contains(out, []byte(encodeProp)) && bytes.Contains(out, []byte(handlerDef)) {
		out = bytes.Replace(out, []byte(handlerDef), []byte(marketplacePhoneHomeResolverPy+"\n"+handlerDef), 1)
		out = bytes.Replace(out, []byte(encodeProp), []byte(`encoded_data = json.dumps(_nuon_mp_resolve(props)).encode("utf-8")`), 1)
	}
	if len(out) > maxInlineLambdaZipFileBytes {
		out = stripPythonCommentLines(out)
	}
	if len(out) > maxInlineLambdaZipFileBytes {
		return nil, fmt.Errorf("patched phone home script is %d bytes, exceeding CloudFormation's %d-byte inline ZipFile limit", len(out), maxInlineLambdaZipFileBytes)
	}
	return out, nil
}
