// Package shared renders the parametrized Install Stack template shared across every
// install tracking an App Branch on a given app version, and resolves the parameter
// values a given install substitutes into it.
//
// This package stays free of Temporal worker imports: it is called from both the
// app-branch build workflow (rendering) and the install workflow (parameter
// resolution), and neither caller should pull in the other's worker package.
package shared

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/iancoleman/strcase"

	"github.com/nuonco/nuon/pkg/render"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
)

// maxCloudFormationParameters is CloudFormation's hard limit on the number of
// parameters a template may declare.
const maxCloudFormationParameters = 200

var (
	ErrRenderAppStackTemplateNotImplemented = errors.New("RenderAppStackTemplate not implemented")
	ErrInstallParameterValuesNotImplemented = errors.New("InstallParameterValues not implemented")
)

// Input is everything RenderAppStackTemplate needs to render one app version's shared
// template, or to decide it cannot be shared. It carries no install: the template is
// rendered during the App Branch run, before and independent of any install, so
// whether it can be shared depends on the app config alone.
type Input struct {
	AppConfig      *app.AppConfig    `validate:"required"`
	AppBranchRunID string            `validate:"required"`
	Platform       app.CloudPlatform `validate:"required"`
	Cfg            *internal.Config

	// PhoneHomeAuthActive reports whether phone-home auth is active for the platform.
	// Without it the runner cannot fetch its token, and the runner token is never
	// allowed in the shared template, so the render skips.
	PhoneHomeAuthActive bool

	// PhoneHomeScript is the inline source for the phone-home Lambda. Empty uses
	// defaultPhoneHomeScript.
	PhoneHomeScript string

	// RunnerContainerImageTag is the ctl-api default runner image tag, used when the
	// runner config does not pin one.
	RunnerContainerImageTag string

	// TemplateFetchClient fetches the VPC, runner and custom nested templates. Nil
	// uses the default vendor template fetch client.
	TemplateFetchClient *http.Client
}

// Result is the outcome of rendering, or declining to render, one app version's
// shared template. When SkipReason is set, every other field except Platform is empty.
type Result struct {
	Platform app.CloudPlatform

	// Contents and Checksum hold the CloudFormation template.
	Contents []byte
	Checksum string

	// TerraformContents and TerraformChecksum hold the tfvars envelope for the fixed
	// AWS Terraform module.
	TerraformContents []byte
	TerraformChecksum string

	Parameters []app.AppStackTemplateParameter

	SkipReason string
}

// --- Identity parameters -----------------------------------------------------------
//
// These are the fixed, always-declared parameters the plan names under "What the
// shared template contains": every install-specific identity value the renderer
// would otherwise bake into the template as a literal. The render substitutes a
// unique sentinel for each one in place of the real value (there is no real install
// yet), renders through the exact per-install AWS pipeline, and then walks the
// marshaled template replacing every occurrence of a sentinel with a CloudFormation
// Ref or Fn::Sub. This keeps every call site that embeds an install ID, tag, role
// name, secret name, or phone-home value today working unmodified: the substitution
// pass is generic over where in the template a sentinel appears, not over the ~90
// places one is produced.
const (
	paramInstallID             = "InstallID"
	paramOrgID                 = "OrgID"
	paramAppID                 = "AppID"
	paramRunnerID              = "RunnerID"
	paramRunnerAPIURL          = "RunnerApiUrl"
	paramPhoneHomeID           = "PhoneHomeID"
	paramPhoneHomeURL          = "PhoneHomeURL"
	paramPhoneHomeSecretARN    = "PhoneHomeSecretARN"
	paramPhoneHomeSecretRegion = "PhoneHomeSecretRegion"
)

// identityParamNames and the parameters getRunnerParameters always declares
// (RunnerInstanceType, RunnerRootVolumeSize) are never candidates for the
// nested-stack-parameter lift pass below: they already have a stable,
// unprefixed top-level name of their own.
var nonLiftableTopLevelParams = map[string]bool{
	"RunnerInstanceType":     true,
	"RunnerRootVolumeSize":   true,
	"EnableTelemetryIngress": true,
}

const (
	sentinelInstallID             = "nuon-shared-tpl-sentinel-install-id"
	sentinelOrgID                 = "nuon-shared-tpl-sentinel-org-id"
	sentinelAppID                 = "nuon-shared-tpl-sentinel-app-id"
	sentinelRunnerID              = "nuon-shared-tpl-sentinel-runner-id"
	sentinelRunnerAPIURL          = "https://nuon-shared-tpl.invalid/runner-api"
	sentinelPhoneHomeID           = "nuon-shared-tpl-sentinel-phone-home-id"
	sentinelPhoneHomeURL          = "https://nuon-shared-tpl.invalid/phone-home"
	sentinelPhoneHomeSecretARN    = "arn:aws:secretsmanager:us-east-1:000000000000:secret:nuon-shared-tpl-sentinel"
	sentinelPhoneHomeSecretRegion = "nuon-shared-tpl-sentinel-region"
	sentinelAPIToken              = "nuon-shared-tpl-sentinel-api-token"

	defaultPhoneHomeScript = "print('phone home')"
)

