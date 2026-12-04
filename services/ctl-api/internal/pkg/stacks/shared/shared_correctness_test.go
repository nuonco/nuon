package shared

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func richAWSFixtureAppConfig(serverURL string) *app.AppConfig {
	appCfg := awsFixtureAppConfig(serverURL)
	appCfg.PermissionsConfig.CustomRoles = []app.AppAWSIAMRoleConfig{
		{
			CloudPlatform:                "aws",
			Type:                         app.AWSIAMRoleTypeCustom,
			Name:                         "custom-eks",
			CloudFormationStackName:      "CustomCustomEks",
			CloudFormationStackParamName: "EnableCustomCustomEks",
			EKSAccess: &app.AppAWSIAMRoleEKSAccess{
				ClusterName:      "acme-eks-cluster",
				KubernetesGroups: []string{"system:masters"},
				Policies: []app.AppAWSIAMRoleEKSAccessPolicy{
					{
						PolicyARN:   "arn:aws:eks::aws:cluster-access-policy/AmazonEKSClusterAdminPolicy",
						AccessScope: "cluster",
					},
				},
			},
			Policies: []app.AppAWSIAMPolicyConfig{
				{
					Name:                    "custom-eks-policy",
					CloudFormationStackName: "CustomEksPolicy",
					Contents:                []byte(`{"Statement":[{"Effect":"Allow","Action":"eks:DescribeCluster","Resource":"*"}]}`),
				},
			},
		},
	}
	return appCfg
}

var subVarRefRe = regexp.MustCompile(`\$\{([^!}][^}]*)\}`)

