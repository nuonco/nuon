package cloudformation

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/awslabs/goformation/v7/cloudformation"
	"github.com/awslabs/goformation/v7/cloudformation/iam"
	"github.com/awslabs/goformation/v7/cloudformation/tags"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/render"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
)

func (a *Templates) roleConditionName(role app.AppAWSIAMRoleConfig) string {
	return role.CloudFormationStackParamName
}

func (t *Templates) getRoleConditions(inp *stacks.TemplateInput) map[string]any {
	conditions := make(map[string]any, 0)

	for _, role := range inp.AppCfg.PermissionsConfig.Roles {
		conditions[role.CloudFormationStackParamName] = cloudformation.Equals(cloudformation.Ref(t.roleConditionName(role)), "true")
	}

	for _, role := range inp.AppCfg.BreakGlassConfig.Roles {
		conditions[role.CloudFormationStackParamName] = cloudformation.Equals(cloudformation.Ref(t.roleConditionName(role)), "true")
	}

	for _, role := range inp.AppCfg.PermissionsConfig.CustomRoles {
		conditions[role.CloudFormationStackParamName] = cloudformation.Equals(cloudformation.Ref(t.roleConditionName(role)), "true")
	}

	for logicalID, refs := range rolePoliciesByLogicalID(inp) {
		if !mergeableSharedRolePolicy(refs) {
			continue
		}
		roleConditions := make([]string, 0, len(refs))
		for _, ref := range sortedByRole(refs) {
			roleConditions = append(roleConditions, t.roleConditionName(ref.role))
		}
		conditions[sharedRolePolicyConditionName(logicalID)] = orConditions(roleConditions)
	}

	return conditions
}

func (a *Templates) getRolesParamLabels(inp *stacks.TemplateInput) map[string]any {
	paramLabels := make(map[string]any, 0)
	for _, role := range inp.AppCfg.PermissionsConfig.Roles {
		paramLabels[role.CloudFormationStackParamName] = role.DisplayName
	}
	for _, role := range inp.AppCfg.BreakGlassConfig.Roles {
		paramLabels[role.CloudFormationStackParamName] = role.DisplayName
	}
	for _, role := range inp.AppCfg.PermissionsConfig.CustomRoles {
		paramLabels[role.CloudFormationStackParamName] = role.DisplayName
	}

	return paramLabels
}

func (a *Templates) getRoleResources(role app.AppAWSIAMRoleConfig, named map[string]app.AppNamedIAMPolicyConfig, t tagBuilder) map[string]cloudformation.Resource {
	rsrcs := make(map[string]cloudformation.Resource, 0)
	managedPolicyARNs := make([]string, 0)
	for _, policy := range role.Policies {
		if policy.ManagedPolicyName == "" {
			continue
		}

		managedPolicyARNs = append(managedPolicyARNs, fmt.Sprintf("arn:aws:iam::aws:policy/%s", policy.ManagedPolicyName))
	}
	for _, ref := range role.NamedPolicyNames {
		policy, ok := named[ref]
		if !ok {
			continue
		}
		managedPolicyARNs = append(managedPolicyARNs, cloudformation.Ref(namedPolicyLogicalID(policy)))
	}

	trustPolicies := make([]map[string]any, 0)

	if !a.cfg.UseLocalRunners {
		trustPolicies = append(trustPolicies, map[string]any{
			"Effect": "Allow",
			"Principal": map[string]any{
				"AWS": cloudformation.GetAttPtr("RunnerAutoScalingGroup", "Outputs.RunnerInstanceRoleARN"),
			},
			"Action": "sts:AssumeRole",
		})
	}

	if a.cfg.RunnerEnableSupport {
		trustPolicies = append(trustPolicies, map[string]any{
			"Effect": "Allow",
			"Principal": map[string]any{
				"AWS": []string{
					a.cfg.RunnerDefaultSupportIAMRole,
				},
			},
			"Action": "sts:AssumeRole",
		})
	}

	roleRsrc := &iam.Role{
		AWSCloudFormationCondition: a.roleConditionName(role),
		RoleName:                   generics.ToPtr(role.Name),
		ManagedPolicyArns:          managedPolicyARNs,
		AssumeRolePolicyDocument: map[string]any{
			"Statement": trustPolicies,
		},
		Tags: t.apply([]tags.Tag{{Key: RunnerAssumableTagKey(t.domain()), Value: "true"}}, fmt.Sprintf("%s-role", role.Type)),
	}

	if len(role.PermissionsBoundaryJSON) < 1 || bytes.Equal(role.PermissionsBoundaryJSON, []byte("{}")) {
		// json.RawMessage requires the input to be valid json,
		// {} is a valid json but bytes slice with 0 size is not
		// role.PermissionsBoundaryJSON = []byte(`""`)
	} else {
		boundaryPolicyName := role.CloudFormationStackName + "Boundary"
		rsrcs[boundaryPolicyName] = a.getPermissionsBoundaryPolicy(role)

		roleRsrc.PermissionsBoundary = cloudformation.RefPtr(boundaryPolicyName)
	}

	// Add the role resource
	rsrcs[role.CloudFormationStackName] = roleRsrc

	return rsrcs
}