// inputPlaceholderPattern matches the per-install-input placeholder tokens
// renderConfigWithPlaceholders substitutes for install-input template references,
// mirroring appbundle.InputPlaceholder's role for zero-install bundle compilation
// (see internal/app/appbundles/root_render.go): there is no install yet to supply a
// real value, so every reference is rendered against a placeholder unique enough
// that it cannot collide with real app-authored content, then discovered and turned
// into a declared CloudFormation parameter.
var inputPlaceholderPattern = regexp.MustCompile(`NUONSHAREDTPLINPUT_([A-Za-z0-9_]+)_END`)

func inputPlaceholder(name string) string {
	return "NUONSHAREDTPLINPUT_" + name + "_END"
}

type paramSub struct {
	token string
	name  string
}

func identitySubs() []paramSub {
	return []paramSub{
		{sentinelInstallID, paramInstallID},
		{sentinelOrgID, paramOrgID},
		{sentinelAppID, paramAppID},
		{sentinelRunnerID, paramRunnerID},
		{sentinelRunnerAPIURL, paramRunnerAPIURL},
		{sentinelPhoneHomeID, paramPhoneHomeID},
		{sentinelPhoneHomeURL, paramPhoneHomeURL},
		{sentinelPhoneHomeSecretARN, paramPhoneHomeSecretARN},
		{sentinelPhoneHomeSecretRegion, paramPhoneHomeSecretRegion},
	}
}

func identityParameters() []app.AppStackTemplateParameter {
	return []app.AppStackTemplateParameter{
		{Name: paramInstallID, Type: "String", Source: app.AppStackTemplateParameterSourceInstall},
		{Name: paramOrgID, Type: "String", Source: app.AppStackTemplateParameterSourceInstall},
		{Name: paramAppID, Type: "String", Source: app.AppStackTemplateParameterSourceInstall},
		{Name: paramRunnerID, Type: "String", Source: app.AppStackTemplateParameterSourceRunner},
		{Name: paramRunnerAPIURL, Type: "String", Source: app.AppStackTemplateParameterSourceRunner},
		{Name: paramPhoneHomeID, Type: "String", Source: app.AppStackTemplateParameterSourcePhoneHome},
		{Name: paramPhoneHomeURL, Type: "String", Source: app.AppStackTemplateParameterSourcePhoneHome},
		{Name: paramPhoneHomeSecretARN, Type: "String", Secret: true, Source: app.AppStackTemplateParameterSourcePhoneHome},
		{Name: paramPhoneHomeSecretRegion, Type: "String", Source: app.AppStackTemplateParameterSourcePhoneHome},
	}
}

