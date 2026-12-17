package marketplacepackage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"

	pkgappbundle "github.com/nuonco/nuon/pkg/appbundle"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	appbundles "github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles"
	publishactivities "github.com/nuonco/nuon/services/ctl-api/internal/app/appbundles/signals/publish/activities"
	installsactivities "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/urlprefix"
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

var marketplaceNestedNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type NestedTemplate struct {
	logicalID    string
	key          string
	source       string
	contentsHash string
	custom       bool
	kind         cloudformation.NestedTemplateKind
	data         []byte
}

// Template returns the nested templates the root loads. With a package, their
// keys are filled into pkg and the root loads them through the MPS3 parameters.
func (p *Packager) Template(ctx context.Context, cfg *app.AppConfig, pkg *cloudformation.MarketplacePackage) ([]byte, []NestedTemplate, error) {
	inputSpecs, err := appbundles.ExportInputSpecs(ctx, p.db, cfg.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("load app inputs for stack compile: %w", err)
	}
	cfg, err = appbundles.RenderConfigForStackCompile(ctx, p.db, cfg, marketplaceInstallIDSentinel)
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

	nested, err := p.nestedTemplates(cfg)
	if err != nil {
		return nil, nil, err
	}
	if pkg != nil {
		pkg.AgreementCheckURL = p.agreementCheckURL(pkg.AgreementCheckURL)
		pkg.NestedKeys = make(map[string]string, len(nested))
		for _, n := range nested {
			pkg.NestedKeys[n.source] = n.key
		}
	}

	phoneHomeScript, err := installsactivities.FetchPhoneHomeScriptRaw(
		installsactivities.WithPhoneHomeRedirectCheck(ctx, p.cfg.URLPolicy, cfg.RunnerConfig.PhoneHomeScriptURL),
		cfg.RunnerConfig.PhoneHomeScriptURL, p.cfg.PhoneHomeScriptURL,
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
		runnerAPIURL = p.cfg.RunnerAPIURL
	}
	publicAPIURL := cfg.RunnerConfig.PublicAPIURL
	if publicAPIURL == "" {
		publicAPIURL = p.cfg.PublicAPIURL
	}
	runnerImage, err := p.recordedRunnerImage(ctx, cfg.OrgID, cfg.AppID)
	if err != nil {
		return nil, nil, err
	}

	mp, err := p.marketplaceConfig(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}

	if err := checkMarketplaceInputs(mp, inputSpecs); err != nil {
		return nil, nil, err
	}
	boundaries, err := workloadBoundaries(mp)
	if err != nil {
		return nil, nil, err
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
		MarketplaceRunnerImage:       runnerImage,
		MarketplaceResourceTagDomain: mp.ResourceTagDomain,
	}

	// A marketplace stack always runs a cloud runner, even on a control plane that
	// renders install stacks for local runners.
	tmplCfg := *p.cfg
	tmplCfg.UseLocalRunners = false
	template, _, err := cloudformation.NewTemplates(cloudformation.Params{Cfg: &tmplCfg}).Template(input)
	if err != nil {
		return nil, nil, fmt.Errorf("compile install stack template: %w", err)
	}
	_ = cloudformation.ExtractAndStripCustomStacksInputParameters(template)
	if param, ok := template.Parameters["RunnerImage"]; ok && param.Default == nil {
		return nil, nil, fmt.Errorf("the runner template needs a runner image, and none is recorded for this app: copy one into your container product with `nuon marketplace release --runner`")
	}

	contents, err := template.JSON()
	if err != nil {
		return nil, nil, fmt.Errorf("marshal install stack template: %w", err)
	}
	contents, err = cloudformation.ToMarketplaceTemplateWithOptions(contents, identities, cloudformation.MarketplaceOptions{
		Package: pkg, ResourceTagDomain: mp.ResourceTagDomain, WorkloadBoundaries: boundaries,
		RepositoryPrefix: mp.RepositoryPrefix,
	})
	if err != nil {
		return nil, nil, err
	}
	if err := p.validateNestedTemplates(ctx, contents, nested, sensitiveKeys); err != nil {
		return nil, nil, err
	}
	return contents, nested, nil
}

// agreementCheckURL uses the marketplace host when one is set, because the phone home
// host the template would derive it from may not serve the route.
func (p *Packager) agreementCheckURL(requested string) string {
	if requested != "" || p.cfg.MarketplacePublicURL == "" {
		return requested
	}
	return p.cfg.MarketplacePublicBaseURL() + awsmarketplace.AgreementCheckPath
}

