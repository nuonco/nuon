package aws

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/render"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
)

const (
	RoleSlots              = 5
	SecretSlots            = 5
	MaxPolicyDocumentBytes = 8192
)

type VendorStackInputs struct {
	Parameters map[string]string
	Policies   map[string]app.AWSStackPolicy
}

// VendorStackParameters returns the stack parameters and SSM policy documents for a vendor-owned template.
func VendorStackParameters(inp *stacks.TemplateInput, defaultRunnerAPIURL, supportIAMRoleARN string) (*VendorStackInputs, error) {
	parameters := map[string]string{}
	policies := map[string]app.AWSStackPolicy{}

	installID := inp.Install.ID

	parameters["InstallId"] = installID
	parameters["RunnerId"] = inp.Runner.ID
	parameters["RunnerApiUrl"] = vendorRunnerAPIURL(inp, defaultRunnerAPIURL)
	parameters["RunnerApiToken"] = inp.APIToken

	instanceType := inp.ConfiguredRunnerInstanceType
	if inp.Settings != nil && inp.Settings.AWSInstanceType != "" {
		instanceType = inp.Settings.AWSInstanceType
	}
	parameters["RunnerInstanceType"] = instanceType

	parameters["RunnerInitScriptUrl"] = inp.RunnerInitScriptURL
	parameters["RunnerEnvVars"] = inp.RunnerEnvVars
	if inp.CloudFormationStackVersion != nil {
		parameters["PhoneHomeUrl"] = inp.CloudFormationStackVersion.PhoneHomeURL
	}
	parameters["NuonSupportRoleArns"] = supportIAMRoleARN

	named := vendorNamedPolicyByName(inp.AppCfg)

	if err := vendorOperationRoleParameters(inp.AppCfg, named, installID, parameters, policies); err != nil {
		return nil, err
	}

	if err := vendorRoleSlotParameters(inp.AppCfg, named, installID, parameters, policies); err != nil {
		return nil, err
	}

	if err := vendorSecretSlotParameters(inp.AppCfg, parameters); err != nil {
		return nil, err
	}

	if err := vendorParameterOverrides(inp, parameters); err != nil {
		return nil, err
	}

	return &VendorStackInputs{Parameters: parameters, Policies: policies}, nil
}

func vendorRunnerAPIURL(inp *stacks.TemplateInput, defaultRunnerAPIURL string) string {
	if inp.Settings != nil && inp.Settings.RunnerAPIURL != "" {
		return inp.Settings.RunnerAPIURL
	}
	return defaultRunnerAPIURL
}

func vendorNamedPolicyByName(appCfg *app.AppConfig) map[string]app.AppNamedIAMPolicyConfig {
	out := map[string]app.AppNamedIAMPolicyConfig{}
	if appCfg == nil {
		return out
	}
	for _, policy := range appCfg.PermissionsConfig.NamedPolicies {
		out[policy.Name] = policy
	}
	return out
}

var operationRoleTypes = []struct {
	roleType app.AWSIAMRoleType
	param    string
	slug     string
}{
	{app.AWSIAMRoleTypeRunnerProvision, "Provision", "provision"},
	{app.AWSIAMRoleTypeRunnerMaintenance, "Maintenance", "maintenance"},
	{app.AWSIAMRoleTypeRunnerDeprovision, "Deprovision", "deprovision"},
}

func vendorOperationRoleParameters(appCfg *app.AppConfig, named map[string]app.AppNamedIAMPolicyConfig, installID string, parameters map[string]string, policies map[string]app.AWSStackPolicy) error {
	rolesByType := map[app.AWSIAMRoleType]app.AppAWSIAMRoleConfig{}
	if appCfg != nil {
		for _, role := range appCfg.PermissionsConfig.Roles {
			if role.CloudPlatform != "" && role.CloudPlatform != "aws" {
				continue
			}
			rolesByType[role.Type] = role
		}
	}

	for _, op := range operationRoleTypes {
		versionParam := op.param + "PolicyVersion"
		mpasParam := op.param + "ManagedPolicyArns"

		role, ok := rolesByType[op.roleType]
		if !ok {
			parameters[versionParam] = ""
			parameters[mpasParam] = ""
			continue
		}

		mpas := managedPolicyArns(role)
		parameters[mpasParam] = strings.Join(mpas, ",")

		doc, err := vendorMergedPolicyDocument(role, named)
		if err != nil {
			return err
		}
		if doc == "" {
			parameters[versionParam] = ""
			continue
		}
		if len(doc) > MaxPolicyDocumentBytes {
			return fmt.Errorf("role %q: merged policy document is %d bytes, vendor templates support at most %d", role.Name, len(doc), MaxPolicyDocumentBytes)
		}
		policies[versionParam] = app.AWSStackPolicy{
			SSMParameterName: fmt.Sprintf("/nuon/%s/roles/%s", installID, op.slug),
			Document:         doc,
		}
	}

	return nil
}