// RenderAppStackTemplate renders the shared, parametrized Install Stack template for
// one app version, or returns a Result with SkipReason set when the config cannot be
// shared. Shared templates are AWS only: every other platform returns a skip naming
// the platform. The result never contains install-specific values. Any nested
// template fetch failure fails the render with an error, the same way it fails a
// per-install render -- it is never treated as a skip reason.
func RenderAppStackTemplate(input *Input) (*Result, error) {
	if input == nil || input.AppConfig == nil {
		return nil, fmt.Errorf("app config is required")
	}

	if input.Platform != app.CloudPlatformAWS {
		return &Result{
			Platform:   input.Platform,
			SkipReason: fmt.Sprintf("Shared stack templates are not supported on %s.", input.Platform),
		}, nil
	}

	if !input.PhoneHomeAuthActive {
		return &Result{
			Platform:   input.Platform,
			SkipReason: "phone-home auth is required: without it the runner has no way to fetch its token, which the shared template never carries",
		}, nil
	}

	cfg := input.AppConfig
	if cfg.RunnerConfig.PhoneHomeScriptURL != "" {
		return &Result{
			Platform:   input.Platform,
			SkipReason: "custom phone_home_script_url is not supported for shared stack templates",
		}, nil
	}

	internalCfg := input.Cfg
	if internalCfg == nil {
		internalCfg = &internal.Config{}
	}
	phoneHomeScript := input.PhoneHomeScript
	if phoneHomeScript == "" {
		phoneHomeScript = defaultPhoneHomeScript
	}

	tpl := cloudformation.NewTemplates(cloudformation.Params{Cfg: internalCfg}).WithTemplateFetchClient(input.TemplateFetchClient)

	if url := cfg.StackConfig.RunnerNestedTemplateURL; url != "" {
		declaresToken, err := tpl.DeclaresParameter(url, "RunnerApiToken")
		if err != nil {
			return nil, fmt.Errorf("fetch runner nested template: %w", err)
		}
		if declaresToken {
			return &Result{
				Platform:   input.Platform,
				SkipReason: "the runner nested template declares a RunnerApiToken parameter; it must be upgraded to v0.4.0 or newer before this app version can share a stack template",
			}, nil
		}
	}

	renderedCfg, failedField, err := renderConfigWithPlaceholders(cfg)
	if err != nil {
		return &Result{
			Platform:   input.Platform,
			SkipReason: fmt.Sprintf("the %s config references install state that cannot be expressed as a CloudFormation parameter: %v", failedField, err),
		}, nil
	}

	// Same rule generateinstallstackversion.Signal.Execute applies for AWS: the
	// app's own InitScriptURL wins, DefaultAWSRunnerInitScript otherwise.
	runnerInitScriptURL := stacks.DefaultAWSRunnerInitScript
	if cfg.RunnerConfig.InitScriptURL != "" {
		runnerInitScriptURL = cfg.RunnerConfig.InitScriptURL
	}

	tmplInput := &stacks.TemplateInput{
		Install: &app.Install{
			ID:          sentinelInstallID,
			OrgID:       sentinelOrgID,
			AppID:       sentinelAppID,
			AppConfigID: cfg.ID,
		},
		CloudFormationStackVersion: &app.InstallStackVersion{
			InstallID:    sentinelInstallID,
			AppConfigID:  cfg.ID,
			PhoneHomeID:  sentinelPhoneHomeID,
			PhoneHomeURL: sentinelPhoneHomeURL,
		},
		InstallState:          &state.State{},
		AppCfg:                renderedCfg,
		Runner:                &app.Runner{ID: sentinelRunnerID, OrgID: sentinelOrgID},
		Settings:              &app.RunnerGroupSettings{RunnerAPIURL: sentinelRunnerAPIURL},
		RunnerEnvVars:         stacks.FormatRunnerEnvVars(&cfg.RunnerConfig, input.RunnerContainerImageTag),
		APIToken:              sentinelAPIToken,
		RunnerInitScriptURL:   runnerInitScriptURL,
		PhonehomeScript:       phoneHomeScript,
		PhoneHomeSecretARN:    sentinelPhoneHomeSecretARN,
		PhoneHomeSecretRegion: sentinelPhoneHomeSecretRegion,
		BundleCompile:         true,
		Parametrized:          true,
	}

	tmpl, _, err := tpl.Template(tmplInput)
	if err != nil {
		return nil, fmt.Errorf("unable to render a parametrized template for this app config: %w", err)
	}

	// Must run before tmpl.JSON(): strips the side-channel metadata key so it
	// never reaches the shared template, matching RenderAWSStackTemplate's
	// upload path (internal/app/installs/worker/activities/render_aws_stack_template.go).
	cloudformation.ExtractAndStripCustomStacksInputParameters(tmpl)

	// tmpl.JSON() runs goformation's intrinsic post-processing
	// (intrinsics.ProcessJSON), decoding every base64-encoded Ref/Fn::Sub it
	// produced internally (e.g. nested stack Parameters built with
	// cloudformation.Ref()). json.Marshal(tmpl) would leave those encoded,
	// and CloudFormation rejects a template that contains them.
	raw, err := tmpl.JSON()
	if err != nil {
		return nil, fmt.Errorf("marshal parametrized template: %w", err)
	}

	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, fmt.Errorf("decode parametrized template: %w", err)
	}

	inputNames := discoverInputPlaceholders(raw)

	subs := identitySubs()
	for _, name := range inputNames {
		subs = append(subs, paramSub{token: inputPlaceholder(name), name: strcase.ToCamel(name)})
	}

	substituted, ok := substituteSentinels(generic, subs).(map[string]any)
	if !ok {
		return nil, fmt.Errorf("substituted template root is not an object")
	}

	params, _ := substituted["Parameters"].(map[string]any)
	if params == nil {
		params = map[string]any{}
	}

	// Every nested stack parameter the VPC, runner and custom nested templates
	// declare -- other than the ones Nuon sets itself -- lifts to a top-level
	// parameter named <NestedStackLogicalID><Parameter>; the nested stack passes
	// it through with Ref. The VPC/runner/custom-nested-stack renderers already
	// Ref every such parameter at its own (unprefixed) name on the parent stack,
	// so this walks the rendered template rather than re-deriving the set.
	nestedLiftedParams, err := liftNestedStackParameters(substituted)
	if err != nil {
		return nil, err
	}

	for _, p := range identityParameters() {
		params[p.Name] = map[string]any{"Type": "String"}
	}
	for _, name := range inputNames {
		params[strcase.ToCamel(name)] = map[string]any{"Type": "String"}
	}
	substituted["Parameters"] = params

	contents, err := json.MarshalIndent(substituted, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal substituted template: %w", err)
	}

	if strings.Contains(string(contents), "RunnerApiToken") {
		return nil, fmt.Errorf("rendered shared template unexpectedly contains RunnerApiToken")
	}

	resultParams := identityParameters()
	for _, name := range inputNames {
		resultParams = append(resultParams, app.AppStackTemplateParameter{
			Name:   strcase.ToCamel(name),
			Type:   "String",
			Source: app.AppStackTemplateParameterSourceInstall,
		})
	}
	resultParams = append(resultParams, nestedLiftedParams...)

	// Every remaining declared parameter (RunnerInstanceType, RunnerRootVolumeSize,
	// PhoneHomeS3Bucket/Key, EnableTelemetryIngress, ...) is config-sourced and not a
	// lifted nested parameter; it still needs its Default/HasDefault recorded so
	// InstallParameterValues can omit it when the install does not override it.
	known := map[string]bool{}
	for _, p := range resultParams {
		known[p.Name] = true
	}
	for name := range params {
		if known[name] {
			continue
		}
		pdef, _ := params[name].(map[string]any)
		p := app.AppStackTemplateParameter{Name: name, Source: app.AppStackTemplateParameterSourceConfig}
		if typ, ok := pdef["Type"].(string); ok {
			p.Type = typ
		}
		if def, ok := pdef["Default"]; ok {
			p.HasDefault = true
			p.Default = fmt.Sprintf("%v", def)
		}
		resultParams = append(resultParams, p)
	}

	if len(resultParams) > maxCloudFormationParameters {
		return &Result{
			Platform:   input.Platform,
			SkipReason: fmt.Sprintf("this app config declares %d template parameters, which is over CloudFormation's 200-parameter limit", len(resultParams)),
		}, nil
	}

	return &Result{
		Platform:   input.Platform,
		Contents:   contents,
		Checksum:   sha256Hex(contents),
		Parameters: resultParams,
	}, nil
}