func (a *Templates) getRolesResources(inp *stacks.TemplateInput, t tagBuilder) map[string]cloudformation.Resource {
	rsrcs := make(map[string]cloudformation.Resource, 0)
	named := namedPolicyByName(inp)

	for _, policy := range inp.AppCfg.PermissionsConfig.NamedPolicies {
		rsrcs[namedPolicyLogicalID(policy)] = a.getNamedPolicy(t.installID, policy)
	}

	for _, role := range inp.AppCfg.PermissionsConfig.Roles {
		resources := a.getRoleResources(role, named, t)
		maps.Copy(rsrcs, resources)
	}

	for _, role := range inp.AppCfg.BreakGlassConfig.Roles {
		resources := a.getRoleResources(role, named, t)
		maps.Copy(rsrcs, resources)
	}

	for _, role := range inp.AppCfg.PermissionsConfig.CustomRoles {
		resources := a.getRoleResources(role, named, t)
		maps.Copy(rsrcs, resources)
	}

	groups := rolePoliciesByLogicalID(inp)
	taken := reservedRoleLogicalIDs(inp, groups)
	for id := range rsrcs {
		taken[id] = struct{}{}
	}

	for _, logicalID := range slices.Sorted(maps.Keys(groups)) {
		refs := groups[logicalID]
		switch {
		case len(refs) == 1:
			rsrcs[logicalID] = a.getRolePolicy(refs[0].role, refs[0].policy)
		case mergeableSharedRolePolicy(refs):
			rsrcs[logicalID] = a.getSharedRolePolicy(logicalID, refs)
		default:
			owner := len(refs) - 1
			rsrcs[logicalID] = a.getRolePolicy(refs[owner].role, refs[owner].policy)
			for _, ref := range refs[:owner] {
				id := splitRolePolicyLogicalID(ref.role, logicalID, taken)
				taken[id] = struct{}{}
				rsrcs[id] = a.getRolePolicy(ref.role, ref.policy)
			}
		}
	}

	return rsrcs
}

func reservedRoleLogicalIDs(inp *stacks.TemplateInput, groups map[string][]rolePolicyRef) map[string]struct{} {
	taken := map[string]struct{}{}
	for id := range groups {
		taken[id] = struct{}{}
	}
	for _, policy := range inp.AppCfg.PermissionsConfig.NamedPolicies {
		taken[namedPolicyLogicalID(policy)] = struct{}{}
	}
	for _, role := range allRoles(inp) {
		for _, id := range []string{
			role.CloudFormationStackName,
			role.CloudFormationStackParamName,
			role.CloudFormationStackName + "Boundary",
			eksAccessClusterParamName(role),
			eksAccessConditionName(role),
			eksAccessEntryLogicalID(role),
		} {
			taken[id] = struct{}{}
		}
	}
	return taken
}

func splitRolePolicyLogicalID(role app.AppAWSIAMRoleConfig, logicalID string, taken map[string]struct{}) string {
	base := role.CloudFormationStackName + "Policy" + logicalID
	id := base
	for n := 2; ; n++ {
		if _, ok := taken[id]; !ok {
			return id
		}
		id = fmt.Sprintf("%s%d", base, n)
	}
}

func allRoles(inp *stacks.TemplateInput) []app.AppAWSIAMRoleConfig {
	return slices.Concat(inp.AppCfg.PermissionsConfig.Roles, inp.AppCfg.BreakGlassConfig.Roles, inp.AppCfg.PermissionsConfig.CustomRoles)
}

type rolePolicyRef struct {
	role   app.AppAWSIAMRoleConfig
	policy app.AppAWSIAMPolicyConfig
}

