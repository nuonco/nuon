package cloudformation

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/awslabs/goformation/v7/cloudformation"
	"github.com/awslabs/goformation/v7/cloudformation/iam"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
)

const secretsReadDoc = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"secretsmanager:GetSecretValue","Resource":"*"}]}`

func inlinePolicy(name, logicalID, contents string) app.AppAWSIAMPolicyConfig {
	return app.AppAWSIAMPolicyConfig{Name: name, CloudFormationStackName: logicalID, Contents: []byte(contents)}
}

func sharedPolicyInput(provisionDoc, maintenanceDoc string) *stacks.TemplateInput {
	provision := roleConfig("RunnerProvision", app.AWSIAMRoleTypeRunnerProvision)
	provision.Policies = []app.AppAWSIAMPolicyConfig{inlinePolicy("inl123-secrets-read", "Inl123SecretsRead", provisionDoc)}
	maintenance := roleConfig("RunnerMaintenance", app.AWSIAMRoleTypeRunnerMaintenance)
	maintenance.Policies = []app.AppAWSIAMPolicyConfig{
		inlinePolicy("inl123-secrets-read", "Inl123SecretsRead", maintenanceDoc),
		inlinePolicy("maintenance-only", "MaintenanceOnly", secretsReadDoc),
	}
	inp := &stacks.TemplateInput{
		Install:  &app.Install{ID: "inl123"},
		AppCfg:   &app.AppConfig{},
		Runner:   &app.Runner{ID: "run123"},
		Settings: &app.RunnerGroupSettings{},
	}
	inp.AppCfg.PermissionsConfig.Roles = []app.AppAWSIAMRoleConfig{provision, maintenance}
	return inp
}

func renderRoles(t *testing.T, tpl *Templates, inp *stacks.TemplateInput) map[string]any {
	t.Helper()
	tmpl := cloudformation.NewTemplate()
	for k, v := range tpl.getRolesResources(inp, tagBuilder{installID: "inl123"}) {
		tmpl.Resources[k] = v
	}
	for k, v := range tpl.getRoleConditions(inp) {
		tmpl.Conditions[k] = v
	}
	raw, err := tmpl.JSON()
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func TestSharedRolePolicyAttachesToEveryRole(t *testing.T) {
	tpl := &Templates{cfg: &internal.Config{}}
	inp := sharedPolicyInput(secretsReadDoc, secretsReadDoc)

	rsrcs := tpl.getRolesResources(inp, tagBuilder{installID: "inl123"})
	policy, ok := rsrcs["Inl123SecretsRead"].(*iam.Policy)
	require.True(t, ok)
	assert.Len(t, policy.Roles, 2)
	assert.Equal(t, "Inl123SecretsReadAnyRoleEnabled", policy.AWSCloudFormationCondition)
	assert.NotContains(t, rsrcs, "RunnerProvisionInl123SecretsRead")
	assert.NotContains(t, rsrcs, "RunnerMaintenanceInl123SecretsRead")

	only, ok := rsrcs["MaintenanceOnly"].(*iam.Policy)
	require.True(t, ok)
	assert.Equal(t, "RunnerMaintenanceEnabled", only.AWSCloudFormationCondition)
	assert.Len(t, only.Roles, 1)

	out := renderRoles(t, tpl, inp)
	cond := out["Conditions"].(map[string]any)["Inl123SecretsReadAnyRoleEnabled"]
	assert.Equal(t, map[string]any{"Fn::Or": []any{
		map[string]any{"Condition": "RunnerMaintenanceEnabled"},
		map[string]any{"Condition": "RunnerProvisionEnabled"},
	}}, cond)

	props := out["Resources"].(map[string]any)["Inl123SecretsRead"].(map[string]any)["Properties"].(map[string]any)
	assert.Equal(t, []any{
		map[string]any{"Fn::If": []any{"RunnerMaintenanceEnabled", map[string]any{"Ref": "RunnerMaintenance"}, map[string]any{"Ref": "AWS::NoValue"}}},
		map[string]any{"Fn::If": []any{"RunnerProvisionEnabled", map[string]any{"Ref": "RunnerProvision"}, map[string]any{"Ref": "AWS::NoValue"}}},
	}, props["Roles"])
	assert.Equal(t, map[string]any{"Fn::Sub": "inl123-secrets-read"}, props["PolicyName"])
}

func TestSharedRolePolicyIsDeterministic(t *testing.T) {
	tpl := &Templates{cfg: &internal.Config{}}
	inp := sharedPolicyInput(secretsReadDoc, secretsReadDoc)
	first := renderRoles(t, tpl, inp)

	reversed := sharedPolicyInput(secretsReadDoc, secretsReadDoc)
	slices.Reverse(reversed.AppCfg.PermissionsConfig.Roles)
	assert.Equal(t, first, renderRoles(t, tpl, reversed))
}

func TestSharedRolePolicyWithDifferentContentsSplitsPerRole(t *testing.T) {
	tpl := &Templates{cfg: &internal.Config{}}
	inp := sharedPolicyInput(secretsReadDoc, `{"Version":"2012-10-17","Statement":[]}`)

	rsrcs := tpl.getRolesResources(inp, tagBuilder{installID: "inl123"})
	kept, ok := rsrcs["Inl123SecretsRead"].(*iam.Policy)
	require.True(t, ok)
	assert.Equal(t, "RunnerMaintenanceEnabled", kept.AWSCloudFormationCondition)
	split, ok := rsrcs["RunnerProvisionPolicyInl123SecretsRead"].(*iam.Policy)
	require.True(t, ok)
	assert.Equal(t, "RunnerProvisionEnabled", split.AWSCloudFormationCondition)
	assert.NotContains(t, tpl.getRoleConditions(inp), "Inl123SecretsReadAnyRoleEnabled")
}

func TestSplitRolePolicyKeepsLogicalIDOnTheRoleThatHasIt(t *testing.T) {
	tpl := &Templates{cfg: &internal.Config{}}
	inp := sharedPolicyInput(secretsReadDoc, secretsReadDoc)
	breakGlass := roleConfig("BreakGlassAdmin", app.AWSIAMRoleTypeBreakGlass)
	breakGlass.Policies = []app.AppAWSIAMPolicyConfig{inlinePolicy("inl123-audit", "Inl123Audit", secretsReadDoc)}
	custom := roleConfig("CustomReader", app.AWSIAMRoleTypeCustom)
	custom.Policies = []app.AppAWSIAMPolicyConfig{inlinePolicy("inl123-audit", "Inl123Audit", `{"Version":"2012-10-17","Statement":[]}`)}
	inp.AppCfg.BreakGlassConfig.Roles = []app.AppAWSIAMRoleConfig{breakGlass}
	inp.AppCfg.PermissionsConfig.CustomRoles = []app.AppAWSIAMRoleConfig{custom}

	rsrcs := tpl.getRolesResources(inp, tagBuilder{installID: "inl123"})
	kept, ok := rsrcs["Inl123Audit"].(*iam.Policy)
	require.True(t, ok)
	assert.Equal(t, []string{cloudformation.Ref("CustomReader")}, kept.Roles)
	split, ok := rsrcs["BreakGlassAdminPolicyInl123Audit"].(*iam.Policy)
	require.True(t, ok)
	assert.Equal(t, []string{cloudformation.Ref("BreakGlassAdmin")}, split.Roles)
}

func TestSplitRolePolicySkipsTakenLogicalIDs(t *testing.T) {
	tpl := &Templates{cfg: &internal.Config{}}
	inp := sharedPolicyInput(secretsReadDoc, `{"Version":"2012-10-17","Statement":[]}`)
	maintenance := &inp.AppCfg.PermissionsConfig.Roles[1]
	maintenance.Policies = append(maintenance.Policies, inlinePolicy("taken", "RunnerProvisionPolicyInl123SecretsRead", secretsReadDoc))

	rsrcs := tpl.getRolesResources(inp, tagBuilder{installID: "inl123"})
	taken, ok := rsrcs["RunnerProvisionPolicyInl123SecretsRead"].(*iam.Policy)
	require.True(t, ok)
	assert.Equal(t, []string{cloudformation.Ref("RunnerMaintenance")}, taken.Roles)
	split, ok := rsrcs["RunnerProvisionPolicyInl123SecretsRead2"].(*iam.Policy)
	require.True(t, ok)
	assert.Equal(t, []string{cloudformation.Ref("RunnerProvision")}, split.Roles)
}

func TestSharedRolePolicyNestsConditionsPastTenRoles(t *testing.T) {
	tpl := &Templates{cfg: &internal.Config{}}
	inp := sharedPolicyInput(secretsReadDoc, secretsReadDoc)
	for i := range 10 {
		role := roleConfig(fmt.Sprintf("Custom%02d", i), app.AWSIAMRoleTypeCustom)
		role.Policies = []app.AppAWSIAMPolicyConfig{inlinePolicy("inl123-secrets-read", "Inl123SecretsRead", secretsReadDoc)}
		inp.AppCfg.PermissionsConfig.CustomRoles = append(inp.AppCfg.PermissionsConfig.CustomRoles, role)
	}

	rsrcs := tpl.getRolesResources(inp, tagBuilder{installID: "inl123"})
	policy, ok := rsrcs["Inl123SecretsRead"].(*iam.Policy)
	require.True(t, ok)
	assert.Len(t, policy.Roles, 12)

	out := renderRoles(t, tpl, inp)
	cond := out["Conditions"].(map[string]any)["Inl123SecretsReadAnyRoleEnabled"].(map[string]any)
	groups := cond["Fn::Or"].([]any)
	require.Len(t, groups, 2)
	assert.Len(t, groups[0].(map[string]any)["Fn::Or"], 10)
	assert.Equal(t, map[string]any{"Fn::Or": []any{
		map[string]any{"Condition": "RunnerMaintenanceEnabled"},
		map[string]any{"Condition": "RunnerProvisionEnabled"},
	}}, groups[1])
}

func TestUnsharedRolePolicyKeepsItsLogicalID(t *testing.T) {
	tpl := &Templates{cfg: &internal.Config{}}
	inp := sharedPolicyInput(secretsReadDoc, secretsReadDoc)
	inp.AppCfg.PermissionsConfig.Roles = inp.AppCfg.PermissionsConfig.Roles[:1]

	rsrcs := tpl.getRolesResources(inp, tagBuilder{installID: "inl123"})
	policy, ok := rsrcs["Inl123SecretsRead"].(*iam.Policy)
	require.True(t, ok)
	assert.Equal(t, "RunnerProvisionEnabled", policy.AWSCloudFormationCondition)
	assert.Equal(t, []string{cloudformation.Ref("RunnerProvision")}, policy.Roles)
}