// liftedParamExclusions are top-level parameter names a nested stack's
// Properties.Parameters may Ref that must never be renamed by
// liftNestedStackParameters: the fixed identity parameters (substituted in
// above) and the parameters getRunnerParameters already declares at a stable,
// unprefixed name of their own.
func liftedParamExclusions() map[string]bool {
	excluded := map[string]bool{}
	for _, p := range identityParameters() {
		excluded[p.Name] = true
	}
	for name := range nonLiftableTopLevelParams {
		excluded[name] = true
	}
	return excluded
}

// liftNestedStackParameters walks every AWS::CloudFormation::Stack resource in
// a rendered, sentinel-substituted template and renames each top-level
// parameter one of them Refs at an unprefixed name (its own nested template's
// parameter name, e.g. VpcCidr) to <NestedStackLogicalID><Parameter> (e.g.
// VPCVpcCidr), fixing up the nested stack's own Ref to match. It mutates
// substituted in place and returns the app.AppStackTemplateParameter entries
// for every parameter it lifted, in a deterministic order.
func liftNestedStackParameters(substituted map[string]any) ([]app.AppStackTemplateParameter, error) {
	resources, _ := substituted["Resources"].(map[string]any)
	topParams, _ := substituted["Parameters"].(map[string]any)
	if resources == nil || topParams == nil {
		return nil, nil
	}
	excluded := liftedParamExclusions()

	var logicalIDs []string
	for logicalID := range resources {
		logicalIDs = append(logicalIDs, logicalID)
	}
	sort.Strings(logicalIDs)

	var lifted []app.AppStackTemplateParameter
	for _, logicalID := range logicalIDs {
		res, ok := resources[logicalID].(map[string]any)
		if !ok {
			continue
		}
		if typ, _ := res["Type"].(string); typ != "AWS::CloudFormation::Stack" {
			continue
		}
		props, _ := res["Properties"].(map[string]any)
		nestedParams, _ := props["Parameters"].(map[string]any)

		var nestedParamNames []string
		for name := range nestedParams {
			nestedParamNames = append(nestedParamNames, name)
		}
		sort.Strings(nestedParamNames)

		for _, nestedParamName := range nestedParamNames {
			target, ok := extractRefTarget(nestedParams[nestedParamName])
			if !ok || excluded[target] {
				continue
			}
			topParamDef, ok := topParams[target].(map[string]any)
			if !ok {
				// Already lifted under this exact bare name by another nested
				// stack's reference to it, or not a real top-level parameter
				// (e.g. a resource logical ID).
				continue
			}

			liftedName := logicalID + target
			delete(topParams, target)
			topParams[liftedName] = topParamDef
			nestedParams[nestedParamName] = map[string]any{"Ref": liftedName}

			p := app.AppStackTemplateParameter{
				Name:            liftedName,
				Source:          app.AppStackTemplateParameterSourceNestedStack,
				NestedStack:     logicalID,
				NestedParameter: nestedParamName,
			}
			if typ, ok := topParamDef["Type"].(string); ok {
				p.Type = typ
			}
			if def, ok := topParamDef["Default"]; ok {
				p.HasDefault = true
				p.Default = fmt.Sprintf("%v", def)
			}
			lifted = append(lifted, p)
		}
	}
	return lifted, nil
}