// rolePoliciesByLogicalID groups inline role policies by logical ID, in config order.
// The ID comes from the policy name alone, so roles that declare the same policy name
// share one. Templates rendered before policies were grouped wrote them in this order
// with the last role winning, so that role owns the existing resource.
func rolePoliciesByLogicalID(inp *stacks.TemplateInput) map[string][]rolePolicyRef {
	out := map[string][]rolePolicyRef{}
	for _, role := range allRoles(inp) {
		for _, policy := range role.Policies {
			if policy.ManagedPolicyName != "" {
				continue
			}
			refs := slices.DeleteFunc(out[policy.CloudFormationStackName], func(ref rolePolicyRef) bool {
				return ref.role.CloudFormationStackName == role.CloudFormationStackName
			})
			out[policy.CloudFormationStackName] = append(refs, rolePolicyRef{role: role, policy: policy})
		}
	}
	return out
}

func sortedByRole(refs []rolePolicyRef) []rolePolicyRef {
	return slices.SortedFunc(slices.Values(refs), func(a, b rolePolicyRef) int {
		return strings.Compare(a.role.CloudFormationStackName, b.role.CloudFormationStackName)
	})
}

// mergeableSharedRolePolicy reports whether roles sharing a policy logical ID can keep
// that ID on one policy attached to all of them. Keeping the ID matters: renaming an
// AWS::IAM::Policy that keeps its PolicyName makes CloudFormation delete the policy
// from the role after creating the replacement.
func mergeableSharedRolePolicy(refs []rolePolicyRef) bool {
	if len(refs) < 2 {
		return false
	}
	first := refs[0].policy
	if strings.Contains(first.Name, "${RoleName}") {
		return false
	}
	for _, ref := range refs[1:] {
		if ref.policy.Name != first.Name || !bytes.Equal(ref.policy.Contents, first.Contents) {
			return false
		}
	}
	return true
}

// Fn::Or takes between 2 and 10 conditions.
const maxOrConditions = 10

// orConditions is base64-encoded because Template.JSON only passes encoded
// intrinsics through untouched; a raw Fn::Or map, nested or not, is evaluated
// and dropped. More than 10 names are nested into Fn::Or groups of at most 10.
func orConditions(names []string) string {
	terms := make([]any, 0, len(names))
	for _, name := range names {
		terms = append(terms, map[string]any{"Condition": name})
	}
	for len(terms) > maxOrConditions {
		grouped := make([]any, 0, (len(terms)+maxOrConditions-1)/maxOrConditions)
		for chunk := range slices.Chunk(terms, maxOrConditions) {
			if len(chunk) == 1 {
				grouped = append(grouped, chunk[0])
				continue
			}
			grouped = append(grouped, encodedOr(chunk))
		}
		terms = grouped
	}
	return encodedOr(terms)
}

func encodedOr(terms []any) string {
	byts, _ := json.Marshal(map[string]any{"Fn::Or": terms})
	return base64.StdEncoding.EncodeToString(byts)
}

func sharedRolePolicyConditionName(logicalID string) string {
	return logicalID + "AnyRoleEnabled"
}

func (a *Templates) getSharedRolePolicy(logicalID string, refs []rolePolicyRef) cloudformation.Resource {
	refs = sortedByRole(refs)
	roles := make([]string, 0, len(refs))
	for _, r := range refs {
		roles = append(roles, cloudformation.If(a.roleConditionName(r.role), cloudformation.Ref(r.role.CloudFormationStackName), cloudformation.Ref("AWS::NoValue")))
	}
	policy := refs[0].policy
	return &iam.Policy{
		AWSCloudFormationCondition: sharedRolePolicyConditionName(logicalID),
		PolicyName:                 cloudformation.Sub(policy.Name),
		PolicyDocument:             json.RawMessage([]byte(policy.Contents)),
		Roles:                      roles,
	}
}

func namedPolicyByName(inp *stacks.TemplateInput) map[string]app.AppNamedIAMPolicyConfig {
	out := make(map[string]app.AppNamedIAMPolicyConfig, len(inp.AppCfg.PermissionsConfig.NamedPolicies))
	for _, policy := range inp.AppCfg.PermissionsConfig.NamedPolicies {
		out[policy.Name] = policy
	}
	return out
}

func namedPolicyLogicalID(policy app.AppNamedIAMPolicyConfig) string {
	if policy.CloudFormationStackName != "" {
		return policy.CloudFormationStackName
	}
	return app.NamedIAMPolicyCloudFormationStackName(policy.Name)
}

func (a *Templates) getNamedPolicy(installID string, policy app.AppNamedIAMPolicyConfig) cloudformation.Resource {
	return &iam.ManagedPolicy{
		ManagedPolicyName: generics.ToPtr(policy.AWSPolicyNameForInstall(installID)),
		PolicyDocument:    json.RawMessage([]byte(policy.Contents)),
	}
}