func (p *Packager) marketplaceConfig(ctx context.Context, cfg *app.AppConfig) (*app.AppAWSMarketplaceConfig, error) {
	if cfg.AWSMarketplaceConfig.ID != "" {
		return &cfg.AWSMarketplaceConfig, nil
	}
	var mp app.AppAWSMarketplaceConfig
	if err := p.db.WithContext(ctx).
		Where(app.AppAWSMarketplaceConfig{AppConfigID: cfg.ID}).
		Limit(1).
		Find(&mp).Error; err != nil {
		return nil, fmt.Errorf("load aws marketplace config: %w", err)
	}
	return &mp, nil
}

func checkMarketplaceInputs(mp *app.AppAWSMarketplaceConfig, inputs []pkgappbundle.InputSpec) error {
	known := make(map[string]bool, len(inputs))
	for _, in := range inputs {
		known[in.Name] = true
	}
	for _, name := range mp.LaunchInputs {
		if !known[name] {
			return fmt.Errorf("aws_marketplace launch_inputs names %q, which is not an input of this app", name)
		}
	}
	for name, value := range mp.StackInputDefaults {
		if !known[name] {
			return fmt.Errorf("aws_marketplace stack_input_defaults names %q, which is not an input of this app", name)
		}
		if _, err := appbundles.RenderStackInputDefault(value, marketplaceInstallIDSentinel); err != nil {
			return fmt.Errorf("aws_marketplace stack_input_defaults %q may only use {{.nuon.install.id}}: %w", name, err)
		}
	}
	return nil
}

var installIDTemplatePattern = regexp.MustCompile(`\{\{-?\s*\.nuon\.install\.id\s*-?\}\}`)

// workloadBoundaries renders only the install ID: the boundary is fixed when the template is
// published, so nothing else about an install is known.
func workloadBoundaries(mp *app.AppAWSMarketplaceConfig) ([]cloudformation.WorkloadBoundary, error) {
	out := make([]cloudformation.WorkloadBoundary, 0, len(mp.WorkloadBoundaries))
	for _, b := range mp.WorkloadBoundaries {
		contents := installIDTemplatePattern.ReplaceAllString(b.Contents, marketplaceInstallIDSentinel)
		if strings.Contains(contents, "{{") {
			return nil, fmt.Errorf("workload boundary %q uses a template other than {{.nuon.install.id}}", b.Name)
		}
		out = append(out, cloudformation.WorkloadBoundary{Name: b.Name, Contents: contents})
	}
	return out, nil
}

func (p *Packager) recordedRunnerImage(ctx context.Context, orgID, appID string) (string, error) {
	var imgs []app.AppAWSMarketplaceRunnerImage
	if err := p.db.WithContext(ctx).
		Where(app.AppAWSMarketplaceRunnerImage{OrgID: orgID, AppID: appID}).
		Order("created_at DESC, id DESC").
		Limit(1).
		Find(&imgs).Error; err != nil {
		return "", fmt.Errorf("load aws marketplace runner image: %w", err)
	}
	if len(imgs) == 0 {
		return "", nil
	}
	if imgs[0].Digest != "" {
		return imgs[0].Repository + "@" + imgs[0].Digest, nil
	}
	return imgs[0].Repository + ":" + imgs[0].Tag, nil
}