// renderConfigWithPlaceholders mirrors appbundle.RenderConfigForStackCompile
// (internal/app/appbundles/root_render.go), the established precedent for
// rendering an app config's Go-template fields with no real install: install
// inputs are seeded as placeholder tokens rather than real values, and the
// identity fields (install/org/app id) resolve to the same sentinels used
// everywhere else in this render, so an install.id-style reference substitutes
// identically to the Go-struct literal one. Returns the block name that failed
// to render (e.g. "permissions") so the caller can report a skip reason naming
// it, per the plan's "an install input used somewhere a parameter cannot be
// substituted" skip case.
// goTemplateActionPattern and goTemplateRootPattern find every `{{ ... }}` action
// in a block's raw JSON and the first dotted identifier each one references, so
// unresolvableTemplateRefs can check it against the data renderConfigWithPlaceholders
// actually seeds before ever executing the template -- RenderTextV2 resolves a
// missing map key to the template's zero value rather than erroring, so checking the
// rendered output after the fact cannot tell a legitimate reference from one this
// render has no data for.
var (
	goTemplateActionPattern = regexp.MustCompile(`\{\{[^}]*\}\}`)
	goTemplateRootPattern   = regexp.MustCompile(`\.([A-Za-z_][A-Za-z0-9_]*)(?:\.[A-Za-z0-9_]+)*`)
)

// unresolvableTemplateRefs reports the first `{{ ... }}` action in raw whose
// referenced root is not in allowedRoots, if any.
func unresolvableTemplateRefs(raw []byte, allowedRoots map[string]bool) string {
	for _, action := range goTemplateActionPattern.FindAllString(string(raw), -1) {
		roots := goTemplateRootPattern.FindAllStringSubmatch(action, -1)
		for _, m := range roots {
			if !allowedRoots[m[1]] {
				return action
			}
		}
	}
	return ""
}

func renderConfigWithPlaceholders(cfg *app.AppConfig) (*app.AppConfig, string, error) {
	allowedRoots := map[string]bool{"nuon": true}
	for _, input := range cfg.InputConfig.AppInputs {
		allowedRoots["install_input_"+input.Name] = true
	}

	data := map[string]any{
		"nuon": map[string]any{
			"install": map[string]any{"id": sentinelInstallID},
			"org":     map[string]any{"id": sentinelOrgID},
			"app":     map[string]any{"id": sentinelAppID},
		},
	}
	for _, input := range cfg.InputConfig.AppInputs {
		data["install_input_"+input.Name] = inputPlaceholder(input.Name)
	}

	out := *cfg

	blocks := []struct {
		name string
		src  any
		dst  any
	}{
		{"permissions", &cfg.PermissionsConfig, &out.PermissionsConfig},
		{"break glass", &cfg.BreakGlassConfig, &out.BreakGlassConfig},
		{"secrets", &cfg.SecretsConfig, &out.SecretsConfig},
		{"stack", &cfg.StackConfig, &out.StackConfig},
	}
	// Checked before rendering, directly against the raw []byte policy contents:
	// json.Marshal base64-encodes a []byte field, so scanning the marshaled JSON
	// can never see the template syntax inside it, and RenderTextV2 resolves a
	// reference to data this render never seeds (e.g. .InstallState, which only
	// exists per-install) to the template's zero value rather than erroring, so
	// nothing downstream can tell that render apart from a legitimate one by its
	// output alone.
	permissionsPolicies := concatPolicyContents(cfg.PermissionsConfig.Roles)
	permissionsPolicies = append(permissionsPolicies, concatPolicyContents(cfg.PermissionsConfig.CustomRoles)...)
	if ref := unresolvableTemplateRefs(permissionsPolicies, allowedRoots); ref != "" {
		return nil, "permissions", fmt.Errorf("references %q, which has no install to resolve it against in a shared template", ref)
	}
	if ref := unresolvableTemplateRefs(concatPolicyContents(cfg.BreakGlassConfig.Roles), allowedRoots); ref != "" {
		return nil, "break glass", fmt.Errorf("references %q, which has no install to resolve it against in a shared template", ref)
	}

	for _, b := range blocks {
		if err := deepCopyBlock(b.src, b.dst); err != nil {
			return nil, b.name, fmt.Errorf("copy %s config: %w", b.name, err)
		}
	}
	for _, b := range blocks {
		if err := render.RenderStruct(b.dst, data); err != nil {
			return nil, b.name, err
		}
	}

	return &out, "", nil
}

