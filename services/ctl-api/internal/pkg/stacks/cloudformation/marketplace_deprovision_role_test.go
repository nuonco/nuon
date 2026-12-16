package cloudformation

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
)

const (
	deprovisionParam     = "EnableRunnerDeprovision"
	deprovisionRoleLogID = "RunnerDeprovision"
)

func deprovisionRoleInput(marketplace bool, enabledInStack *bool) *stacks.TemplateInput {
	deprovision := app.AppAWSIAMRoleConfig{
		Type:                         app.AWSIAMRoleTypeRunnerDeprovision,
		Name:                         marketplaceInstallIDSentinelForTest + "-deprovision",
		Description:                  "Deprovision role",
		CloudFormationStackName:      deprovisionRoleLogID,
		CloudFormationStackParamName: deprovisionParam,
	}
	if enabledInStack != nil {
		deprovision.EnabledInStack.Valid = true
		deprovision.EnabledInStack.Bool = *enabledInStack
	}
	provision := app.AppAWSIAMRoleConfig{
		Type:                         app.AWSIAMRoleTypeRunnerProvision,
		Name:                         marketplaceInstallIDSentinelForTest + "-provision",
		CloudFormationStackName:      "RunnerProvision",
		CloudFormationStackParamName: "EnableRunnerProvision",
	}

	inp := &stacks.TemplateInput{
		Install:            &app.Install{ID: marketplaceInstallIDSentinelForTest},
		AppCfg:             &app.AppConfig{},
		Runner:             &app.Runner{ID: "run123"},
		Settings:           &app.RunnerGroupSettings{},
		MarketplaceCompile: marketplace,
	}
	inp.AppCfg.PermissionsConfig.Roles = []app.AppAWSIAMRoleConfig{provision, deprovision}
	return inp
}

const marketplaceInstallIDSentinelForTest = "mpinstall0000000000000000a"

func TestGetRolesParameters_DeprovisionRoleRequiredInMarketplace(t *testing.T) {
	tpl := &Templates{cfg: &internal.Config{}}
	disabled := false

	t.Run("marketplace pins the parameter to true", func(t *testing.T) {
		for name, enabledInStack := range map[string]*bool{"unset": nil, "disabled in config": &disabled} {
			t.Run(name, func(t *testing.T) {
				params := tpl.getRolesParameters(deprovisionRoleInput(true, enabledInStack))

				p := params[deprovisionParam]
				assert.Equal(t, "true", p.Default)
				assert.Equal(t, []any{"true"}, p.AllowedValues)
			})
		}
	})

	t.Run("marketplace leaves the other roles toggleable", func(t *testing.T) {
		params := tpl.getRolesParameters(deprovisionRoleInput(true, nil))

		assert.Equal(t, []any{"true", "false"}, params["EnableRunnerProvision"].AllowedValues)
	})

	t.Run("regular stacks keep the toggle", func(t *testing.T) {
		params := tpl.getRolesParameters(deprovisionRoleInput(false, nil))
		assert.Equal(t, true, params[deprovisionParam].Default)
		assert.Equal(t, []any{"true", "false"}, params[deprovisionParam].AllowedValues)

		params = tpl.getRolesParameters(deprovisionRoleInput(false, &disabled))
		assert.Equal(t, false, params[deprovisionParam].Default)
		assert.Equal(t, []any{"true", "false"}, params[deprovisionParam].AllowedValues)
	})
}

func compileDeprovisionStack(t *testing.T, marketplace bool, enabledInStack *bool) map[string]any {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/yaml")
		_, _ = w.Write([]byte(mockVPCTemplateYAML))
	}))
	t.Cleanup(server.Close)

	inp := deprovisionRoleInput(marketplace, enabledInStack)
	inp.CloudFormationStackVersion = &app.InstallStackVersion{
		PhoneHomeURL: "https://api.example.com/v1/installs/" + marketplaceInstallIDSentinelForTest + "/phone-home/phm0000000000000000000000a",
	}
	inp.AppCfg.StackConfig = app.AppStackConfig{
		VPCNestedTemplateURL:    server.URL + "/vpc.yaml",
		RunnerNestedTemplateURL: server.URL + "/runner.yaml",
	}
	inp.PhonehomeScript = "print('phone home')"

	tmpl, err := (&Templates{cfg: &internal.Config{}}).getAWSTemplate(inp)
	require.NoError(t, err)
	raw, err := tmpl.JSON()
	require.NoError(t, err)

	if marketplace {
		raw, err = ToMarketplaceTemplate(raw, []MarketplaceIdentity{
			{Sentinel: marketplaceInstallIDSentinelForTest, SecretKey: "install_id"},
		}, nil)
		require.NoError(t, err)
	}

	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))
	return doc
}