// validateNestedTemplates fetches every nested template once and keeps its
// contents on nested, so the package ships exactly what was checked.
func (p *Packager) validateNestedTemplates(ctx context.Context, root []byte, nested []NestedTemplate, sensitiveKeys []string) error {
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
		data, err := p.fetchNestedTemplate(ctx, *n)
		if err != nil {
			return err
		}
		if n.custom {
			err = cloudformation.ValidateMarketplaceCustomNestedTemplate(n.key, data, identityParamsByStack[n.logicalID])
		} else {
			err = cloudformation.ValidateMarketplaceNuonNestedTemplate(n.kind, n.key, data, identityParamsByStack[n.logicalID])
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

func (p *Packager) nestedTemplates(cfg *app.AppConfig) ([]NestedTemplate, error) {
	if err := p.checkNuonNestedTemplateURL("vpc_nested_template_url", cfg.StackConfig.VPCNestedTemplateURL); err != nil {
		return nil, err
	}
	if err := p.checkNuonNestedTemplateURL("runner_nested_template_url", cfg.StackConfig.RunnerNestedTemplateURL); err != nil {
		return nil, err
	}
	nested := []NestedTemplate{
		{logicalID: "VPC", kind: cloudformation.NestedTemplateVPC, key: nestedTemplateKey("vpc", cfg.StackConfig.VPCNestedTemplateURL), source: cfg.StackConfig.VPCNestedTemplateURL},
		{logicalID: "RunnerAutoScalingGroup", kind: cloudformation.NestedTemplateRunner, key: nestedTemplateKey("runner", cfg.StackConfig.RunnerNestedTemplateURL), source: cfg.StackConfig.RunnerNestedTemplateURL},
	}
	for _, stack := range cfg.StackConfig.CustomNestedStacks {
		if !marketplaceNestedNamePattern.MatchString(stack.Name) {
			return nil, fmt.Errorf("custom nested stack name %q cannot be used as a package key", stack.Name)
		}
		source := cloudformation.ResolveCustomNestedStackTemplateURL(p.cfg.AWSCloudFormationStackTemplateBaseURL, cfg.OrgID, cfg.AppID, stack)
		nested = append(nested, NestedTemplate{
			logicalID:    cloudformation.SanitizeNestedStackLogicalID(stack.Name),
			key:          nestedTemplateKey("custom-"+stack.Name, source),
			source:       source,
			contentsHash: stack.ContentsHash,
			custom:       true,
		})
	}

	seen := make(map[string]string, len(nested))
	for _, n := range nested {
		if n.source == "" {
			return nil, fmt.Errorf("nested template %s has no URL", n.key)
		}
		if other, ok := seen[n.source]; ok {
			return nil, fmt.Errorf("nested templates %s and %s load the same URL", other, n.key)
		}
		seen[n.source] = n.key
	}
	return nested, nil
}

// A Nuon nested template is trusted to put the workload permissions boundary on every
// role it creates, and the check on its contents only sees the bytes it is given. A
// vendor-supplied template with the same resource names would skip the boundary, so the
// source is restricted to URLs the control plane operator trusts.
func (p *Packager) checkNuonNestedTemplateURL(field, rawURL string) error {
	if rawURL == "" {
		return nil
	}
	prefixes := p.cfg.AWSMarketplaceNestedTemplateURLPrefixes
	if urlprefix.Matches(prefixes, rawURL) {
		return nil
	}
	allowed := "none configured"
	if len(prefixes) > 0 {
		allowed = strings.Join(prefixes, ", ")
	}
	return fmt.Errorf(
		"%s %q is not allowed for an AWS Marketplace template: it must be an https URL under one of: %s. "+
			"A self-hosted control plane can add prefixes with the AWS_MARKETPLACE_NESTED_TEMPLATE_URL_PREFIXES setting",
		field, rawURL, allowed,
	)
}

func (p *Packager) fetchNestedTemplate(ctx context.Context, n NestedTemplate) ([]byte, error) {
	data, err := publishactivities.FetchStackAsset(ctx, n.source, p.cfg.AWSCloudFormationStackTemplateBaseURL, publishactivities.MaxStackAssetBytes)
	if err != nil {
		return nil, fmt.Errorf("fetch nested template %s: %w", n.key, err)
	}
	if n.contentsHash != "" {
		if actual := fmt.Sprintf("%x", sha256.Sum256(data)); !strings.EqualFold(actual, n.contentsHash) {
			return nil, fmt.Errorf("nested template %s content hash mismatch: expected %s, got %s", n.key, n.contentsHash, actual)
		}
	}
	return quoteZeroDefaults(data), nil
}

var zeroDefaultPattern = regexp.MustCompile(`(?m)^( +Default: +)0[ \t]*$`)

// quoteZeroDefaults works around the AWS Marketplace scan, which reads an unquoted 0 as a
// missing default and rejects the template. CloudFormation treats both the same.
func quoteZeroDefaults(data []byte) []byte {
	return zeroDefaultPattern.ReplaceAll(data, []byte(`${1}"0"`))
}

func nestedTemplateKey(name, source string) string {
	ext := ".yaml"
	if u, err := url.Parse(source); err == nil {
		if e := path.Ext(u.Path); e == ".json" || e == ".yml" || e == ".template" {
			ext = e
		}
	}
	return name + ext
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