// concatPolicyContents concatenates every policy document across a permissions-style
// config's roles (standard and custom), for scanning raw Go-template syntax before it
// is base64-hidden by a JSON round trip.
func concatPolicyContents(roles []app.AppAWSIAMRoleConfig) []byte {
	var out []byte
	for _, role := range roles {
		for _, policy := range role.Policies {
			out = append(out, policy.Contents...)
			out = append(out, '\n')
		}
	}
	return out
}

func deepCopyBlock(src, dst any) error {
	raw, err := json.Marshal(src)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func discoverInputPlaceholders(raw []byte) []string {
	matches := inputPlaceholderPattern.FindAllSubmatch(raw, -1)
	seen := map[string]bool{}
	var names []string
	for _, m := range matches {
		name := string(m[1])
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// substituteSentinels walks a generic JSON structure (as produced by
// json.Unmarshal into `any`) and replaces every string value matching a known
// sentinel, in whole or in part, with the CloudFormation intrinsic that
// resolves to the real value once the parameter it names is supplied: a
// whole-string match becomes {"Ref": name}, and a substring match (e.g. a
// name built with fmt.Sprintf("%s-provision", installID)) becomes
// {"Fn::Sub": "...${Name}..."}. Map keys are never substituted, so logical
// IDs are untouched. This is what lets the renderer reuse every existing
// place a sentinel-holding value is produced without editing that call site.
func substituteSentinels(v any, subs []paramSub) any {
	switch val := v.(type) {
	case string:
		return substituteString(val, subs)
	case map[string]any:
		if len(val) == 1 {
			if subVal, hasSub := val["Fn::Sub"]; hasSub {
				switch s := subVal.(type) {
				case string:
					return map[string]any{"Fn::Sub": replaceSentinelsInPattern(s, subs)}
				case []any:
					if len(s) == 2 {
						p := s[0]
						if pStr, ok := p.(string); ok {
							p = replaceSentinelsInPattern(pStr, subs)
						}
						return map[string]any{"Fn::Sub": []any{p, substituteSentinels(s[1], subs)}}
					}
				}
			}
		}
		out := make(map[string]any, len(val))
		for k, vv := range val {
			out[k] = substituteSentinels(vv, subs)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, vv := range val {
			out[i] = substituteSentinels(vv, subs)
		}
		return out
	default:
		return v
	}
}

func replaceSentinelsInPattern(pattern string, subs []paramSub) string {
	for _, sub := range subs {
		if strings.Contains(pattern, sub.token) {
			pattern = strings.ReplaceAll(pattern, sub.token, "${"+sub.name+"}")
		}
	}
	return pattern
}

func substituteString(s string, subs []paramSub) any {
	for _, sub := range subs {
		if s == sub.token {
			return map[string]any{"Ref": sub.name}
		}
	}

	found := false
	for _, sub := range subs {
		if strings.Contains(s, sub.token) {
			found = true
			break
		}
	}
	if found {
		pattern := strings.ReplaceAll(s, "${", "${!")
		pattern = replaceSentinelsInPattern(pattern, subs)
		return map[string]any{"Fn::Sub": pattern}
	}

	return s
}

// extractRefTarget reports the logical name a plain CloudFormation Ref
// targets. A nested stack's own Parameters map (built via extractNestedStackParameters
// using goformation's cloudformation.Ref helper) stores it base64-encoded --
// goformation's own intrinsic-encoding convention, normally decoded by
// Template.JSON() -- while this package's own sentinel substitution
// (substituteSentinels) stores a plain, already-decoded {"Ref": name} map.
// This accepts either representation, since a nested stack's Parameters can
// contain both in the same rendered template.
func extractRefTarget(v any) (string, bool) {
	switch val := v.(type) {
	case map[string]any:
		if len(val) != 1 {
			return "", false
		}
		ref, ok := val["Ref"].(string)
		return ref, ok
	case string:
		decoded, err := base64.StdEncoding.DecodeString(val)
		if err != nil {
			return "", false
		}
		var m map[string]any
		if err := json.Unmarshal(decoded, &m); err != nil || len(m) != 1 {
			return "", false
		}
		ref, ok := m["Ref"].(string)
		return ref, ok
	default:
		return "", false
	}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// InstallParameterValues resolves the values an install substitutes into a shared
// template's Parameters. The returned map is keyed by parameter name and covers every
// entry in template.Parameters. AWSNestedStackParameters and RunnerImageID/
// RunnerImageAutoUpdate overrides are pass-through: an install may set these for a
// nested stack parameter the shared template never had to declare (the per-install
// renderer applies them directly to the nested stack, not to a parent parameter), so
// they are added to the result even when absent from template.Parameters.
func InstallParameterValues(inp *stacks.TemplateInput, template *app.AppStackTemplate) (map[string]string, error) {
	if inp == nil || inp.Install == nil {
		return nil, fmt.Errorf("install is required")
	}
	if template == nil {
		return nil, fmt.Errorf("template is required")
	}
	install := inp.Install

	declared := make(map[string]app.AppStackTemplateParameter, len(template.Parameters))
	for _, p := range template.Parameters {
		declared[p.Name] = p
	}

	// Always-present identity/runner/phone-home values, matching the plan's "install,
	// stack version phone-home ID/URL, phone-home secret ARN/region" list. Each is
	// only added when the template actually declares it, so a template rendered
	// before one of these existed cannot gain a value it never declared.
	var runnerAPIURL string
	if inp.Settings != nil && inp.Settings.RunnerAPIURL != "" {
		runnerAPIURL = inp.Settings.RunnerAPIURL
	} else if inp.AppCfg != nil {
		runnerAPIURL = inp.AppCfg.RunnerConfig.RunnerAPIURL
	}

	identityValues := map[string]string{
		paramInstallID:    install.ID,
		paramOrgID:        install.OrgID,
		paramAppID:        install.AppID,
		paramRunnerID:     install.RunnerID,
		paramRunnerAPIURL: runnerAPIURL,
	}
	if inp.CloudFormationStackVersion != nil {
		identityValues[paramPhoneHomeID] = inp.CloudFormationStackVersion.PhoneHomeID
		identityValues[paramPhoneHomeURL] = inp.CloudFormationStackVersion.PhoneHomeURL
	}
	identityValues[paramPhoneHomeSecretARN] = inp.PhoneHomeSecretARN
	identityValues[paramPhoneHomeSecretRegion] = inp.PhoneHomeSecretRegion

	values := make(map[string]string, len(template.Parameters))
	for name, val := range identityValues {
		if _, ok := declared[name]; ok {
			values[name] = val
		}
	}

	// Install-input-sourced parameters: resolve from the install's current input
	// values, matching the install input the renderer discovered this parameter
	// name from (strcase.ToCamel(input.Name)).
	if inp.AppCfg != nil && install.CurrentInstallInputs != nil {
		for _, ai := range inp.AppCfg.InputConfig.AppInputs {
			name := strcase.ToCamel(ai.Name)
			p, ok := declared[name]
			if !ok || p.Source != app.AppStackTemplateParameterSourceInstall {
				continue
			}
			if val, ok := install.CurrentInstallInputs.Values[ai.Name]; ok && val != nil {
				values[name] = *val
			}
		}
	}

	// AWSNestedStackParameters overrides: applied with the same validation and
	// rendering the per-install path uses (cloud connection required, parameter
	// must be declared, install-state template rendering;
	// cloudformation.Templates.ResolveNestedStackOverrides factors the per-install
	// side of this out so it never drifts). "Declared" here means the shared
	// template actually lifted that nested parameter to the top level -- it
	// never needs to refetch the vendor's nested template, unlike the per-install
	// path, because the lift already recorded everything the per-install
	// fetch-and-check would discover.
	if install.InstallConfig != nil {
		for logicalID, stack := range install.InstallConfig.AWSNestedStackParameters {
			if len(stack.Parameters) == 0 {
				continue
			}
			if install.CloudConnectionID == nil {
				return nil, fmt.Errorf("nested stack parameter overrides require an AWS cloud connection")
			}
			overrides := make(map[string]string, len(stack.Parameters))
			for k, v := range stack.Parameters {
				overrides[k] = v
			}
			for nestedParamName := range overrides {
				if liftedParameterName(template, logicalID, nestedParamName) == "" {
					return nil, fmt.Errorf("nested stack %q: parameter %q is not declared in the template", logicalID, nestedParamName)
				}
			}
			stateData, err := inp.InstallState.AsMap()
			if err != nil {
				return nil, fmt.Errorf("unable to get install state for nested stack parameters: %w", err)
			}
			if err := render.RenderTextStringMap(overrides, stateData); err != nil {
				return nil, fmt.Errorf("unable to render nested stack %q parameters: %w", logicalID, err)
			}
			for nestedParamName, value := range overrides {
				values[liftedParameterName(template, logicalID, nestedParamName)] = value
			}
		}
	}

	// RunnerImageID/RunnerImageAutoUpdate overrides arrive through the runner
	// nested stack's lifted RunnerAmiId/RunnerAmiAutoUpdate parameters, not a
	// top-level RunnerImageID parameter of their own.
	if install.InstallConfig != nil {
		if install.InstallConfig.RunnerImageID != nil {
			if name := liftedParameterName(template, "RunnerAutoScalingGroup", "RunnerAmiId"); name != "" {
				values[name] = *install.InstallConfig.RunnerImageID
			}
		}
		if install.InstallConfig.RunnerImageAutoUpdate != nil {
			if name := liftedParameterName(template, "RunnerAutoScalingGroup", "RunnerAmiAutoUpdate"); name != "" {
				values[name] = fmt.Sprintf("%t", *install.InstallConfig.RunnerImageAutoUpdate)
			}
		}
	}

	// AWSStackParameters overrides: root CloudFormation parameter values. On the
	// per-install path these are passed as stack parameter values
	// (render_aws_stack_template.go); on the shared path they become install
	// values with the same validation -- an AWS cloud connection is required, and
	// each overridden parameter must be declared in the shared template's own
	// Parameters -- and the same install-state rendering.
	if install.InstallConfig != nil && len(install.InstallConfig.AWSStackParameters) > 0 {
		if install.CloudConnectionID == nil {
			return nil, fmt.Errorf("root stack parameter overrides require an AWS cloud connection")
		}
		overrides := maps.Clone(install.InstallConfig.AWSStackParameters)
		for name := range overrides {
			if _, ok := declared[name]; !ok {
				return nil, fmt.Errorf("root CloudFormation parameter %q is not declared in the install stack template", name)
			}
		}
		stateData, err := inp.InstallState.AsMap()
		if err != nil {
			return nil, fmt.Errorf("unable to get install state for stack parameters: %w", err)
		}
		if err := render.RenderTextStringMap(overrides, stateData); err != nil {
			return nil, fmt.Errorf("unable to render root stack parameters: %w", err)
		}
		for name, value := range overrides {
			values[name] = value
		}
	}

	// Parameters with a default are omitted from the install's values unless the
	// install overrode them above.
	for name, p := range declared {
		if !p.HasDefault {
			continue
		}
		if val, ok := values[name]; ok && val != p.Default {
			continue
		}
		delete(values, name)
	}

	return values, nil
}

// nestedStackTemplateURLs maps every nested stack logical ID this app config
// declares to its template URL, so InstallParameterValues can resolve
// AWSNestedStackParameters overrides for each.
func nestedStackTemplateURLs(cfg *app.AppConfig) map[string]string {
	urls := map[string]string{}
	if cfg == nil {
		return urls
	}
	if cfg.StackConfig.VPCNestedTemplateURL != "" {
		urls["VPC"] = cfg.StackConfig.VPCNestedTemplateURL
	}
	if cfg.StackConfig.RunnerNestedTemplateURL != "" {
		urls["RunnerAutoScalingGroup"] = cfg.StackConfig.RunnerNestedTemplateURL
	}
	for _, custom := range cfg.StackConfig.CustomNestedStacks {
		if custom.Name != "" && custom.TemplateURL != "" {
			urls[custom.Name] = custom.TemplateURL
		}
	}
	return urls
}

// liftedParameterName returns the top-level parameter name RenderAppStackTemplate
// lifted a nested stack's own parameter to (<NestedStackLogicalID><Parameter>), or
// "" when the shared template never declared it -- an install overriding a nested
// parameter the template does not declare.
func liftedParameterName(template *app.AppStackTemplate, logicalID, nestedParameter string) string {
	for _, p := range template.Parameters {
		if p.Source == app.AppStackTemplateParameterSourceNestedStack && p.NestedStack == logicalID && p.NestedParameter == nestedParameter {
			return p.Name
		}
	}
	return ""
}
