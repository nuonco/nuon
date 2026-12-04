package shared

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
)

// nestedStacksLocalFetchClient fetches nested templates for both the shared and
// the per-install render. Requests to example.com are answered from the fixture
// templates in this file, so app configs keep stable URLs (the golden file embeds
// them). Every other host goes to the local fetch client, which can reach this
// file's httptest servers.
func nestedStacksLocalFetchClient() *http.Client {
	local := stacks.NewLocalTemplateFetchClient()
	fallback := local.Transport
	if fallback == nil {
		fallback = http.DefaultTransport
	}
	return &http.Client{Timeout: local.Timeout, Transport: fixtureTemplateTransport{fallback: fallback}}
}

var fixtureTemplatesByPath = map[string]string{
	"/acme/vpc.yaml":    minimalVPCTemplateYAML,
	"/acme/runner.yaml": minimalRunnerASGTemplateYAML,
}

type fixtureTemplateTransport struct {
	fallback http.RoundTripper
}

func (f fixtureTemplateTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != "example.com" {
		return f.fallback.RoundTrip(req)
	}
	body, ok := fixtureTemplatesByPath[req.URL.Path]
	status := http.StatusOK
	if !ok {
		status, body = http.StatusNotFound, "not found"
	}
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{"Content-Type": []string{"text/yaml"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

// Fixtures below use fictional names/IDs only (acme-*), per repo convention.
//
// RenderAppStackTemplate and InstallParameterValues are still stubs that always
// return a not-implemented error (see shared.go). Every case below that expects
// require.NoError on that call currently fails there, documented per test, not
// on a compile error or on a passing assertion against the stub.

func minimalAWSAppConfig() *app.AppConfig {
	return &app.AppConfig{
		ID:    "cfg_acme_aws",
		AppID: "app_acme",
		OrgID: "org_acme",
		StackConfig: app.AppStackConfig{
			VPCNestedTemplateURL:    "https://example.com/acme/vpc.yaml",
			RunnerNestedTemplateURL: "https://example.com/acme/runner.yaml",
		},
		RunnerConfig: app.AppRunnerConfig{
			Type:          app.AppRunnerTypeAWS,
			InitScriptURL: "https://example.com/init.sh",
		},
	}
}

func fixtureInstall(platform app.CloudPlatform) *app.Install {
	install := &app.Install{
		ID:          "inl_acme_01",
		AppID:       "app_acme",
		OrgID:       "org_acme",
		AppConfigID: "cfg_acme_aws",
		RunnerID:    "run_acme_01",
	}
	if platform == app.CloudPlatformAWS {
		install.AWSAccount = &app.AWSAccount{Region: "us-east-1"}
	}
	return install
}

func fixtureTemplate(platform app.CloudPlatform, params []app.AppStackTemplateParameter) *app.AppStackTemplate {
	return &app.AppStackTemplate{
		ID:          "ast_acme_01",
		AppID:       "app_acme",
		OrgID:       "org_acme",
		AppConfigID: "cfg_acme_aws",
		Platform:    platform,
		Parameters:  params,
	}
}

// fixtureTemplateInput builds the stacks.TemplateInput a per-install render of
// install gets, with install stack overrides already applied (see
// internal/app/install_stack_overrides.go), so it can be passed, unchanged, to
// both the per-install renderer (for the name-equivalence comparison) and to
// InstallParameterValues. Callers must not build a second, divergent input for
// either call: that is exactly the drift this fixture exists to prevent.
func fixtureTemplateInput(appCfg *app.AppConfig, install *app.Install, phoneHomeSecretARN, phoneHomeSecretRegion string) *stacks.TemplateInput {
	stackCfg := appCfg.StackConfig
	app.ApplyInstallStackOverrides(install, &stackCfg)

	runnerCfg := appCfg.RunnerConfig
	app.ApplyInstallRunnerImageOverrides(install, &runnerCfg)

	appCfgCopy := *appCfg
	appCfgCopy.StackConfig = stackCfg
	appCfgCopy.RunnerConfig = runnerCfg

	return &stacks.TemplateInput{
		Install: install,
		CloudFormationStackVersion: &app.InstallStackVersion{
			PhoneHomeID:  "ph_acme_01",
			PhoneHomeURL: "https://example.com/phone-home",
		},
		InstallState: &state.State{
			ID:      install.ID,
			Install: &state.InstallState{Populated: true, ID: install.ID},
		},
		AppCfg:   &appCfgCopy,
		Runner:   &app.Runner{ID: install.RunnerID, OrgID: install.OrgID},
		Settings: &app.RunnerGroupSettings{},
		APIToken: "test-token",

		RunnerInitScriptURL:   appCfg.RunnerConfig.InitScriptURL,
		PhonehomeScript:       "print('phone home')",
		PhoneHomeSecretARN:    phoneHomeSecretARN,
		PhoneHomeSecretRegion: phoneHomeSecretRegion,
	}
}

// --- CloudFormation intrinsic resolver (test-only) and per-install fixtures
// used by the name-equivalence tests below. These mirror the fixtures
// internal/pkg/stacks/cloudformation uses to exercise roles, permissions,
// break glass and secrets (see aws_eks_template_test.go and
// resource_role_test.go).

// minimalRunnerASGTemplateYAML is a v0.4.0+ runner nested template: it never
// declares RunnerApiToken, matching every app this plan's shared template
// applies to. It declares RunnerAmiId and RunnerAmiAutoUpdate so the
// RunnerImageID/RunnerImageAutoUpdate lifting tests have somewhere to land.
const minimalRunnerASGTemplateYAML = `
AWSTemplateFormatVersion: '2010-09-09'
Description: Runner ASG template
Parameters:
  SubnetId:
    Type: AWS::EC2::Subnet::Id
  RunnerEgressGroupId:
    Type: AWS::EC2::SecurityGroup::Id
  InstallId:
    Type: String
  RunnerId:
    Type: String
  RunnerApiUrl:
    Type: String
    Default: https://runner.nuon.co
  RunnerInitScriptUrl:
    Type: String
    Default: https://example.com/init.sh
  RunnerAmiId:
    Type: String
    Default: ami-acme-default
  RunnerAmiAutoUpdate:
    Type: String
    Default: "true"
Resources:
  RunnerAutoScalingGroup:
    Type: AWS::AutoScaling::AutoScalingGroup
    Properties:
      MaxSize: "1"
      MinSize: "1"
`

// minimalRunnerASGTemplatePreV040YAML declares RunnerApiToken, matching a
// runner nested template older than v0.4.0.
const minimalRunnerASGTemplatePreV040YAML = `
AWSTemplateFormatVersion: '2010-09-09'
Description: Runner ASG template (pre-v0.4.0)
Parameters:
  RunnerApiToken:
    Type: String
    NoEcho: true
Resources:
  RunnerAutoScalingGroup:
    Type: AWS::AutoScaling::AutoScalingGroup
    Properties:
      MaxSize: "1"
      MinSize: "1"
`

// minimalVPCTemplateYAML declares VpcCidr, a non-Nuon parameter with a
// default, so the lifted-parameter tests have a nested parameter unrelated to
// AWSNestedStackParameters/RunnerImageID to assert on.
const minimalVPCTemplateYAML = `
AWSTemplateFormatVersion: '2010-09-09'
Parameters:
  NuonInstallID:
    Type: String
  NuonOrgID:
    Type: String
  NuonAppID:
    Type: String
  VpcCidr:
    Type: String
    Default: 10.128.0.0/16
Resources:
  VPC:
    Type: AWS::EC2::VPC
    Properties:
      CidrBlock: !Ref VpcCidr
`

// awsFixtureAppConfig returns an AppConfig exercising roles (standard,
// break-glass and custom), permissions, a named policy and secrets, serving
// its nested templates from an httptest server so both the per-install and
// (once implemented) shared renderers can fetch them.
func awsFixtureAppConfig(serverURL string) *app.AppConfig {
	appCfg := minimalAWSAppConfig()
	appCfg.StackConfig.VPCNestedTemplateURL = serverURL + "/vpc.yaml"
	appCfg.StackConfig.RunnerNestedTemplateURL = serverURL + "/runner.yaml"

	appCfg.PermissionsConfig.Roles = []app.AppAWSIAMRoleConfig{
		{
			CloudPlatform:                "aws",
			Type:                         app.AWSIAMRoleTypeRunnerProvision,
			Name:                         "inl_acme_01-provision",
			CloudFormationStackName:      "ProvisionRole",
			CloudFormationStackParamName: "ProvisionRoleEnabled",
			Policies: []app.AppAWSIAMPolicyConfig{
				{Name: "provision-policy", CloudFormationStackName: "ProvisionPolicy", Contents: []byte(`{"Statement":[{"Effect":"Allow","Action":"ec2:*","Resource":"*"}]}`)},
			},
		},
	}
	appCfg.BreakGlassConfig.Roles = []app.AppAWSIAMRoleConfig{
		{
			CloudPlatform:                "aws",
			Type:                         app.AWSIAMRoleTypeBreakGlass,
			Name:                         "inl_acme_01-breakglass",
			CloudFormationStackName:      "BreakGlassRole",
			CloudFormationStackParamName: "BreakGlassRoleEnabled",
			Policies: []app.AppAWSIAMPolicyConfig{
				{Name: "breakglass-policy", CloudFormationStackName: "BreakGlassPolicy", Contents: []byte(`{"Statement":[{"Effect":"Allow","Action":"iam:*","Resource":"*"}]}`)},
			},
		},
	}
	appCfg.SecretsConfig.Secrets = []app.AppSecretConfig{
		{Name: "db_password", AutoGenerate: true, CloudFormationStackName: "DbPasswordSecret", CloudFormationParamName: "DbPasswordParam"},
		{Name: "api_key", Required: true, Description: "external api key", CloudFormationStackName: "ApiKeySecret", CloudFormationParamName: "ApiKeyParam"},
	}
	return appCfg
}

// awsNestedTemplateServer serves the minimal VPC and runner templates above on
// localhost. Pass nestedStacksLocalFetchClient to both renders to reach it.
func awsNestedTemplateServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/yaml")
		switch r.URL.Path {
		case "/vpc.yaml":
			_, _ = w.Write([]byte(minimalVPCTemplateYAML))
		case "/runner.yaml":
			_, _ = w.Write([]byte(minimalRunnerASGTemplateYAML))
		case "/runner-pre-v0.4.0.yaml":
			_, _ = w.Write([]byte(minimalRunnerASGTemplatePreV040YAML))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// awsManyParametersVPCTemplateServer serves a VPC template declaring 200
// non-Nuon parameters, so the shared renderer's total parameter count (Nuon
// parameters plus every lifted nested parameter) exceeds CloudFormation's
// 200-parameter limit.
func awsManyParametersVPCTemplateServer(t *testing.T) *httptest.Server {
	t.Helper()
	yaml := "AWSTemplateFormatVersion: '2010-09-09'\nParameters:\n  NuonInstallID:\n    Type: String\n  NuonOrgID:\n    Type: String\n  NuonAppID:\n    Type: String\n"
	for i := 0; i < 200; i++ {
		yaml += fmt.Sprintf("  ExtraParam%d:\n    Type: String\n    Default: val%d\n", i, i)
	}
	yaml += "Resources:\n  VPC:\n    Type: AWS::EC2::VPC\n    Properties: {}\n"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/yaml")
		switch r.URL.Path {
		case "/vpc.yaml":
			_, _ = w.Write([]byte(yaml))
		case "/runner.yaml":
			_, _ = w.Write([]byte(minimalRunnerASGTemplateYAML))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// renderPerInstallAWSTemplate renders the CloudFormation template exactly the
// way an install without a shared template renders and uploads today, and returns it as a
// generic JSON structure so it can be compared against the shared template's
// resolved JSON without depending on goformation's typed resources.
func renderPerInstallAWSTemplate(t *testing.T, inp *stacks.TemplateInput, fetchClient *http.Client) map[string]any {
	t.Helper()

	tpl := cloudformation.NewTemplates(cloudformation.Params{Cfg: &internal.Config{}}).WithTemplateFetchClient(fetchClient)

	tmpl, _, err := tpl.Template(inp)
	require.NoError(t, err, "per-install AWS render must succeed for the name-equivalence comparison to be meaningful")

	// The same steps RenderAWSStackTemplate takes before uploading: tmpl.JSON()
	// decodes goformation's base64-encoded intrinsics, json.Marshal does not.
	cloudformation.ExtractAndStripCustomStacksInputParameters(tmpl)
	raw, err := tmpl.JSON()
	require.NoError(t, err)

	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

// --- CloudFormation intrinsic resolver (test-only) ---
//
// resolveCFNValue walks a generic JSON structure (as produced by
// json.Unmarshal into `any`) and substitutes the two intrinsics that
// determine CloudFormation physical resource names: {"Ref": "Param"} and
// Fn::Sub, in both its plain-string ("${Param}-suffix") and two-element list
// forms. Any other intrinsic, or a Ref/Sub naming something not in params, is
// left exactly as found: this resolver only needs to be correct for names.
var cfnSubVarRe = regexp.MustCompile(`\$\{([A-Za-z0-9_]+)\}`)

func resolveCFNValue(v any, params map[string]string) any {
	switch val := v.(type) {
	case map[string]any:
		if len(val) == 1 {
			if ref, ok := val["Ref"].(string); ok {
				if resolved, ok := params[ref]; ok {
					return resolved
				}
				return val
			}
			if sub, ok := val["Fn::Sub"]; ok {
				return resolveCFNSub(sub, params)
			}
		}
		resolved := make(map[string]any, len(val))
		for k, nested := range val {
			resolved[k] = resolveCFNValue(nested, params)
		}
		return resolved
	case []any:
		resolved := make([]any, len(val))
		for i, nested := range val {
			resolved[i] = resolveCFNValue(nested, params)
		}
		return resolved
	default:
		return v
	}
}

// resolveCFNSub resolves an Fn::Sub payload: either the plain string form
// ("${Param}-suffix") or the two-element list form ["${Var}-suffix", {"Var":
// <expr>}]. Vars from the list's second element take precedence over params,
// matching CloudFormation's own scoping rules.
func resolveCFNSub(sub any, params map[string]string) any {
	switch s := sub.(type) {
	case string:
		return resolveCFNSubString(s, params)
	case []any:
		if len(s) != 2 {
			return sub
		}
		pattern, ok := s[0].(string)
		if !ok {
			return sub
		}
		varsMap, ok := s[1].(map[string]any)
		if !ok {
			return resolveCFNSubString(pattern, params)
		}
		merged := make(map[string]string, len(params)+len(varsMap))
		for k, v := range params {
			merged[k] = v
		}
		for name, expr := range varsMap {
			resolvedExpr := resolveCFNValue(expr, params)
			if str, ok := resolvedExpr.(string); ok {
				merged[name] = str
			}
		}
		return resolveCFNSubString(pattern, merged)
	default:
		return sub
	}
}

func resolveCFNSubString(pattern string, params map[string]string) string {
	return cfnSubVarRe.ReplaceAllStringFunc(pattern, func(match string) string {
		name := cfnSubVarRe.FindStringSubmatch(match)[1]
		if resolved, ok := params[name]; ok {
			return resolved
		}
		return match
	})
}

// --- AWS resource-name extraction ---

// awsNameFieldsByType names, for each resource type that produces a physical
// name per the plan's guard list, the Properties field(s) that carry it.
var awsNameFieldsByType = map[string][]string{
	"AWS::IAM::Role":              {"RoleName"},
	"AWS::IAM::Policy":            {"PolicyName"},
	"AWS::IAM::ManagedPolicy":     {"ManagedPolicyName"},
	"AWS::Logs::LogGroup":         {"LogGroupName"},
	"AWS::SecretsManager::Secret": {"Name"},
	"AWS::Lambda::Function":       {"FunctionName"},
}

// extractAWSResourceNames walks a CloudFormation template's Resources map
// (already unmarshaled into a generic structure) and returns, for every
// resource whose type has a known name field, a map from logical ID to field
// name to the field's resolved value. params substitutes Ref/Fn::Sub before
// comparison; pass an empty map for an already-literal per-install template.
func extractAWSResourceNames(tmpl map[string]any, params map[string]string) (logicalIDs []string, names map[string]map[string]string) {
	names = map[string]map[string]string{}
	resources, _ := tmpl["Resources"].(map[string]any)
	for logicalID, raw := range resources {
		logicalIDs = append(logicalIDs, logicalID)
		res, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		typ, _ := res["Type"].(string)
		fields, known := awsNameFieldsByType[typ]
		if !known {
			continue
		}
		props, _ := res["Properties"].(map[string]any)
		for _, field := range fields {
			val, ok := props[field]
			if !ok {
				continue
			}
			resolved := resolveCFNValue(val, params)
			resolvedStr, ok := resolved.(string)
			if !ok {
				continue
			}
			if names[logicalID] == nil {
				names[logicalID] = map[string]string{}
			}
			names[logicalID][field] = resolvedStr
		}
	}
	sort.Strings(logicalIDs)
	return logicalIDs, names
}

// assertAWSResourceNamesMatch asserts that perInstall and shared (both the
// output of extractAWSResourceNames) declare the same logical IDs, and that
// every physical name field on a resource present in both is identical. On
// mismatch the failure message lists every differing logical ID and field so
// a resource-replacement regression is diagnosable from the test output
// alone.
func assertAWSResourceNamesMatch(t *testing.T, perInstallIDs []string, perInstallNames map[string]map[string]string, sharedIDs []string, sharedNames map[string]map[string]string) {
	t.Helper()

	assert.ElementsMatch(t, perInstallIDs, sharedIDs, "shared template must declare the same resource logical IDs as the per-install template")

	var mismatches []string
	for logicalID, perInstallFields := range perInstallNames {
		sharedFields, ok := sharedNames[logicalID]
		if !ok {
			mismatches = append(mismatches, logicalID+": missing from shared template")
			continue
		}
		for field, wantVal := range perInstallFields {
			gotVal := sharedFields[field]
			if gotVal != wantVal {
				mismatches = append(mismatches, fmtMismatch(logicalID, field, wantVal, gotVal))
			}
		}
	}
	sort.Strings(mismatches)
	assert.Empty(t, mismatches, "resource name mismatches between per-install and resolved shared template (would replace existing resources on migration)")
}

func fmtMismatch(logicalID, field, want, got string) string {
	return logicalID + "." + field + ": per-install=" + want + " shared=" + got
}

// --- AWS::CloudFormation::Stack Parameters extraction ---

// extractNestedStackParameters walks a CloudFormation template's Resources
// map and returns, for every AWS::CloudFormation::Stack resource, its
// logical ID mapped to its resolved Parameters map. Used to compare every
// nested stack's resolved parameters between the per-install and shared
// renders, not only their physical names.
func extractNestedStackParameters(tmpl map[string]any, params map[string]string) map[string]map[string]string {
	out := map[string]map[string]string{}
	resources, _ := tmpl["Resources"].(map[string]any)
	for logicalID, raw := range resources {
		res, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		typ, _ := res["Type"].(string)
		if typ != "AWS::CloudFormation::Stack" {
			continue
		}
		props, _ := res["Properties"].(map[string]any)
		nestedParams, _ := props["Parameters"].(map[string]any)
		resolved := map[string]string{}
		for k, v := range nestedParams {
			r := resolveCFNValue(v, params)
			if str, ok := r.(string); ok {
				resolved[k] = str
				continue
			}
			// Intrinsics that stay unresolved (GetAtt, account Refs) compare as
			// canonical JSON; json.Marshal sorts map keys.
			encoded, err := json.Marshal(r)
			if err != nil {
				encoded = []byte(fmt.Sprintf("%v", r))
			}
			resolved[k] = string(encoded)
		}
		out[logicalID] = resolved
	}
	return out
}

// templateParameterDefaults returns the declared default of every parameter in
// a rendered template, so Refs to them resolve the way CloudFormation resolves
// them when the stack is created without overriding those parameters.
func templateParameterDefaults(tmpl map[string]any) map[string]string {
	defaults := map[string]string{}
	parameters, _ := tmpl["Parameters"].(map[string]any)
	for name, raw := range parameters {
		param, _ := raw.(map[string]any)
		if def, ok := param["Default"]; ok {
			defaults[name] = fmt.Sprintf("%v", def)
		}
	}
	return defaults
}

// applyParameterDefaults returns a copy of values with every declared
// parameter that has a default and no explicit value set to that default, so
// resolveCFNValue can substitute Refs the install never overrode.
func applyParameterDefaults(template *app.AppStackTemplate, values map[string]string) map[string]string {
	resolved := make(map[string]string, len(template.Parameters))
	for k, v := range values {
		resolved[k] = v
	}
	for _, p := range template.Parameters {
		if _, ok := resolved[p.Name]; !ok && p.HasDefault {
			resolved[p.Name] = p.Default
		}
	}
	return resolved
}

// assertNestedStackParametersMatch compares the effective value CloudFormation
// gives every nested stack parameter. A parameter the per-install render leaves
// unset gets the nested template's default, so the shared template may pass it
// explicitly as long as it resolves to the lifted parameter's default.
func assertNestedStackParametersMatch(t *testing.T, template *app.AppStackTemplate, perInstall, shared map[string]map[string]string) {
	t.Helper()

	perInstallIDs := make([]string, 0, len(perInstall))
	for id := range perInstall {
		perInstallIDs = append(perInstallIDs, id)
	}
	sharedIDs := make([]string, 0, len(shared))
	for id := range shared {
		sharedIDs = append(sharedIDs, id)
	}
	assert.ElementsMatch(t, perInstallIDs, sharedIDs, "shared template must declare the same nested stacks as the per-install template")

	nestedDefaults := map[string]map[string]string{}
	for _, p := range template.Parameters {
		if p.NestedStack == "" || !p.HasDefault {
			continue
		}
		if nestedDefaults[p.NestedStack] == nil {
			nestedDefaults[p.NestedStack] = map[string]string{}
		}
		nestedDefaults[p.NestedStack][p.NestedParameter] = p.Default
	}

	var mismatches []string
	for id, wantParams := range perInstall {
		gotParams, ok := shared[id]
		if !assert.True(t, ok, "nested stack %q missing from shared template", id) {
			continue
		}
		for name, want := range wantParams {
			if got, ok := gotParams[name]; !ok || got != want {
				mismatches = append(mismatches, fmt.Sprintf("%s.%s: per-install=%q shared=%q", id, name, want, got))
			}
		}
		for name, got := range gotParams {
			if _, ok := wantParams[name]; ok {
				continue
			}
			def, hasDefault := nestedDefaults[id][name]
			if !hasDefault || got != def {
				mismatches = append(mismatches, fmt.Sprintf("%s.%s: per-install leaves it at the nested default, shared=%q default=%q (declared default: %t)", id, name, got, def, hasDefault))
			}
		}
	}
	sort.Strings(mismatches)
	assert.Empty(t, mismatches, "nested stack parameters must resolve to the same effective values as the per-install render")
}

// --- Resolver helper tests ---
//
// These exercise resolveCFNValue directly, independent
// of RenderAppStackTemplate/InstallParameterValues, so the resolver's own
// correctness is verified even while those stubs make the tests above fail
// before reaching the comparison code. Pure helper tests: pass today.

func TestResolveCFNValue_HelperTests(t *testing.T) {
	params := map[string]string{"InstallID": "inl123", "OrgID": "org123"}

	t.Run("Ref resolves to the parameter value", func(t *testing.T) {
		got := resolveCFNValue(map[string]any{"Ref": "InstallID"}, params)
		assert.Equal(t, "inl123", got)
	})

	t.Run("Ref to an unknown parameter is left unresolved", func(t *testing.T) {
		got := resolveCFNValue(map[string]any{"Ref": "Unknown"}, params)
		assert.Equal(t, map[string]any{"Ref": "Unknown"}, got)
	})

	t.Run("Fn::Sub plain string form substitutes every variable", func(t *testing.T) {
		got := resolveCFNValue(map[string]any{"Fn::Sub": "${InstallID}-provision"}, params)
		assert.Equal(t, "inl123-provision", got)
	})

	t.Run("Fn::Sub plain string form leaves an unknown variable untouched", func(t *testing.T) {
		got := resolveCFNValue(map[string]any{"Fn::Sub": "${Missing}-provision"}, params)
		assert.Equal(t, "${Missing}-provision", got)
	})

	t.Run("Fn::Sub two-element list form resolves its own vars over params", func(t *testing.T) {
		got := resolveCFNValue(map[string]any{
			"Fn::Sub": []any{
				"${RoleName}-policy",
				map[string]any{"RoleName": map[string]any{"Ref": "InstallID"}},
			},
		}, params)
		assert.Equal(t, "inl123-policy", got)
	})

	t.Run("nested maps and slices are walked", func(t *testing.T) {
		got := resolveCFNValue(map[string]any{
			"Properties": map[string]any{
				"RoleName": map[string]any{"Fn::Sub": "${InstallID}-${OrgID}"},
				"Tags":     []any{map[string]any{"Ref": "OrgID"}},
			},
		}, params)
		want := map[string]any{
			"Properties": map[string]any{
				"RoleName": "inl123-org123",
				"Tags":     []any{"org123"},
			},
		}
		assert.Equal(t, want, got)
	})

	t.Run("scalars are returned unchanged", func(t *testing.T) {
		assert.Equal(t, "literal", resolveCFNValue("literal", params))
		assert.Equal(t, float64(3), resolveCFNValue(float64(3), params))
	})
}

// applyParameterDefaults is a pure helper too: verify it directly. Pure
// helper test: passes today.
func TestApplyParameterDefaults_HelperTest(t *testing.T) {
	template := &app.AppStackTemplate{
		Parameters: []app.AppStackTemplateParameter{
			{Name: "VPCVpcCidr", Default: "10.128.0.0/16", HasDefault: true},
			{Name: "InstallID"},
		},
	}
	got := applyParameterDefaults(template, map[string]string{"InstallID": "inl_acme_01"})
	assert.Equal(t, map[string]string{"InstallID": "inl_acme_01", "VPCVpcCidr": "10.128.0.0/16"}, got)

	// An explicit override always wins over the default.
	got = applyParameterDefaults(template, map[string]string{"InstallID": "inl_acme_01", "VPCVpcCidr": "10.0.0.0/8"})
	assert.Equal(t, "10.0.0.0/8", got["VPCVpcCidr"])
}

// Render an AWS app config in parametrized mode: the template declares the
// fixed set of parameters the plan names, and contains none of the fixture
// install's literal IDs or URLs -- those only exist per-install, never baked
// into the shared template.
func TestRenderAppStackTemplate_AWSDeclaresTheFixedParameterSetAndNoInstallLiterals(t *testing.T) {
	input := &Input{
		AppConfig:           minimalAWSAppConfig(),
		AppBranchRunID:      "abr_acme_01",
		TemplateFetchClient: nestedStacksLocalFetchClient(),
		Platform:            app.CloudPlatformAWS,
		PhoneHomeAuthActive: true,
	}

	result, err := RenderAppStackTemplate(input)
	require.NoError(t, err)
	require.Empty(t, result.SkipReason)

	wantNames := map[string]bool{
		"InstallID": true, "OrgID": true, "AppID": true, "RunnerID": true,
		"PhoneHomeID": true, "PhoneHomeURL": true, "PhoneHomeSecretARN": true,
		"PhoneHomeSecretRegion": true,
	}
	got := map[string]bool{}
	for _, p := range result.Parameters {
		got[p.Name] = true
	}
	for name := range wantNames {
		assert.True(t, got[name], "expected template to declare parameter %q", name)
	}

	body := string(result.Contents)
	for _, literal := range []string{"inl_acme_01", "run_acme_01"} {
		assert.NotContains(t, body, literal, "shared template must not bake in an install-specific literal")
	}
}

// Substituting a fixture install's InstallParameterValues into the AWS
// template must produce logical IDs and physical names (IAM roles, log
// groups, secrets) identical to the per-install render for that install.
// Today this fails on RenderAppStackTemplate's not-implemented error, before
// any of the comparison logic below runs; that logic documents exactly what
// an implementer's render and resolver must satisfy.
func TestInstallParameterValues_AWSSubstitutionMatchesPerInstallNames(t *testing.T) {
	server := awsNestedTemplateServer(t)
	fetchClient := nestedStacksLocalFetchClient()

	appCfg := awsFixtureAppConfig(server.URL)
	install := fixtureInstall(app.CloudPlatformAWS)

	renderInput := &Input{AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true}

	result, err := RenderAppStackTemplate(renderInput)
	require.NoError(t, err, "RenderAppStackTemplate is not implemented yet (see shared.go); this is the expected failure today")

	template := fixtureTemplate(app.CloudPlatformAWS, result.Parameters)
	inp := fixtureTemplateInput(appCfg, install, "", "")

	values, err := InstallParameterValues(inp, template)
	require.NoError(t, err)
	assert.Equal(t, install.ID, values["InstallID"])

	// The real comparison: resolve the shared template's intrinsics with this
	// install's values (plus defaults for anything omitted), render the same
	// install/app config the per-install way with the SAME TemplateInput, and
	// assert they agree on every logical ID and name field the plan lists as
	// the guard against CloudFormation replacing existing resources.
	var sharedJSON map[string]any
	require.NoError(t, json.Unmarshal(result.Contents, &sharedJSON))

	perInstallJSON := renderPerInstallAWSTemplate(t, inp, fetchClient)

	resolvedValues := applyParameterDefaults(template, values)

	perInstallIDs, perInstallNames := extractAWSResourceNames(perInstallJSON, nil)
	sharedIDs, sharedNames := extractAWSResourceNames(sharedJSON, resolvedValues)

	assertAWSResourceNamesMatch(t, perInstallIDs, perInstallNames, sharedIDs, sharedNames)

	perInstallStackParams := extractNestedStackParameters(perInstallJSON, templateParameterDefaults(perInstallJSON))
	sharedStackParams := extractNestedStackParameters(sharedJSON, resolvedValues)
	assertNestedStackParametersMatch(t, template, perInstallStackParams, sharedStackParams)
}

// RunnerApiToken is never allowed in the shared template: search the rendered
// output and confirm it is absent regardless of parameter substitution.
func TestRenderAppStackTemplate_NeverContainsTheRunnerAPIToken(t *testing.T) {
	result, err := RenderAppStackTemplate(&Input{
		AppConfig: minimalAWSAppConfig(), AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	assert.NotContains(t, string(result.Contents), "RunnerApiToken")
}

// A runner nested template that declares a RunnerApiToken parameter (predating
// v0.4.0) must skip rendering, naming the version requirement. Served from a
// local httptest server rather than assumed from a URL suffix, so the
// renderer must actually fetch and inspect it.
func TestRenderAppStackTemplate_RunnerNestedTemplateWithRunnerApiTokenSkips(t *testing.T) {
	server := awsNestedTemplateServer(t)
	appCfg := minimalAWSAppConfig()
	appCfg.StackConfig.VPCNestedTemplateURL = server.URL + "/vpc.yaml"
	appCfg.StackConfig.RunnerNestedTemplateURL = server.URL + "/runner-pre-v0.4.0.yaml"

	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	require.Empty(t, result.Contents)
	assert.Contains(t, result.SkipReason, "v0.4.0")
}

// An IAM policy that references an install input which !Sub can express
// becomes a template parameter, not a skip.
func TestRenderAppStackTemplate_SubExpressibleInstallInputBecomesAParameter(t *testing.T) {
	appCfg := minimalAWSAppConfig()
	appCfg.InputConfig.AppInputs = []app.AppInput{
		{Name: "database_name", Source: app.AppInputSourceCustomer, Type: app.AppInputTypeString},
	}
	appCfg.PermissionsConfig.Roles = []app.AppAWSIAMRoleConfig{
		{
			CloudPlatform: "aws",
			Type:          app.AWSIAMRoleTypeRunnerProvision,
			Name:          "provision",
			Policies: []app.AppAWSIAMPolicyConfig{
				{Name: "rds-access", Contents: []byte(`{"Statement":[{"Action":"rds:CreateDBInstance","Resource":"arn:aws:rds:*:*:db:{{ .install_input_database_name }}"}]}`)},
			},
		},
	}

	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	require.Empty(t, result.SkipReason)

	found := false
	for _, p := range result.Parameters {
		if p.Name == "DatabaseName" || p.Source == app.AppStackTemplateParameterSourceInstall {
			found = true
		}
	}
	assert.True(t, found, "the install input must surface as a declared template parameter")
}

// An IAM policy that scopes a resource to the install ID becomes an InstallId
// reference, not a skip.
func TestRenderAppStackTemplate_IAMPolicyReferencingInstallIDBecomesAParameter(t *testing.T) {
	appCfg := minimalAWSAppConfig()
	appCfg.PermissionsConfig.Roles = []app.AppAWSIAMRoleConfig{
		{
			CloudPlatform: "aws",
			Type:          app.AWSIAMRoleTypeRunnerProvision,
			Name:          "provision",
			Policies: []app.AppAWSIAMPolicyConfig{
				{Name: "install-bucket", Contents: []byte(`{"Statement":[{"Action":"s3:GetObject","Resource":"arn:aws:s3:::acme-{{ .nuon.install.id }}/*"}]}`)},
			},
		},
	}

	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	require.Empty(t, result.SkipReason)
	assert.NotContains(t, string(result.Contents), sentinelInstallID)
}

// An IAM policy that cannot be parametrized (no !Sub expression exists for it)
// must skip, naming the config field.
func TestRenderAppStackTemplate_UnparametrizableIAMPolicySkipsWithFieldName(t *testing.T) {
	appCfg := minimalAWSAppConfig()
	appCfg.PermissionsConfig.Roles = []app.AppAWSIAMRoleConfig{
		{
			CloudPlatform: "aws",
			Type:          app.AWSIAMRoleTypeRunnerProvision,
			Name:          "provision",
			Policies: []app.AppAWSIAMPolicyConfig{
				// A policy document templated with a Go template function CloudFormation's
				// intrinsic functions cannot express.
				{Name: "unparametrizable", Contents: []byte(`{"Statement":[{"Action":"s3:GetObject","Resource":"arn:aws:s3:::{{ len .InstallState.Foo }}"}]}`)},
			},
		},
	}

	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	require.Empty(t, result.Contents)
	assert.Contains(t, result.SkipReason, "permissions", "skip reason should name the field that could not be parametrized")
}

// Phone-home auth inactive for the platform means the runner has no way to
// fetch its token, so the render must skip rather than ever carry the token.
func TestRenderAppStackTemplate_PhoneHomeAuthInactiveSkips(t *testing.T) {
	result, err := RenderAppStackTemplate(&Input{
		AppConfig: minimalAWSAppConfig(), AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS,
		PhoneHomeAuthActive: false,
	})
	require.NoError(t, err)
	require.Empty(t, result.Contents)
	assert.Contains(t, result.SkipReason, "phone-home", "skip reason should say phone-home auth is required")
}

// Every parameter a VPC, runner or custom nested template declares must be
// lifted to a top-level parameter named <NestedStackLogicalID><Parameter>
// (e.g. VPCVpcCidr), with Source nested_stack, Default/HasDefault set to what
// the per-install render would pass, and NestedStack/NestedParameter
// identifying where it feeds, while the nested stack resource itself passes
// {"Ref": "<lifted name>"} through.
func TestRenderAppStackTemplate_LiftsNestedStackParametersToTopLevel(t *testing.T) {
	server := awsNestedTemplateServer(t)
	appCfg := minimalAWSAppConfig()
	appCfg.StackConfig.VPCNestedTemplateURL = server.URL + "/vpc.yaml"
	appCfg.StackConfig.RunnerNestedTemplateURL = server.URL + "/runner.yaml"

	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	require.Empty(t, result.SkipReason)

	var lifted *app.AppStackTemplateParameter
	for i := range result.Parameters {
		if result.Parameters[i].Name == "VPCVpcCidr" {
			lifted = &result.Parameters[i]
		}
	}
	require.NotNil(t, lifted, "VPC nested template's VpcCidr parameter must be lifted as VPCVpcCidr")
	assert.Equal(t, app.AppStackTemplateParameterSourceNestedStack, lifted.Source)
	assert.True(t, lifted.HasDefault)
	assert.Equal(t, "10.128.0.0/16", lifted.Default)
	assert.Equal(t, "VPC", lifted.NestedStack)
	assert.Equal(t, "VpcCidr", lifted.NestedParameter)

	var tmplJSON map[string]any
	require.NoError(t, json.Unmarshal(result.Contents, &tmplJSON))
	resources, _ := tmplJSON["Resources"].(map[string]any)
	vpcStack, ok := resources["VPC"].(map[string]any)
	require.True(t, ok, "template must declare a VPC nested stack resource")
	props, _ := vpcStack["Properties"].(map[string]any)
	params, _ := props["Parameters"].(map[string]any)
	assert.Equal(t, map[string]any{"Ref": "VPCVpcCidr"}, params["VpcCidr"], "nested stack must pass the lifted parameter through with Ref")
}

// An install with AWSNestedStackParameters overrides keeps the shared template
// unchanged; InstallParameterValues carries the rendered override value under
// the lifted parameter name, and after resolving the shared template with
// values (plus defaults for anything omitted) every AWS::CloudFormation::Stack
// resource's Parameters equal the per-install render for the same install.
func TestInstallParameterValues_AWSNestedStackParametersOverrideMatchesPerInstall(t *testing.T) {
	server := awsNestedTemplateServer(t)
	fetchClient := nestedStacksLocalFetchClient()

	appCfg := minimalAWSAppConfig()
	appCfg.StackConfig.VPCNestedTemplateURL = server.URL + "/vpc.yaml"
	appCfg.StackConfig.RunnerNestedTemplateURL = server.URL + "/runner.yaml"

	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err, "RenderAppStackTemplate is not implemented yet")
	template := fixtureTemplate(app.CloudPlatformAWS, result.Parameters)

	install := fixtureInstall(app.CloudPlatformAWS)
	// The override is templated the way a per-install path renders it,
	// referencing install state.
	// Nested stack parameter overrides require an AWS cloud connection.
	connectionID := "cc_acme_01"
	install.CloudConnectionID = &connectionID
	install.InstallConfig = &app.InstallConfig{
		AWSNestedStackParameters: map[string]config.CloudFormationStack{
			"VPC": {Parameters: map[string]string{"VpcCidr": "10.{{ .nuon.install.id | len }}.0.0/16"}},
		},
	}

	inp := fixtureTemplateInput(appCfg, install, "", "")

	values, err := InstallParameterValues(inp, template)
	require.NoError(t, err)
	require.Contains(t, values, "VPCVpcCidr")

	var sharedJSON map[string]any
	require.NoError(t, json.Unmarshal(result.Contents, &sharedJSON))
	perInstallJSON := renderPerInstallAWSTemplate(t, inp, fetchClient)

	resolvedValues := applyParameterDefaults(template, values)

	perInstallStackParams := extractNestedStackParameters(perInstallJSON, templateParameterDefaults(perInstallJSON))
	sharedStackParams := extractNestedStackParameters(sharedJSON, resolvedValues)
	assertNestedStackParametersMatch(t, template, perInstallStackParams, sharedStackParams)
}

// An install with a RunnerImageID override keeps the shared template
// unchanged; the runner nested stack's RunnerAmiId resolves to the override
// image, matching the per-install render.
func TestInstallParameterValues_RunnerImageIDOverrideMatchesPerInstall(t *testing.T) {
	server := awsNestedTemplateServer(t)
	fetchClient := nestedStacksLocalFetchClient()

	appCfg := minimalAWSAppConfig()
	appCfg.StackConfig.VPCNestedTemplateURL = server.URL + "/vpc.yaml"
	appCfg.StackConfig.RunnerNestedTemplateURL = server.URL + "/runner.yaml"

	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	template := fixtureTemplate(app.CloudPlatformAWS, result.Parameters)

	image := "ami-ghcr-acme-v9"
	install := fixtureInstall(app.CloudPlatformAWS)
	install.InstallConfig = &app.InstallConfig{RunnerImageID: &image}

	inp := fixtureTemplateInput(appCfg, install, "", "")

	values, err := InstallParameterValues(inp, template)
	require.NoError(t, err)
	assert.Equal(t, image, values["RunnerAutoScalingGroupRunnerAmiId"])

	var sharedJSON map[string]any
	require.NoError(t, json.Unmarshal(result.Contents, &sharedJSON))
	perInstallJSON := renderPerInstallAWSTemplate(t, inp, fetchClient)

	resolvedValues := applyParameterDefaults(template, values)

	perInstallStackParams := extractNestedStackParameters(perInstallJSON, templateParameterDefaults(perInstallJSON))
	sharedStackParams := extractNestedStackParameters(sharedJSON, resolvedValues)
	assertNestedStackParametersMatch(t, template, perInstallStackParams, sharedStackParams)
}

// An install overriding a nested stack parameter the template does not
// declare is an error from InstallParameterValues.
func TestInstallParameterValues_UndeclaredNestedParameterOverrideErrors(t *testing.T) {
	appCfg := minimalAWSAppConfig()
	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	template := fixtureTemplate(app.CloudPlatformAWS, result.Parameters)

	install := fixtureInstall(app.CloudPlatformAWS)
	// Nested stack parameter overrides require an AWS cloud connection.
	connectionID := "cc_acme_01"
	install.CloudConnectionID = &connectionID
	install.InstallConfig = &app.InstallConfig{
		AWSNestedStackParameters: map[string]config.CloudFormationStack{
			"VPC": {Parameters: map[string]string{"NotAVPCParameter": "anything"}},
		},
	}

	inp := fixtureTemplateInput(appCfg, install, "", "")
	_, err = InstallParameterValues(inp, template)
	assert.Error(t, err, "overriding a nested parameter the shared template does not declare must be an error")
}

// An install without overrides omits every parameter with a default from
// InstallParameterValues, and still includes InstallID and the other
// always-present values.
func TestInstallParameterValues_InstallWithoutOverridesOmitsDefaultedParameters(t *testing.T) {
	server := awsNestedTemplateServer(t)
	appCfg := minimalAWSAppConfig()
	appCfg.StackConfig.VPCNestedTemplateURL = server.URL + "/vpc.yaml"
	appCfg.StackConfig.RunnerNestedTemplateURL = server.URL + "/runner.yaml"

	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	template := fixtureTemplate(app.CloudPlatformAWS, result.Parameters)

	install := fixtureInstall(app.CloudPlatformAWS)
	inp := fixtureTemplateInput(appCfg, install, "", "")

	values, err := InstallParameterValues(inp, template)
	require.NoError(t, err)

	assert.Equal(t, install.ID, values["InstallID"])
	for _, p := range template.Parameters {
		if p.HasDefault {
			_, present := values[p.Name]
			assert.False(t, present, "parameter %q has a default and the install does not override it, so it must be omitted", p.Name)
		}
	}
}

// An unreachable nested template URL fails the render, the same way it fails
// a per-install render -- not a skip, and not a success.
func TestRenderAppStackTemplate_UnreachableNestedTemplateURLErrors(t *testing.T) {
	appCfg := minimalAWSAppConfig()
	appCfg.StackConfig.VPCNestedTemplateURL = "http://127.0.0.1:1/does-not-exist.yaml"

	_, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	assert.Error(t, err, "an unreachable nested template URL must fail the render with an error, not a skip reason")
}

// More than 200 total parameters (the CloudFormation limit) is a skip reason
// naming 200, not an error.
func TestRenderAppStackTemplate_MoreThan200ParametersSkipsWithTheLimit(t *testing.T) {
	server := awsManyParametersVPCTemplateServer(t)
	appCfg := minimalAWSAppConfig()
	appCfg.StackConfig.VPCNestedTemplateURL = server.URL + "/vpc.yaml"
	appCfg.StackConfig.RunnerNestedTemplateURL = server.URL + "/runner.yaml"

	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	require.Empty(t, result.Contents)
	assert.Contains(t, result.SkipReason, "200")
}

// Rendering the same app config twice must be byte-identical, checksum
// included.
func TestRenderAppStackTemplate_IsDeterministic(t *testing.T) {
	appCfg := minimalAWSAppConfig()
	render := func() *Result {
		result, err := RenderAppStackTemplate(&Input{
			AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
		})
		require.NoError(t, err)
		return result
	}

	first := render()
	for range 5 {
		second := render()
		assert.Equal(t, first.Contents, second.Contents)
		assert.Equal(t, first.Checksum, second.Checksum)
	}
}

// AWS golden file: output matches the checked-in golden template. No golden
// file exists yet for the parametrized output. This asserts against
// testdata/aws_app_stack_template.golden.json, and supports UPDATE_GOLDEN=1
// the same way the per-install renderers' golden tests do, so an implementer
// can generate the file once the renderer is real. Until then this fails on
// require.NoError against the stub, not on a missing golden file. No golden
// file is committed on this branch (none existed to begin with).
func TestRenderAppStackTemplate_MatchesGoldenFiles(t *testing.T) {
	for _, tc := range []struct {
		name     string
		platform app.CloudPlatform
		appCfg   func() *app.AppConfig
		golden   string
	}{
		{"aws", app.CloudPlatformAWS, minimalAWSAppConfig, "testdata/aws_app_stack_template.golden.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := RenderAppStackTemplate(&Input{
				AppConfig: tc.appCfg(), AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: tc.platform, PhoneHomeAuthActive: true,
			})
			require.NoError(t, err)

			got := result.Contents
			if os.Getenv("UPDATE_GOLDEN") != "" {
				require.NoError(t, os.WriteFile(tc.golden, got, 0o644))
				t.Logf("updated %s", tc.golden)
				return
			}
			want, err := os.ReadFile(tc.golden)
			require.NoError(t, err, "golden file missing; run with UPDATE_GOLDEN=1 once the renderer is implemented")
			assert.Equal(t, string(want), string(got))
		})
	}
}

// Shared stack templates are AWS only. Azure and GCP app configs are not an
// error: the render returns no template and a skip reason naming the
// platform, so the build step succeeds and those installs keep rendering
// per-install.
func TestRenderAppStackTemplate_NonAWSPlatformsSkip(t *testing.T) {
	for _, platform := range []app.CloudPlatform{app.CloudPlatformAzure, app.CloudPlatformGCP} {
		t.Run(string(platform), func(t *testing.T) {
			appCfg := &app.AppConfig{ID: "cfg_acme_" + string(platform), AppID: "app_acme", OrgID: "org_acme"}

			result, err := RenderAppStackTemplate(&Input{
				AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: platform, PhoneHomeAuthActive: true,
			})
			require.NoError(t, err)
			assert.Equal(t, platform, result.Platform)
			assert.Empty(t, result.Contents)
			assert.Empty(t, result.TerraformContents)
			assert.Empty(t, result.Parameters)
			assert.Contains(t, result.SkipReason, string(platform))
		})
	}
}

func TestNestedStacksLocalFetchClient_HelperTest(t *testing.T) {
	client := nestedStacksLocalFetchClient()

	t.Run("example.com fixture paths are served from this file", func(t *testing.T) {
		resp, err := client.Get("https://example.com/acme/vpc.yaml")
		require.NoError(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, minimalVPCTemplateYAML, string(body))
	})

	t.Run("unknown example.com paths are not found", func(t *testing.T) {
		resp, err := client.Get("https://example.com/acme/missing.yaml")
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	})

	t.Run("other hosts reach local httptest servers", func(t *testing.T) {
		server := awsNestedTemplateServer(t)
		resp, err := client.Get(server.URL + "/runner.yaml")
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
}

// The shared template is uploaded as is, so it must be valid CloudFormation:
// no goformation intrinsic may survive as a base64-encoded string.
func TestRenderAppStackTemplate_ContentsHaveNoEncodedIntrinsics(t *testing.T) {
	server := awsNestedTemplateServer(t)
	result, err := RenderAppStackTemplate(&Input{
		AppConfig: awsFixtureAppConfig(server.URL), AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	require.Empty(t, result.SkipReason)

	var contents any
	require.NoError(t, json.Unmarshal(result.Contents, &contents))
	assert.Empty(t, encodedIntrinsics(contents), "shared template contains base64-encoded intrinsics")
}

// encodedIntrinsics returns every string in v that base64-decodes to a
// CloudFormation intrinsic function.
func encodedIntrinsics(v any) []string {
	var found []string
	switch val := v.(type) {
	case map[string]any:
		for _, vv := range val {
			found = append(found, encodedIntrinsics(vv)...)
		}
	case []any:
		for _, vv := range val {
			found = append(found, encodedIntrinsics(vv)...)
		}
	case string:
		decoded, err := base64.StdEncoding.DecodeString(val)
		if err == nil && (strings.Contains(string(decoded), `"Ref"`) || strings.Contains(string(decoded), `"Fn::`)) {
			found = append(found, string(decoded))
		}
	}
	sort.Strings(found)
	return found
}

func TestEncodedIntrinsics_HelperTest(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte(`{ "Ref": "AWS::AccountId" }`))
	assert.Equal(t, []string{`{ "Ref": "AWS::AccountId" }`}, encodedIntrinsics(map[string]any{"a": []any{encoded, "plain"}}))
	assert.Empty(t, encodedIntrinsics(map[string]any{"Ref": "InstallID", "b": "abcd"}))
}

// Root stack parameter overrides (InstallConfig.AWSStackParameters) are passed
// as stack parameter values on the per-install path, so on the shared path they
// are install values, validated and rendered the same way.
func TestInstallParameterValues_RootStackParameterOverrides(t *testing.T) {
	server := awsNestedTemplateServer(t)
	appCfg := minimalAWSAppConfig()
	appCfg.StackConfig.VPCNestedTemplateURL = server.URL + "/vpc.yaml"
	appCfg.StackConfig.RunnerNestedTemplateURL = server.URL + "/runner.yaml"

	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", TemplateFetchClient: nestedStacksLocalFetchClient(), Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	template := fixtureTemplate(app.CloudPlatformAWS, result.Parameters)

	connectionID := "cc_acme_01"

	t.Run("a declared root parameter override is a rendered value", func(t *testing.T) {
		install := fixtureInstall(app.CloudPlatformAWS)
		install.CloudConnectionID = &connectionID
		install.InstallConfig = &app.InstallConfig{
			AWSStackParameters: map[string]string{"RunnerInstanceType": "m7i.{{ .nuon.install.id | len }}xlarge"},
		}

		values, err := InstallParameterValues(fixtureTemplateInput(appCfg, install, "", ""), template)
		require.NoError(t, err)
		assert.Equal(t, "m7i.11xlarge", values["RunnerInstanceType"])
	})

	t.Run("an undeclared root parameter override is an error", func(t *testing.T) {
		install := fixtureInstall(app.CloudPlatformAWS)
		install.CloudConnectionID = &connectionID
		install.InstallConfig = &app.InstallConfig{
			AWSStackParameters: map[string]string{"NotARootParameter": "anything"},
		}

		_, err := InstallParameterValues(fixtureTemplateInput(appCfg, install, "", ""), template)
		assert.Error(t, err)
	})

	t.Run("a root parameter override without a cloud connection is an error", func(t *testing.T) {
		install := fixtureInstall(app.CloudPlatformAWS)
		install.InstallConfig = &app.InstallConfig{
			AWSStackParameters: map[string]string{"RunnerInstanceType": "m7i.large"},
		}

		_, err := InstallParameterValues(fixtureTemplateInput(appCfg, install, "", ""), template)
		assert.Error(t, err)
	})
}