type vendorRoleSlot struct {
	role     app.AppAWSIAMRoleConfig
	roleType string
}

func vendorRoleSlotParameters(appCfg *app.AppConfig, named map[string]app.AppNamedIAMPolicyConfig, installID string, parameters map[string]string, policies map[string]app.AWSStackPolicy) error {
	var slots []vendorRoleSlot
	if appCfg != nil {
		breakGlass := make([]app.AppAWSIAMRoleConfig, 0, len(appCfg.BreakGlassConfig.Roles))
		for _, role := range appCfg.BreakGlassConfig.Roles {
			if role.CloudPlatform != "" && role.CloudPlatform != "aws" {
				continue
			}
			breakGlass = append(breakGlass, role)
		}
		sort.Slice(breakGlass, func(i, j int) bool { return breakGlass[i].Name < breakGlass[j].Name })
		for _, role := range breakGlass {
			slots = append(slots, vendorRoleSlot{role: role, roleType: "break_glass"})
		}

		custom := make([]app.AppAWSIAMRoleConfig, 0, len(appCfg.PermissionsConfig.CustomRoles))
		for _, role := range appCfg.PermissionsConfig.CustomRoles {
			if role.CloudPlatform != "" && role.CloudPlatform != "aws" {
				continue
			}
			custom = append(custom, role)
		}
		sort.Slice(custom, func(i, j int) bool { return custom[i].Name < custom[j].Name })
		for _, role := range custom {
			slots = append(slots, vendorRoleSlot{role: role, roleType: "custom"})
		}
	}

	if len(slots) > RoleSlots {
		return fmt.Errorf("app defines %d break-glass and custom roles, vendor templates support at most %d", len(slots), RoleSlots)
	}

	for n := 1; n <= RoleSlots; n++ {
		nameParam := fmt.Sprintf("Role%dName", n)
		typeParam := fmt.Sprintf("Role%dType", n)
		versionParam := fmt.Sprintf("Role%dPolicyVersion", n)
		mpasParam := fmt.Sprintf("Role%dManagedPolicyArns", n)

		if n > len(slots) {
			parameters[nameParam] = ""
			parameters[typeParam] = ""
			parameters[versionParam] = ""
			parameters[mpasParam] = ""
			continue
		}

		slot := slots[n-1]
		parameters[nameParam] = slot.role.Name
		parameters[typeParam] = slot.roleType

		mpas := managedPolicyArns(slot.role)
		parameters[mpasParam] = strings.Join(mpas, ",")

		doc, err := vendorMergedPolicyDocument(slot.role, named)
		if err != nil {
			return err
		}
		if doc == "" {
			parameters[versionParam] = ""
			continue
		}
		if len(doc) > MaxPolicyDocumentBytes {
			return fmt.Errorf("role %q: merged policy document is %d bytes, vendor templates support at most %d", slot.role.Name, len(doc), MaxPolicyDocumentBytes)
		}
		policies[versionParam] = app.AWSStackPolicy{
			SSMParameterName: fmt.Sprintf("/nuon/%s/roles/%d", installID, n),
			Document:         doc,
		}
	}

	return nil
}

func vendorSecretSlotParameters(appCfg *app.AppConfig, parameters map[string]string) error {
	var autoGenerated []string
	if appCfg != nil {
		for _, secret := range appCfg.SecretsConfig.Secrets {
			if secret.AutoGenerate {
				autoGenerated = append(autoGenerated, secret.Name)
				continue
			}
			return fmt.Errorf("app defines customer-provided secret %q, vendor templates do not support customer-provided secrets", secret.Name)
		}
	}
	sort.Strings(autoGenerated)

	if len(autoGenerated) > SecretSlots {
		return fmt.Errorf("app defines %d auto-generated secrets, vendor templates support at most %d", len(autoGenerated), SecretSlots)
	}

	for n := 1; n <= SecretSlots; n++ {
		nameParam := fmt.Sprintf("Secret%dName", n)
		if n > len(autoGenerated) {
			parameters[nameParam] = ""
			continue
		}
		parameters[nameParam] = autoGenerated[n-1]
	}

	return nil
}