func (a *Templates) getPermissionsBoundaryPolicy(role app.AppAWSIAMRoleConfig) cloudformation.Resource {
	return &iam.ManagedPolicy{
		AWSCloudFormationCondition: a.roleConditionName(role),
		ManagedPolicyName:          generics.ToPtr(role.Name + "-boundary"),
		PolicyDocument:             json.RawMessage([]byte(role.PermissionsBoundaryJSON)),
	}
}

func (a *Templates) getRolePolicy(role app.AppAWSIAMRoleConfig, policy app.AppAWSIAMPolicyConfig) cloudformation.Resource {
	return &iam.Policy{
		AWSCloudFormationCondition: a.roleConditionName(role),
		PolicyName: cloudformation.SubVars(
			policy.Name,
			map[string]any{"RoleName": cloudformation.Ref(role.CloudFormationStackName)},
		),
		PolicyDocument: json.RawMessage([]byte(policy.Contents)),
		Roles:          []string{cloudformation.Ref(role.CloudFormationStackName)},
	}
}

func (a *Templates) getRoleParameters(role app.AppAWSIAMRoleConfig, defaultValue bool) cloudformation.Parameter {
	return cloudformation.Parameter{
		Type:    "String",
		Default: defaultValue,
		AllowedValues: []any{
			"true",
			"false",
		},
		Description: generics.ToPtr(role.Description),
	}
}

// getRequiredRoleParameter pins the parameter to "true". The Marketplace stack deprovisions the
// install when the buyer deletes it, and that workflow fails without this role. The parameter
// stays so the conditions, nested stack parameters and phone-home properties that reference it
// still resolve.
func (a *Templates) getRequiredRoleParameter() cloudformation.Parameter {
	return cloudformation.Parameter{
		Type:          "String",
		Default:       "true",
		AllowedValues: []any{"true"},
		Description:   generics.ToPtr("Required for AWS Marketplace stacks: deleting the stack uninstalls the install through this role."),
	}
}

func resolveEnabledInStack(role app.AppAWSIAMRoleConfig, fallback bool) bool {
	if role.EnabledInStack.Valid {
		return role.EnabledInStack.Bool
	}
	return fallback
}

func (a *Templates) getRolesParameters(inp *stacks.TemplateInput) map[string]cloudformation.Parameter {
	params := make(map[string]cloudformation.Parameter, 0)

	for _, role := range inp.AppCfg.PermissionsConfig.Roles {
		if inp.MarketplaceCompile && role.Type == app.AWSIAMRoleTypeRunnerDeprovision {
			params[role.CloudFormationStackParamName] = a.getRequiredRoleParameter()
			continue
		}
		params[role.CloudFormationStackParamName] = a.getRoleParameters(role, resolveEnabledInStack(role, true))
	}
	for _, role := range inp.AppCfg.BreakGlassConfig.Roles {
		params[role.CloudFormationStackParamName] = a.getRoleParameters(role, resolveEnabledInStack(role, false))
	}
	for _, role := range inp.AppCfg.PermissionsConfig.CustomRoles {
		params[role.CloudFormationStackParamName] = a.getRoleParameters(role, resolveEnabledInStack(role, a.roleInUse(role.Name, inp)))
	}

	return params
}

func (a *Templates) roleInUse(roleName string, inp *stacks.TemplateInput) bool {
	cfg := inp.AppCfg

	stateMap, err := inp.InstallState.AsMap()
	if err != nil {
		return false
	}

	renderAndCompare := func(templateName string) bool {
		remderedRole, err := render.RenderV2(templateName, stateMap)
		if err != nil {
			return false
		}
		renderedInputRole, err := render.RenderV2(roleName, stateMap)
		if err != nil {
			return false
		}
		return remderedRole == renderedInputRole
	}

	for _, comp := range cfg.ComponentConfigConnections {
		for _, roleNamePtr := range comp.OperationRoles {
			if roleNamePtr != nil && renderAndCompare(generics.FromPtrStr(roleNamePtr)) {
				return true
			}
		}
	}

	for _, roleNamePtr := range cfg.SandboxConfig.OperationRoles {
		if roleNamePtr != nil && renderAndCompare(generics.FromPtrStr(roleNamePtr)) {
			return true
		}
	}

	for _, action := range cfg.ActionWorkflowConfigs {
		if action.Role != "" && renderAndCompare(action.Role) {
			return true
		}
	}

	for _, rule := range cfg.OperationRoleConfig.Rules {
		if rule.Role != "" && renderAndCompare(rule.Role) {
			return true
		}
	}

	return false
}