func TestSharedTemplateIsValidCloudFormation(t *testing.T) {
	server := awsNestedTemplateServer(t)
	appCfg := richAWSFixtureAppConfig(server.URL)

	result, err := RenderAppStackTemplate(&Input{
		AppConfig:           appCfg,
		AppBranchRunID:      "abr_acme_01",
		TemplateFetchClient: nestedStacksLocalFetchClient(),
		Platform:            app.CloudPlatformAWS,
		PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	require.Empty(t, result.SkipReason)

	var tmpl map[string]any
	require.NoError(t, json.Unmarshal(result.Contents, &tmpl))

	params, _ := tmpl["Parameters"].(map[string]any)
	resources, _ := tmpl["Resources"].(map[string]any)

	declared := map[string]bool{}
	for k := range params {
		declared[k] = true
	}
	for k := range resources {
		declared[k] = true
	}

	isKnownSymbol := func(name string, localVars map[string]bool) bool {
		if strings.HasPrefix(name, "AWS::") {
			return true
		}
		if localVars[name] || declared[name] {
			return true
		}
		// Fn::Sub supports ${Resource.Attribute} shorthand.
		if base, _, hasDot := strings.Cut(name, "."); hasDot {
			return declared[base]
		}
		return false
	}

	checkSubPattern := func(path, pattern string, localVars map[string]bool) {
		for _, m := range subVarRefRe.FindAllStringSubmatch(pattern, -1) {
			refName := m[1]
			assert.True(t, isKnownSymbol(refName, localVars), "%s: Fn::Sub variable ${%s} does not name a declared Parameter, Resource, AWS:: pseudo-parameter, or local var", path, refName)
		}
	}

	var walk func(path string, v any, localVars map[string]bool)
	walk = func(path string, v any, localVars map[string]bool) {
		switch val := v.(type) {
		case string:
			assert.NotContains(t, val, "nuon-shared-tpl-sentinel", "%s: string value must not contain sentinel", path)
		case []any:
			for i, elem := range val {
				walk(path+"[]", elem, localVars)
				_ = i
			}
		case map[string]any:
			if ref, hasRef := val["Ref"]; hasRef && len(val) == 1 {
				refStr, ok := ref.(string)
				require.True(t, ok, "%s: Ref target must be a string, got %T", path, ref)
				assert.True(t, isKnownSymbol(refStr, localVars), "%s: Ref %q does not name a declared Parameter, Resource, or AWS:: pseudo-parameter", path, refStr)
				return
			}
			if sub, hasSub := val["Fn::Sub"]; hasSub && len(val) == 1 {
				switch s := sub.(type) {
				case string:
					checkSubPattern(path+".Fn::Sub", s, localVars)
					assert.NotContains(t, s, "nuon-shared-tpl-sentinel", "%s: Fn::Sub string must not contain sentinel", path)
				case []any:
					require.Len(t, s, 2, "%s: list-form Fn::Sub must have exactly 2 elements", path)
					pattern, ok := s[0].(string)
					require.True(t, ok, "%s: first element of list-form Fn::Sub must be a plain string, got %T", path, s[0])
					varsMap, ok := s[1].(map[string]any)
					require.True(t, ok, "%s: second element of list-form Fn::Sub must be a map, got %T", path, s[1])

					nestedLocals := make(map[string]bool, len(localVars)+len(varsMap))
					for k, v := range localVars {
						nestedLocals[k] = v
					}
					for k, expr := range varsMap {
						nestedLocals[k] = true
						walk(path+".Fn::Sub[1]."+k, expr, localVars)
					}
					checkSubPattern(path+".Fn::Sub[0]", pattern, nestedLocals)
					assert.NotContains(t, pattern, "nuon-shared-tpl-sentinel", "%s: Fn::Sub[0] string must not contain sentinel", path)
				default:
					t.Errorf("%s: Fn::Sub must be a string or 2-element slice, got %T", path, sub)
				}
				return
			}
			for k, vv := range val {
				walk(path+"."+k, vv, localVars)
			}
		}
	}

	walk("root", tmpl, map[string]bool{})

	// Assert no resource tag has an empty Value.
	for logicalID, raw := range resources {
		res, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		props, _ := res["Properties"].(map[string]any)
		tags, ok := props["Tags"].([]any)
		if !ok {
			continue
		}
		for i, rawTag := range tags {
			tag, ok := rawTag.(map[string]any)
			if !ok {
				continue
			}
			val, hasVal := tag["Value"]
			assert.True(t, hasVal, "resource %s tag[%d] (%v) missing Value", logicalID, i, tag["Key"])
			if str, ok := val.(string); ok {
				assert.NotEmpty(t, str, "resource %s tag[%d] (%v) must not have an empty Value", logicalID, i, tag["Key"])
			}
		}
	}

	// Assert phone-home Lambda has NUON_INSTALL_ID set to {"Ref": "InstallID"}.
	phoneHome, ok := resources["RunnerPhoneHome"].(map[string]any)
	require.True(t, ok, "template must declare RunnerPhoneHome Lambda resource")
	phProps, _ := phoneHome["Properties"].(map[string]any)
	phEnv, _ := phProps["Environment"].(map[string]any)
	phVars, _ := phEnv["Variables"].(map[string]any)
	assert.Equal(t, map[string]any{"Ref": "InstallID"}, phVars["NUON_INSTALL_ID"], "RunnerPhoneHome must set NUON_INSTALL_ID to {\"Ref\": \"InstallID\"}")
}

func normalizeMapKeys(v any, oldSub, newSub string) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, vv := range val {
			nk := strings.ReplaceAll(k, oldSub, newSub)
			out[nk] = normalizeMapKeys(vv, oldSub, newSub)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, vv := range val {
			out[i] = normalizeMapKeys(vv, oldSub, newSub)
		}
		return out
	default:
		return v
	}
}

func TestSharedTemplateMatchesPerInstallRender(t *testing.T) {
	server := awsNestedTemplateServer(t)
	fetchClient := nestedStacksLocalFetchClient()

	cases := []struct {
		name   string
		appCfg func() *app.AppConfig
	}{
		{
			name:   "minimalAWSAppConfig",
			appCfg: minimalAWSAppConfig,
		},
		{
			name:   "awsFixtureAppConfig",
			appCfg: func() *app.AppConfig { return awsFixtureAppConfig(server.URL) },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			appCfg := tc.appCfg()
			appCfg.RunnerConfig.ImageID = "ami-acme-default"
			appCfg.RunnerConfig.ImageAutoUpdate = true
			install := fixtureInstall(app.CloudPlatformAWS)

			result, err := RenderAppStackTemplate(&Input{
				AppConfig:           appCfg,
				AppBranchRunID:      "abr_acme_01",
				TemplateFetchClient: fetchClient,
				Platform:            app.CloudPlatformAWS,
				PhoneHomeAuthActive: true,
			})
			require.NoError(t, err)
			require.Empty(t, result.SkipReason)

			template := fixtureTemplate(app.CloudPlatformAWS, result.Parameters)
			inp := fixtureTemplateInput(appCfg, install, "arn:aws:secretsmanager:us-east-1:123456789012:secret:nuon-ph-acme", "us-east-1")
			inp.BundleCompile = true
			inp.Settings = &app.RunnerGroupSettings{RunnerAPIURL: "https://runner.example.com"}

			values, err := InstallParameterValues(inp, template)
			require.NoError(t, err)

			var sharedJSON map[string]any
			require.NoError(t, json.Unmarshal(result.Contents, &sharedJSON))

			perInstallJSON := renderPerInstallAWSTemplate(t, inp, fetchClient)

			resolvedValues := applyParameterDefaults(template, values)
			resolvedShared := resolveCFNValue(sharedJSON["Resources"], resolvedValues)
			resolvedShared = normalizeMapKeys(resolvedShared, sentinelInstallID, install.ID)

			resolvedPerInstall := resolveCFNValue(perInstallJSON["Resources"], templateParameterDefaults(perInstallJSON))

			assert.Equal(t, resolvedPerInstall, resolvedShared)
		})
	}
}