func vendorParameterOverrides(inp *stacks.TemplateInput, parameters map[string]string) error {
	nuonParams := make(map[string]struct{}, len(parameters))
	for name := range parameters {
		nuonParams[name] = struct{}{}
	}

	vendorParams := map[string]string{}
	if inp.AppCfg != nil {
		for k, v := range inp.AppCfg.StackConfig.Parameters {
			vendorParams[k] = v
		}
	}
	if inp.Install.InstallConfig != nil {
		for k, v := range inp.Install.InstallConfig.AWSStackParameters {
			vendorParams[k] = v
		}
	}

	for name := range vendorParams {
		if _, ok := nuonParams[name]; ok {
			return fmt.Errorf("vendor parameter %q collides with a Nuon-provided stack parameter", name)
		}
	}

	stateMap, err := inp.InstallState.AsMap()
	if err != nil {
		return fmt.Errorf("unable to get install state for vendor stack parameters: %w", err)
	}
	if err := render.RenderTextStringMap(vendorParams, stateMap); err != nil {
		return fmt.Errorf("unable to render vendor stack parameters: %w", err)
	}

	for _, name := range generics.SortedMapToKeys(vendorParams) {
		parameters[name] = vendorParams[name]
	}

	return nil
}

func managedPolicyArns(role app.AppAWSIAMRoleConfig) []string {
	var out []string
	for _, policy := range role.Policies {
		if policy.ManagedPolicyName == "" {
			continue
		}
		out = append(out, fmt.Sprintf("arn:aws:iam::aws:policy/%s", policy.ManagedPolicyName))
	}
	sort.Strings(out)
	return out
}

func vendorMergedPolicyDocument(role app.AppAWSIAMRoleConfig, named map[string]app.AppNamedIAMPolicyConfig) (string, error) {
	var statements []json.RawMessage
	var sources []string

	appendDoc := func(source string, contents []byte) error {
		if len(contents) == 0 {
			return nil
		}
		var doc struct {
			Statement json.RawMessage `json:"Statement"`
		}
		if err := json.Unmarshal(contents, &doc); err != nil {
			return fmt.Errorf("policy %q: parse inline policy JSON: %w", source, err)
		}
		var docStatements []json.RawMessage
		if err := json.Unmarshal(doc.Statement, &docStatements); err != nil {
			docStatements = []json.RawMessage{doc.Statement}
		}
		if len(doc.Statement) == 0 {
			docStatements = nil
		}
		statements = append(statements, docStatements...)
		for range docStatements {
			sources = append(sources, source)
		}
		return nil
	}

	for _, policy := range role.Policies {
		if policy.ManagedPolicyName != "" {
			continue
		}
		if err := appendDoc(policy.Name, policy.Contents); err != nil {
			return "", fmt.Errorf("role %q: %w", role.Name, err)
		}
	}

	namedNames := append([]string(nil), role.NamedPolicyNames...)
	sort.Strings(namedNames)
	for _, name := range namedNames {
		policy, ok := named[name]
		if !ok {
			continue
		}
		if err := appendDoc(policy.Name, policy.Contents); err != nil {
			return "", fmt.Errorf("role %q: %w", role.Name, err)
		}
	}

	if len(statements) == 0 {
		return "", nil
	}

	statements, err := dedupeStatementIDs(sources, statements)
	if err != nil {
		return "", fmt.Errorf("role %q: %w", role.Name, err)
	}

	merged := struct {
		Version   string            `json:"Version"`
		Statement []json.RawMessage `json:"Statement"`
	}{
		Version:   "2012-10-17",
		Statement: statements,
	}
	b, err := json.Marshal(merged)
	if err != nil {
		return "", fmt.Errorf("role %q: marshal merged policy document: %w", role.Name, err)
	}

	return string(b), nil
}
