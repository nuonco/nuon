package shared

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks/cloudformation"
)

// nestedStacksLocalFetchClient returns an http.Client that is allowed to fetch
// nested stack templates from localhost, matching
// cloudformation.TestMain's override of the package-level fetch client for its
// own httptest servers.
func nestedStacksLocalFetchClient() *http.Client {
	return stacks.NewLocalTemplateFetchClient()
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
	}
}

func fixtureInstall(platform app.CloudPlatform) *app.Install {
	install := &app.Install{
		ID:          "inl_acme_01",
		AppID:       "app_acme",
		OrgID:       "org_acme",
		AppConfigID: "cfg_acme_aws",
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

// --- Per-install fixtures used by the name-equivalence tests below ---
//
// These mirror the fixtures internal/pkg/stacks/cloudformation uses to
// exercise roles, permissions, break glass and secrets (see
// aws_eks_template_test.go and resource_role_test.go).

// minimalRunnerASGTemplateYAML is a v0.4.0+ runner nested template: it never
// declares RunnerApiToken, matching every app this plan's shared template
// applies to.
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
Resources:
  RunnerAutoScalingGroup:
    Type: AWS::AutoScaling::AutoScalingGroup
    Properties:
      MaxSize: "1"
      MinSize: "1"
`

const minimalVPCTemplateYAML = `
AWSTemplateFormatVersion: '2010-09-09'
Parameters:
  NuonInstallID:
    Type: String
  NuonOrgID:
    Type: String
  NuonAppID:
    Type: String
  VpcCIDR:
    Type: String
    Default: 10.128.0.0/16
Resources:
  VPC:
    Type: AWS::EC2::VPC
    Properties:
      CidrBlock: !Ref VpcCIDR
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
// localhost. Callers must override the CloudFormation package's fetch client
// (and, once the shared renderer fetches nested templates too, this package's)
// with stacks.NewLocalTemplateFetchClient, mirroring cloudformation.TestMain.
func awsNestedTemplateServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/yaml")
		switch r.URL.Path {
		case "/vpc.yaml":
			_, _ = w.Write([]byte(minimalVPCTemplateYAML))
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
// way an install without a shared template renders today, and returns it as a
// generic JSON structure so it can be compared against the shared template's
// resolved JSON without depending on goformation's typed resources.
func renderPerInstallAWSTemplate(t *testing.T, appCfg *app.AppConfig, install *app.Install, fetchClient *http.Client) map[string]any {
	t.Helper()

	tpl := cloudformation.NewTemplates(cloudformation.Params{Cfg: &internal.Config{}}).WithTemplateFetchClient(fetchClient)
	inp := &stacks.TemplateInput{
		Install:                    install,
		CloudFormationStackVersion: &app.InstallStackVersion{PhoneHomeURL: "https://example.com/phone-home"},
		AppCfg:                     appCfg,
		Runner:                     &app.Runner{ID: "run_acme_01", OrgID: install.OrgID},
		Settings:                   &app.RunnerGroupSettings{},
		APIToken:                   "test-token",
		RunnerInitScriptURL:        "https://example.com/init.sh",
		PhonehomeScript:            "print('phone home')",
	}

	tmpl, _, err := tpl.Template(inp)
	require.NoError(t, err, "per-install AWS render must succeed for the name-equivalence comparison to be meaningful")

	raw, err := json.Marshal(tmpl)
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

// --- Resolver helper tests ---
//
// These exercise resolveCFNValue directly, independent
// of RenderAppStackTemplate/InstallParameterValues, so the resolver's own
// correctness is verified even while those stubs make the tests above fail
// before reaching the comparison code.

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

// Render an AWS app config in parametrized mode: the template declares the
// fixed set of parameters the plan names, and contains none of the fixture
// install's literal IDs or URLs -- those only exist per-install, never baked
// into the shared template.
func TestRenderAppStackTemplate_AWSDeclaresTheFixedParameterSetAndNoInstallLiterals(t *testing.T) {
	input := &Input{
		AppConfig:           minimalAWSAppConfig(),
		AppBranchRunID:      "abr_acme_01",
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
	for _, literal := range []string{"inl_acme_01", "example.com/acme/vpc.yaml", "example.com/acme/runner.yaml"} {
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

	renderInput := &Input{AppConfig: appCfg, AppBranchRunID: "abr_acme_01", Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true}

	result, err := RenderAppStackTemplate(renderInput)
	require.NoError(t, err, "RenderAppStackTemplate is not implemented yet (see shared.go); this is the expected failure today")

	template := fixtureTemplate(app.CloudPlatformAWS, result.Parameters)

	values, err := InstallParameterValues(install, template)
	require.NoError(t, err)
	require.Len(t, values, len(template.Parameters), "InstallParameterValues must cover every declared parameter")
	assert.Equal(t, install.ID, values["InstallID"])

	// The real comparison: resolve the shared template's intrinsics with this
	// install's values, render the same install/app config the per-install
	// way, and assert they agree on every logical ID and name field the plan
	// lists as the guard against CloudFormation replacing existing resources.
	var sharedJSON map[string]any
	require.NoError(t, json.Unmarshal(result.Contents, &sharedJSON))

	perInstallJSON := renderPerInstallAWSTemplate(t, appCfg, install, fetchClient)

	perInstallIDs, perInstallNames := extractAWSResourceNames(perInstallJSON, nil)
	sharedIDs, sharedNames := extractAWSResourceNames(sharedJSON, values)

	assertAWSResourceNamesMatch(t, perInstallIDs, perInstallNames, sharedIDs, sharedNames)
}

// RunnerApiToken is never allowed in the shared template: search the rendered
// output and confirm it is absent regardless of parameter substitution.
func TestRenderAppStackTemplate_NeverContainsTheRunnerAPIToken(t *testing.T) {
	result, err := RenderAppStackTemplate(&Input{
		AppConfig: minimalAWSAppConfig(), AppBranchRunID: "abr_acme_01", Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	assert.NotContains(t, string(result.Contents), "RunnerApiToken")
}

// A runner nested template that declares a RunnerApiToken parameter (predating
// v0.4.0) must skip rendering, naming the version requirement.
func TestRenderAppStackTemplate_RunnerNestedTemplateWithRunnerApiTokenSkips(t *testing.T) {
	appCfg := minimalAWSAppConfig()
	appCfg.StackConfig.RunnerNestedTemplateURL = "https://example.com/acme/runner-pre-v0.4.0.yaml"

	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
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
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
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
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	require.Empty(t, result.Contents)
	assert.Contains(t, result.SkipReason, "permissions", "skip reason should name the field that could not be parametrized")
}

// Phone-home auth inactive for the platform means the runner has no way to
// fetch its token, so the render must skip rather than ever carry the token.
func TestRenderAppStackTemplate_PhoneHomeAuthInactiveSkips(t *testing.T) {
	result, err := RenderAppStackTemplate(&Input{
		AppConfig: minimalAWSAppConfig(), AppBranchRunID: "abr_acme_01", Platform: app.CloudPlatformAWS,
		PhoneHomeAuthActive: false,
	})
	require.NoError(t, err)
	require.Empty(t, result.Contents)
	assert.Contains(t, result.SkipReason, "phone-home", "skip reason should say phone-home auth is required")
}

// An install with AWSNestedStackParameters overrides keeps the shared template
// unchanged; InstallParameterValues carries the override values instead.
func TestInstallParameterValues_AWSNestedStackParametersOverrideSurfacesAsAValue(t *testing.T) {
	appCfg := minimalAWSAppConfig()
	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)

	install := fixtureInstall(app.CloudPlatformAWS)
	install.InstallConfig = &app.InstallConfig{
		AWSNestedStackParameters: map[string]config.CloudFormationStack{
			"VPC": {Parameters: map[string]string{"CidrBlock": "10.100.0.0/16"}},
		},
	}
	template := fixtureTemplate(app.CloudPlatformAWS, result.Parameters)

	values, err := InstallParameterValues(install, template)
	require.NoError(t, err)
	assert.Equal(t, "10.100.0.0/16", values["CidrBlock"])
}

// An install with a RunnerImageID override keeps the shared template
// unchanged; the resolved parameter value is the override image.
func TestInstallParameterValues_RunnerImageIDOverrideIsTheResolvedValue(t *testing.T) {
	appCfg := minimalAWSAppConfig()
	result, err := RenderAppStackTemplate(&Input{
		AppConfig: appCfg, AppBranchRunID: "abr_acme_01", Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)

	image := "ghcr.io/acme/runner:v9"
	install := fixtureInstall(app.CloudPlatformAWS)
	install.InstallConfig = &app.InstallConfig{RunnerImageID: &image}
	template := fixtureTemplate(app.CloudPlatformAWS, result.Parameters)

	values, err := InstallParameterValues(install, template)
	require.NoError(t, err)
	assert.Equal(t, image, values["RunnerImageID"])
}

// Rendering the same app config twice must be byte-identical, checksum
// included.
func TestRenderAppStackTemplate_IsDeterministic(t *testing.T) {
	appCfg := minimalAWSAppConfig()
	render := func() *Result {
		result, err := RenderAppStackTemplate(&Input{
			AppConfig: appCfg, AppBranchRunID: "abr_acme_01", Platform: app.CloudPlatformAWS, PhoneHomeAuthActive: true,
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
// require.NoError against the stub, not on a missing golden file.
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
				AppConfig: tc.appCfg(), AppBranchRunID: "abr_acme_01", Platform: tc.platform, PhoneHomeAuthActive: true,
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
				AppConfig: appCfg, AppBranchRunID: "abr_acme_01", Platform: platform, PhoneHomeAuthActive: true,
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