func TestSubstituteSentinels_EscapesLiteralDollarBrace(t *testing.T) {
	subs := identitySubs()
	got := substituteSentinels("echo ${FOO} "+sentinelInstallID, subs)
	assert.Equal(t, map[string]any{"Fn::Sub": "echo ${!FOO} ${InstallID}"}, got)
}

func TestSubstituteSentinels_InsideExistingSub(t *testing.T) {
	subs := identitySubs()

	t.Run("string-form Fn::Sub", func(t *testing.T) {
		input := map[string]any{
			"Fn::Sub": "arn:${AWS::Partition}:secretsmanager:${AWS::Region}:${AWS::AccountId}:secret:nuon/" + sentinelInstallID + "/telemetry-*",
		}
		want := map[string]any{
			"Fn::Sub": "arn:${AWS::Partition}:secretsmanager:${AWS::Region}:${AWS::AccountId}:secret:nuon/${InstallID}/telemetry-*",
		}
		assert.Equal(t, want, substituteSentinels(input, subs))
	})

	t.Run("list-form Fn::Sub", func(t *testing.T) {
		input := map[string]any{
			"Fn::Sub": []any{
				sentinelInstallID + "-${RoleName}",
				map[string]any{"RoleName": map[string]any{"Ref": "CustomRole"}},
			},
		}
		want := map[string]any{
			"Fn::Sub": []any{
				"${InstallID}-${RoleName}",
				map[string]any{"RoleName": map[string]any{"Ref": "CustomRole"}},
			},
		}
		assert.Equal(t, want, substituteSentinels(input, subs))
	})
}

func TestRenderAppStackTemplate_CustomPhoneHomeScriptURLSkips(t *testing.T) {
	appCfg := minimalAWSAppConfig()
	appCfg.RunnerConfig.PhoneHomeScriptURL = "https://example.com/custom-phonehome.py"

	result, err := RenderAppStackTemplate(&Input{
		AppConfig:           appCfg,
		AppBranchRunID:      "abr_acme_01",
		TemplateFetchClient: nestedStacksLocalFetchClient(),
		Platform:            app.CloudPlatformAWS,
		PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	assert.NotEmpty(t, result.SkipReason)
}

func TestValidateTemplateWithAWS(t *testing.T) {
	if os.Getenv("VALIDATE_CFN_WITH_AWS") == "" {
		t.Skip("set VALIDATE_CFN_WITH_AWS=1 to run")
	}

	server := awsNestedTemplateServer(t)
	appCfg := richAWSFixtureAppConfig(server.URL)

	result, err := RenderAppStackTemplate(&Input{
		AppConfig:           appCfg,
		AppBranchRunID:      "abr_acme_01",
		TemplateFetchClient: nestedStacksLocalFetchClient(),
		Platform:            app.CloudPlatformAWS,
		PhoneHomeAuthActive: true,
	})
	require.NoError(t, err)
	require.Empty(t, result.SkipReason)

	tmpFile := filepath.Join(t.TempDir(), "template.json")
	require.NoError(t, os.WriteFile(tmpFile, result.Contents, 0o600))

	cmd := exec.Command("aws", "cloudformation", "validate-template", "--template-body", "file://"+tmpFile)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "aws cloudformation validate-template failed: %s", string(out))
}