func TestMarketplaceTemplate_DeprovisionRoleCannotBeDisabled(t *testing.T) {
	disabled := false
	doc := compileDeprovisionStack(t, true, &disabled)

	param := doc["Parameters"].(map[string]any)[deprovisionParam].(map[string]any)
	assert.Equal(t, "true", param["Default"])
	assert.Equal(t, []any{"true"}, param["AllowedValues"])

	cond := doc["Conditions"].(map[string]any)[deprovisionParam]
	assert.Equal(t, map[string]any{"Fn::Equals": []any{map[string]any{"Ref": deprovisionParam}, "true"}}, cond)

	resources := doc["Resources"].(map[string]any)
	role, ok := resources[deprovisionRoleLogID].(map[string]any)
	require.True(t, ok, "deprovision role resource must be in the template")
	assert.Equal(t, "AWS::IAM::Role", role["Type"])
	assert.Equal(t, deprovisionParam, role["Condition"])

	phoneHome := resources["PhoneHomeProps"].(map[string]any)["Properties"].(map[string]any)
	assert.Equal(t,
		map[string]any{"Fn::If": []any{deprovisionParam, map[string]any{"Fn::GetAtt": []any{deprovisionRoleLogID, "Arn"}}, ""}},
		phoneHome["deprovision_iam_role_arn"],
	)

}

func TestMarketplaceTemplate_DeprovisionCustomResourceWaitsOnTheRole(t *testing.T) {
	doc := compileDeprovisionStack(t, true, nil)
	resources := doc["Resources"].(map[string]any)

	deprovision := resources[deprovisionID].(map[string]any)
	assert.Equal(t, "Custom::Deprovision", deprovision["Type"])

	props := deprovision["Properties"].(map[string]any)
	outlives, _ := json.Marshal(props["Outlives"])
	assert.Contains(t, string(outlives), deprovisionRoleLogID)
}

func TestRegularTemplate_DeprovisionRoleKeepsToggle(t *testing.T) {
	disabled := false
	doc := compileDeprovisionStack(t, false, &disabled)

	param := doc["Parameters"].(map[string]any)[deprovisionParam].(map[string]any)
	assert.Equal(t, false, param["Default"])
	assert.Equal(t, []any{"true", "false"}, param["AllowedValues"])
	assert.NotContains(t, doc["Resources"], deprovisionID)
}

func TestDeprovisionCodeReportsFailuresToCloudFormation(t *testing.T) {
	assert.Contains(t, deprovisionCode, `cfnresponse.FAILED`)
	assert.Contains(t, deprovisionCode, `Nuon deprovision request failed: %s`)
	assert.Less(t, len(deprovisionCode), lambdaInlineCodeLimit)
}

func TestAddDeprovisionWiring(t *testing.T) {
	resources := map[string]any{
		"PhoneHomeFunction": phoneHomeFixture(marketplaceInstallIDSentinelForTest),
		"Bucket":            map[string]any{"Type": "AWS::S3::Bucket"},
		"Role":              map[string]any{"Type": "AWS::IAM::Role", "Condition": deprovisionParam},
	}
	require.NoError(t, addDeprovision(resources))
	deprovisionFirst(resources)

	deprovision := resources[deprovisionID].(map[string]any)
	assert.Contains(t, deprovision["DependsOn"], "Bucket")
	assert.NotContains(t, deprovision["DependsOn"], "Role", "a conditional resource cannot be named in DependsOn")
	assert.Equal(t,
		[]any{map[string]any{"Fn::If": []any{deprovisionParam, map[string]any{"Ref": "Role"}, map[string]any{"Ref": "AWS::NoValue"}}}},
		deprovision["Properties"].(map[string]any)["Outlives"],
	)

	fn := resources[deprovisionFunctionID].(map[string]any)["Properties"].(map[string]any)
	vars := fn["Environment"].(map[string]any)["Variables"].(map[string]any)
	assert.Equal(t,
		"https://api.example.com/v1/installs/"+marketplaceInstallIDSentinelForTest+"/phone-home/phm0000000000000000000000a/deprovision",
		vars["NUON_DEPROVISION_URL"],
	)

	assert.Error(t, addDeprovision(resources), "a second call must not overwrite the resources")
}
