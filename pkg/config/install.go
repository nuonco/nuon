package config

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/invopop/jsonschema"
	"github.com/pelletier/go-toml/v2"

	"github.com/nuonco/nuon/pkg/config/diff"
	"github.com/nuonco/nuon/pkg/labels"
	"github.com/nuonco/nuon/pkg/render"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

type InstallApprovalOption string

const (
	InstallApprovalOptionApproveAll InstallApprovalOption = "approve-all"
	InstallApprovalOptionAuto       InstallApprovalOption = "auto"
	InstallApprovalOptionPrompt     InstallApprovalOption = "prompt"
	InstallApprovalOptionUnknown    InstallApprovalOption = ""
)

func (o InstallApprovalOption) APIType() models.AppInstallApprovalOption {
	switch o {
	case InstallApprovalOptionApproveAll, InstallApprovalOptionAuto:
		return models.AppInstallApprovalOptionApproveDashAll
	case InstallApprovalOptionPrompt:
		return models.AppInstallApprovalOptionPrompt
	default:
		return models.AppInstallApprovalOptionPrompt
	}
}

type AWSAccount struct {
	Region    string `mapstructure:"region,omitempty" toml:"region,omitempty" jsonschema:"required"`
	AccountID string `mapstructure:"account_id,omitempty" toml:"account_id,omitempty"`
}

func (a AWSAccount) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("region").Short("AWS region").
		Long("AWS region where the infrastructure will be deployed").
		Example("us-east-1").
		Example("us-west-2").
		Example("eu-west-1").
		Field("account_id").Short("AWS account ID").
		Long("AWS account this install targets. Required when phone home authentication is enabled for the organization. Immutable once the install exists.").
		Example("123456789012")
}

type GCPAccount struct {
	ProjectID string `mapstructure:"project_id,omitempty" toml:"project_id,omitempty"`
	Region    string `mapstructure:"region,omitempty" toml:"region,omitempty"`
}

func (a GCPAccount) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("project_id").Short("GCP project ID").
		Long("GCP project where the infrastructure will be deployed").
		Example("my-gcp-project").
		Field("region").Short("GCP region").
		Long("GCP region where the infrastructure will be deployed").
		Example("us-central1").
		Example("europe-west1")
}

type AzureAccount struct {
	Location       string `mapstructure:"location,omitempty" toml:"location,omitempty" jsonschema:"required"`
	SubscriptionID string `mapstructure:"subscription_id,omitempty" toml:"subscription_id,omitempty"`
}

func (a AzureAccount) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("location").Short("Azure location").
		Long("Azure location/region where the infrastructure will be deployed").
		Example("eastus").
		Example("westus2").
		Example("westeurope").
		Field("subscription_id").Short("Azure subscription ID").
		Long("Azure subscription this install targets. Required when phone home authentication is enabled for the organization. Immutable once the install exists.").
		Example("00000000-0000-0000-0000-000000000000")
}

type InputGroup struct {
	// mapstructure is able to decode map into Inputgroup because the type of InputGroup.Inputs matches that of what
	// expected by mapstructure.
	Inputs map[string]string `mapstructure:"inputs" toml:"inputs"`
	// this property should only be used for writing comment for input group, and should not be used anywhere else.
	Group string `mapstructure:"group" toml:"group"`
}

func (ig InputGroup) JSONSchemaExtend(schema *jsonschema.Schema) {
	// Make schema treat InputGroup as a map (additionalProperties pattern)
	schema.Type = "object"
	schema.AdditionalProperties = &jsonschema.Schema{
		Type: "string",
	}
	schema.Properties = nil
	schema.Required = nil
}

func (ig InputGroup) MarshalTOML() ([]byte, error) {
	return toml.Marshal(ig.Inputs)
}

func (ig InputGroup) MarshalJSON() ([]byte, error) {
	// Marshal as flat map to match the JSONSchemaExtend definition
	if ig.Inputs == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(ig.Inputs)
}

func (ig *InputGroup) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &ig.Inputs)
}

func (ig *InputGroup) UnmarshalTOML(data []byte) error {
	// First unmarshal the TOML data into a map
	var m map[string]string
	if err := toml.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("failed to unmarshal TOML data: %w", err)
	}

	ig.Inputs = map[string]string{}
	for k, v := range m {
		ig.Inputs[k] = fmt.Sprint(v)
	}
	return nil
}

func (ig InputGroup) TOMLComment() string {
	return fmt.Sprintf("input.group: %s", ig.Group)
}

// InstallStackOverrides holds per-install overrides for the app-level stack
// template configuration. Nil fields mean "use the app default".
type InstallStackOverrides struct {
	VPCNestedTemplateURL    string              `mapstructure:"vpc_nested_template_url,omitempty" toml:"vpc_nested_template_url,omitempty"`
	RunnerNestedTemplateURL string              `mapstructure:"runner_nested_template_url,omitempty" toml:"runner_nested_template_url,omitempty"`
	UIDefinition            string              `mapstructure:"ui_definition,omitempty" toml:"ui_definition,omitempty" json:"ui_definition,omitempty"`
	UIDefinitionContents    string              `mapstructure:"-" toml:"-" json:"ui_definition_contents,omitempty" jsonschema:"-" features:"get"`
	CustomNestedStacks      []CustomNestedStack `mapstructure:"custom_nested_stacks,omitempty" toml:"custom_nested_stacks,omitempty"`

	// RunnerImageAutoUpdate overrides the app's runner.toml image_auto_update for this install.
	RunnerImageAutoUpdate *bool `mapstructure:"runner_image_auto_update,omitempty" toml:"runner_image_auto_update,omitempty"`
	// RunnerImageID overrides the app's runner.toml image_id for this install.
	RunnerImageID string `mapstructure:"runner_image_id,omitempty" toml:"runner_image_id,omitempty"`
}

func (a InstallStackOverrides) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("vpc_nested_template_url").Short("VPC nested template URL override").
		Long("Per-install override for the VPC nested CloudFormation template URL. Overrides the app-level default from stack.toml.").
		Example("https://nuon-artifacts.s3.us-west-2.amazonaws.com/templates/custom-vpc.yaml").
		Field("runner_nested_template_url").Short("Runner nested template URL override").
		Long("Per-install override for the runner nested CloudFormation template URL. Overrides the app-level default from stack.toml.").
		Example("https://nuon-artifacts.s3.us-west-2.amazonaws.com/templates/custom-runner.yaml").
		Field("ui_definition").Short("Azure createUiDefinition override").
		Long("Per-install override for the Azure createUiDefinition path. Only supported when the app stack type is azure-bicep.").
		Example("./arm/ui.json").
		Field("custom_nested_stacks").Short("Custom nested stack overrides").
		Long("Per-install overrides for custom install stacks. Entries with the same name as app-level stacks replace them; new names are appended. Supports AWS CloudFormation, Azure ARM, and curated GCP modules.").
		Nullable().
		Field("runner_image_auto_update").Short("Runner image auto-update override").
		Long("Per-install override for runner.toml image_auto_update. Set true to resolve the latest runner image at every launch for this install only, or false to turn it off when the app turns it on. Only applies to aws runners whose runner template supports it.").
		Example("true").
		Field("runner_image_id").Short("Runner image pin override").
		Long("Per-install override for runner.toml image_id. Pins this install's runner host to a specific image (an AMI ID for aws), overriding auto-update. Only applies to aws runners whose runner template supports it.").
		Example("ami-0abcdef1234567890")
}

// HasOverrides returns true when any override field is set.
func (s *InstallStackOverrides) HasOverrides() bool {
	return s != nil && (s.VPCNestedTemplateURL != "" || s.RunnerNestedTemplateURL != "" || s.UIDefinition != "" || len(s.CustomNestedStacks) > 0 ||
		s.RunnerImageAutoUpdate != nil || s.RunnerImageID != "")
}

type CloudFormation struct {
	Root         CloudFormationStack            `mapstructure:"root" toml:"root" json:"root"`
	NestedStacks map[string]CloudFormationStack `mapstructure:"nested_stacks" toml:"nested_stacks" json:"nested_stacks,omitzero"`
}

func (o CloudFormation) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("root").Short("Root CloudFormation stack").
		Long("Parameters passed on root stack creation and update, not embedded as template defaults. Omit parameters to preserve saved overrides; an empty parameters table clears them.").
		Field("nested_stacks").Short("Nested CloudFormation parameters").
		Long("Stack configurations keyed by custom stack name, or VPC / RunnerAutoScalingGroup for built-in stacks. Override individual parameters without repeating template URLs, indices, or other parameters. Values win over app configuration and generated wiring. Omit nested_stacks to preserve saved overrides; an empty table clears them.")
}

type CloudFormationStack struct {
	Parameters map[string]string `mapstructure:"parameters" toml:"parameters" json:"parameters,omitzero"`
}

var cloudFormationParameterName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)

func (o CloudFormationStack) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("parameters").Short("CloudFormation parameter values").
		Long("Declared parameter names to literal or templated string values. No Nuon input declaration is needed. Unspecified keys retain the app-configured or generated values.").
		Example(map[string]string{"InstanceClass": "db.t4g.small"})
}

// Install is a flattened configuration type that allows us to define installs for an app.
type Install struct {
	Name              string                    `mapstructure:"name" toml:"name" comment:"install" jsonschema:"required"`
	AppBranch         string                    `mapstructure:"app_branch,omitempty" toml:"app_branch,omitempty"`
	AppBranchGroup    string                    `mapstructure:"app_branch_group,omitempty" toml:"app_branch_group,omitempty"`
	ApprovalOption    InstallApprovalOption     `mapstructure:"approval_option,omitempty" toml:"approval_option,omitempty"`
	Telemetry         *InstallTelemetry         `mapstructure:"telemetry,omitempty" toml:"telemetry,omitempty" json:",omitempty"`
	RegistryRetention *InstallRegistryRetention `mapstructure:"registry_retention,omitempty" toml:"registry_retention,omitempty" json:",omitempty"`
	Labels            map[string]string         `mapstructure:"labels,omitempty" toml:"labels,omitempty"`
	AWSAccount        *AWSAccount               `mapstructure:"aws_account,omitempty" toml:"aws_account,omitempty"`
	GCPAccount        *GCPAccount               `mapstructure:"gcp_account,omitempty" toml:"gcp_account,omitempty"`
	AzureAccount      *AzureAccount             `mapstructure:"azure_account,omitempty" toml:"azure_account,omitempty"`
	CloudConnection   string                    `mapstructure:"cloud_connection,omitempty" toml:"cloud_connection,omitempty"`
	InputGroups       []InputGroup              `mapstructure:"inputs,omitempty" toml:"inputs,omitempty"`

	StackOverrides *InstallStackOverrides `mapstructure:"stack_overrides,omitempty" toml:"stack_overrides,omitempty"`
	CloudFormation *CloudFormation        `mapstructure:"cloudformation,omitempty" toml:"cloudformation,omitempty"`

	// ComponentToggles controls which toggleable components are enabled or disabled
	// for this install, keyed by component name. true = enabled, false = disabled.
	// Absent keys fall through to the component's default_enabled setting.
	ComponentToggles map[string]bool `mapstructure:"component_toggles,omitempty" toml:"component_toggles,omitempty"`

	ActionTimeout string `mapstructure:"action_timeout,omitempty" toml:"action_timeout,omitempty" jsonschema:"-"`

	// Components holds per-component install-level overrides, keyed by component
	// name. Each override deep-merges over the component's app-config values and
	// wins. It is carried through the install input system under a reserved
	// synthetic input name (see component_override.go).
	Components map[string]ComponentOverride `mapstructure:"components,omitempty" toml:"components,omitempty"`
}

type InstallTelemetry struct {
	Enabled *bool `mapstructure:"enabled,omitempty" toml:"enabled,omitempty" json:"enabled,omitempty" extensions:"x-nullable,!x-omitempty"`
}

func (t InstallTelemetry) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("enabled").Short("Enable telemetry").
		Long("Enable or disable telemetry for this install. Omit to preserve the current setting; new installs inherit the organization default.")
}

// ComponentOverride is a per-component install-level override. Exactly one field
// is meaningful per component, matching the component's type (Helm vs Terraform).
type ComponentOverride struct {
	// HelmValues is a raw YAML values override for a Helm component, merged as the
	// highest-precedence values layer at deploy time.
	HelmValues string `mapstructure:"helm_values,omitempty" toml:"helm_values,omitempty"`
	// TFVars is a raw .tfvars (HCL or JSON) override for a Terraform component,
	// appended as the final, highest-precedence -var-file at deploy time.
	TFVars string `mapstructure:"tf_vars,omitempty" toml:"tf_vars,omitempty"`
}

func (c ComponentOverride) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("helm_values").Short("install-level Helm values override (YAML)").
		Long("Raw YAML that deep-merges over the Helm component's app-config values and wins on overlapping keys. Only valid for Helm components.").
		Field("tf_vars").Short("install-level Terraform vars override (.tfvars)").
		Long("Raw .tfvars (HCL or JSON) appended as the final, highest-precedence -var-file. Variables must be declared in the module. Only valid for Terraform components.")
}

func (a Install) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("name").Short("name of the install").Required().
		Long("Unique identifier for this install configuration").
		Example("production").
		Example("staging").
		Example("customer-acme").
		Field("app_branch").Short("app branch name or ID").
		Long("App branch this install belongs to, by name or ID. Changing it moves the install and applies the branch's latest run.").
		Example("main").
		Field("app_branch_group").Short("app branch deployment group").
		Long("Deployment group this install belongs to within its app branch. This explicit selection takes precedence over label matching.").
		Example("canary").
		Field("approval_option").Short("approval option for the install").
		Long("Controls how deployments are approved. Options: 'approve-all' (automatic approval) or 'prompt' (requires confirmation)").
		Example("approve-all").
		Example("prompt").
		Field("telemetry").Short("Install telemetry settings").
		Field("registry_retention").Short("Install registry retention settings").
		Long("Overrides the app level registry retention mode for this install").
		Field("labels").Short("key/value labels for the install").
		Long("Tag installs with arbitrary metadata like environment, region, or version. Values can use the .nuon templating syntax to render from install state, and re-render as state changes.").
		Example(map[string]string{"env": "production", "region": "{{ .nuon.cloud_account.aws.region }}"}).
		Field("aws_account").Short("AWS account configuration").
		Long("AWS-specific settings for this install, including region and other account details").
		Field("gcp_account").Short("GCP account configuration").
		Long("GCP-specific settings for this install, including project ID and region").
		Field("azure_account").Short("Azure account configuration").
		Long("Azure-specific settings for this install, including the deployment location").
		Field("cloud_connection").Short("cloud connection name or ID").
		Long("AWS cloud connection this install uses for provisioning, by name or ID. The connection must exist in the organization and be verified. When omitted, the install falls back to legacy account-level credentials.").
		Example("demo-aws").
		Field("inputs").Short("input values").
		Long("Array of input groups with key-value pairs for customer inputs provided during installation").
		Type("array").
		Field("stack_overrides").Short("Stack template overrides").
		Long("Per-install overrides for the app-level stack template configuration. For cloud-connected installs, Git config creation provisions the managed stack; changes reprovision it using the install approval policy.").
		Field("cloudformation").Short("Per-install CloudFormation configuration").
		Long("Root and nested stack parameters supported by Git-backed install config sync only, not nuon installs sync. Requires an AWS cloud_connection. Values merge over app configuration and generated parameter wiring; changing the install config queues stack reprovisioning.")
}

func (i *Install) Parse() error {
	if i == nil {
		return nil
	}

	if i.InputGroups == nil {
		i.InputGroups = make([]InputGroup, 0)
	}

	return nil
}

func (i *Install) Validate() error {
	if i == nil {
		return nil
	}
	if i.AppBranchGroup != "" && i.AppBranch == "" {
		return ErrConfig{
			Description: fmt.Sprintf("install %q: app_branch_group requires app_branch", i.Name),
		}
	}
	if i.ActionTimeout != "" {
		if _, err := ParseActionTimeout(i.ActionTimeout); err != nil {
			return ErrConfig{
				Description: fmt.Sprintf("install %q: %s", i.Name, err),
				Err:         err,
			}
		}
	}

	if err := i.RegistryRetention.Validate(); err != nil {
		return ErrConfig{
			Description: fmt.Sprintf("install %q: %s", i.Name, err),
			Err:         err,
		}
	}

	if i.CloudFormation != nil {
		if i.CloudConnection == "" || i.GCPAccount != nil || i.AzureAccount != nil {
			return ErrConfig{Description: fmt.Sprintf("install %q: cloudformation requires an AWS cloud_connection", i.Name)}
		}
		parameterSets := map[string]map[string]string{"root": i.CloudFormation.Root.Parameters}
		for name, stack := range i.CloudFormation.NestedStacks {
			if name == "" || strings.Contains(name, "{{") {
				return ErrConfig{Description: fmt.Sprintf("install %q: nested stack name %q must be a nonempty literal", i.Name, name)}
			}
			parameterSets["nested_stacks."+name] = stack.Parameters
		}
		for scope, parameters := range parameterSets {
			for name, value := range parameters {
				if name == "" || strings.Contains(name, "{{") {
					return ErrConfig{Description: fmt.Sprintf("install %q: %s parameter name %q must not be templated or empty", i.Name, scope, name)}
				}
				if !cloudFormationParameterName.MatchString(name) {
					return ErrConfig{Description: fmt.Sprintf("install %q: %s parameter name %q must start with a letter and contain only letters and digits", i.Name, scope, name)}
				}
				if value == "" {
					continue
				}
				if err := ValidateStackParameterTemplate(value); err != nil {
					return ErrConfig{
						Description: fmt.Sprintf("install %q: %s parameter %q %s", i.Name, scope, name, err),
						Err:         err,
					}
				}
			}
		}
	}

	if i.StackOverrides != nil && i.GCPAccount == nil && i.AzureAccount == nil {
		if err := ValidateAWSImageID("stack_overrides.runner_image_id", i.StackOverrides.RunnerImageID); err != nil {
			return err
		}
	}

	// Keys are lookup identifiers on every matching surface, so they can never
	// be templated; templated values must parse now, not fail at render time.
	for key, val := range i.Labels {
		if strings.Contains(key, "{{") {
			return ErrConfig{
				Description: fmt.Sprintf("install %q label key %q must not use the interpolation syntax", i.Name, key),
				Err:         fmt.Errorf("install %q label key %q is templated; only label values may be templated", i.Name, key),
			}
		}
		if !labels.IsTemplatedValue(val) {
			continue
		}
		if err := render.ValidateTextTemplate(val); err != nil {
			return ErrConfig{
				Description: fmt.Sprintf("install %q label %q is not a valid template", i.Name, key),
				Err:         fmt.Errorf("install %q label %q template: %w", i.Name, key, err),
			}
		}
	}

	// Catch malformed override documents at config-parse time, before any API
	// call or deploy, so a YAML/HCL typo surfaces immediately.
	for compName, override := range i.Components {
		if err := ValidateInputValueSyntax(InputTypeYAML, override.HelmValues); err != nil {
			return ErrConfig{
				Description: fmt.Sprintf("component %q helm_values override is not valid YAML", compName),
				Err:         fmt.Errorf("component %q helm_values override: %w", compName, err),
			}
		}
		if err := ValidateInputValueSyntax(InputTypeHCL, override.TFVars); err != nil {
			return ErrConfig{
				Description: fmt.Sprintf("component %q tf_vars override is not valid HCL/tfvars", compName),
				Err:         fmt.Errorf("component %q tf_vars override: %w", compName, err),
			}
		}
	}

	return nil
}

func (i *Install) FlattenedInputs() map[string]string {
	flattened := make(map[string]string)
	for _, group := range i.InputGroups {
		for key, val := range group.Inputs {
			flattened[key] = val
		}
	}
	// Per-component overrides are carried through the input system under reserved
	// synthetic input names so they reuse install-input storage, redaction,
	// diffing, and the input-update redeploy flow.
	for compName, override := range i.Components {
		if override.HelmValues != "" {
			flattened[HelmValuesOverrideInputName(compName)] = override.HelmValues
		}
		if override.TFVars != "" {
			flattened[TFVarsOverrideInputName(compName)] = override.TFVars
		}
	}
	// Component enable/disable toggles are likewise carried through a reserved
	// synthetic enabled input per component, so [component_toggles] flows through
	// the same install-input update + reconcile path as everything else.
	for compName, enabled := range i.ComponentToggles {
		flattened[EnabledOverrideInputName(compName)] = strconv.FormatBool(enabled)
	}
	return flattened
}

func (i *Install) Diff(upstreamInstall *Install) (*diff.Diff, error) {
	if i == nil {
		return nil, fmt.Errorf("cannot diff a nil install")
	}

	if upstreamInstall == nil {
		upstreamInstall = &Install{
			AWSAccount:  &AWSAccount{},
			InputGroups: make([]InputGroup, 0),
		}
	}

	diffs := make([]*diff.Diff, 0)
	diffs = append(diffs,
		diff.NewDiff(diff.WithKey("name"), diff.WithStringDiff(upstreamInstall.Name, i.Name)))

	if i.AppBranch != "" {
		diffs = append(diffs, diff.NewDiff(
			diff.WithKey("app_branch"),
			diff.WithStringDiff(upstreamInstall.AppBranch, i.AppBranch),
		))
	}
	if i.AppBranchGroup != "" || upstreamInstall.AppBranchGroup != "" {
		diffs = append(diffs, diff.NewDiff(
			diff.WithKey("app_branch_group"),
			diff.WithStringDiff(upstreamInstall.AppBranchGroup, i.AppBranchGroup),
		))
	}

	if i.CloudConnection != "" || upstreamInstall.CloudConnection != "" {
		diffs = append(diffs, diff.NewDiff(
			diff.WithKey("cloud_connection"),
			diff.WithStringDiff(upstreamInstall.CloudConnection, i.CloudConnection),
		))
	}

	if i.ApprovalOption != InstallApprovalOptionUnknown {
		diffs = append(diffs, diff.NewDiff(
			diff.WithKey("approval_option"),
			diff.WithStringDiff(string(upstreamInstall.ApprovalOption), string(i.ApprovalOption)),
		))
	}

	if i.ActionTimeout != "" && !ActionTimeoutsEqual(upstreamInstall.ActionTimeout, i.ActionTimeout) {
		diffs = append(diffs, diff.NewDiff(
			diff.WithKey("action_timeout"),
			diff.WithStringDiff(upstreamInstall.ActionTimeout, i.ActionTimeout),
		))
	}

	if i.Telemetry != nil && i.Telemetry.Enabled != nil {
		previous := "inherit"
		if upstreamInstall.Telemetry != nil && upstreamInstall.Telemetry.Enabled != nil {
			previous = strconv.FormatBool(*upstreamInstall.Telemetry.Enabled)
		}
		diffs = append(diffs, diff.NewDiff(
			diff.WithKey("telemetry.enabled"),
			diff.WithStringDiff(previous, strconv.FormatBool(*i.Telemetry.Enabled)),
		))
	}

	if i.RegistryRetention != nil && i.RegistryRetention.Mode != nil {
		previous := "inherit"
		if upstreamInstall.RegistryRetention != nil && upstreamInstall.RegistryRetention.Mode != nil {
			previous = *upstreamInstall.RegistryRetention.Mode
		}
		diffs = append(diffs, diff.NewDiff(
			diff.WithKey("registry_retention.mode"),
			diff.WithStringDiff(previous, *i.RegistryRetention.Mode),
		))
	} else if upstreamInstall.RegistryRetention != nil && upstreamInstall.RegistryRetention.Mode != nil {
		diffs = append(diffs, diff.NewDiff(
			diff.WithKey("registry_retention.mode"),
			diff.WithStringDiff(*upstreamInstall.RegistryRetention.Mode, "inherit"),
		))
	}

	if i.StackOverrides.HasOverrides() || upstreamInstall.StackOverrides.HasOverrides() {
		curr := i.StackOverrides
		if curr == nil {
			curr = &InstallStackOverrides{}
		}
		upstream := upstreamInstall.StackOverrides
		if upstream == nil {
			upstream = &InstallStackOverrides{}
		}

		var stackDiffs []*diff.Diff
		if curr.VPCNestedTemplateURL != "" || upstream.VPCNestedTemplateURL != "" {
			stackDiffs = append(stackDiffs, diff.NewDiff(
				diff.WithKey("vpc_nested_template_url"),
				diff.WithStringDiff(upstream.VPCNestedTemplateURL, curr.VPCNestedTemplateURL),
			))
		}
		if curr.RunnerNestedTemplateURL != "" || upstream.RunnerNestedTemplateURL != "" {
			stackDiffs = append(stackDiffs, diff.NewDiff(
				diff.WithKey("runner_nested_template_url"),
				diff.WithStringDiff(upstream.RunnerNestedTemplateURL, curr.RunnerNestedTemplateURL),
			))
		}
		if curr.UIDefinition != "" || upstream.UIDefinition != "" {
			stackDiffs = append(stackDiffs, diff.NewDiff(
				diff.WithKey("ui_definition"),
				diff.WithStringDiff(upstream.UIDefinition, curr.UIDefinition),
			))
		}
		if curr.RunnerImageAutoUpdate != nil || upstream.RunnerImageAutoUpdate != nil {
			stackDiffs = append(stackDiffs, diff.NewDiff(
				diff.WithKey("runner_image_auto_update"),
				diff.WithOptionalBoolDiff(upstream.RunnerImageAutoUpdate, curr.RunnerImageAutoUpdate),
			))
		}
		if curr.RunnerImageID != "" || upstream.RunnerImageID != "" {
			stackDiffs = append(stackDiffs, diff.NewDiff(
				diff.WithKey("runner_image_id"),
				diff.WithStringDiff(upstream.RunnerImageID, curr.RunnerImageID),
			))
		}

		// Diff custom nested stacks by name.
		upstreamByName := make(map[string]CustomNestedStack, len(upstream.CustomNestedStacks))
		for _, s := range upstream.CustomNestedStacks {
			upstreamByName[s.Name] = s
		}
		seen := make(map[string]bool)
		for _, s := range curr.CustomNestedStacks {
			seen[s.Name] = true
			if us, ok := upstreamByName[s.Name]; ok {
				if s.TemplateURL != us.TemplateURL {
					stackDiffs = append(stackDiffs, diff.NewDiff(
						diff.WithKey(s.Name+".template_url"),
						diff.WithStringDiff(us.TemplateURL, s.TemplateURL),
					))
				}
			} else {
				stackDiffs = append(stackDiffs, diff.NewDiff(
					diff.WithKey(s.Name),
					diff.WithStringDiff("", s.TemplateURL),
				))
			}
		}
		for _, s := range upstream.CustomNestedStacks {
			if !seen[s.Name] {
				stackDiffs = append(stackDiffs, diff.NewDiff(
					diff.WithKey(s.Name),
					diff.WithStringDiff(s.TemplateURL, ""),
				))
			}
		}

		if len(stackDiffs) > 0 {
			diffs = append(diffs, diff.NewDiff(
				diff.WithKey("stack_overrides"),
				diff.WithChildren(stackDiffs...),
			))
		}
	}

	if curr := i.CloudFormation; curr != nil {
		upstream := upstreamInstall.CloudFormation
		if upstream == nil {
			upstream = &CloudFormation{}
		}
		for _, values := range []struct {
			key               string
			changed           bool
			previous, current any
		}{
			{"root.parameters", curr.Root.Parameters != nil && !maps.Equal(upstream.Root.Parameters, curr.Root.Parameters), upstream.Root.Parameters, curr.Root.Parameters},
			{"nested_stacks", curr.NestedStacks != nil && !maps.EqualFunc(upstream.NestedStacks, curr.NestedStacks, func(a, b CloudFormationStack) bool { return maps.Equal(a.Parameters, b.Parameters) }), upstream.NestedStacks, curr.NestedStacks},
		} {
			if !values.changed {
				continue
			}
			previous, _ := json.Marshal(values.previous)
			current, _ := json.Marshal(values.current)
			diffs = append(diffs, diff.NewDiff(
				diff.WithKey("cloudformation."+values.key),
				diff.WithStringDiff(string(previous), string(current)),
			))
		}
	}

	if d := diff.MapDiff("labels", upstreamInstall.Labels, i.Labels); d != nil {
		diffs = append(diffs, d)
	}

	if i.AWSAccount != nil {
		upstreamAWS := &AWSAccount{}
		if upstreamInstall.AWSAccount != nil {
			upstreamAWS = upstreamInstall.AWSAccount
		}
		diffs = append(diffs, diff.NewDiff(
			diff.WithKey("aws_account"), diff.WithChildren(
				diff.NewDiff(diff.WithKey("region"), diff.WithStringDiff(upstreamAWS.Region, i.AWSAccount.Region)),
				diff.NewDiff(diff.WithKey("account_id"), diff.WithStringDiff(upstreamAWS.AccountID, i.AWSAccount.AccountID)),
			)),
		)
	}

	if i.GCPAccount != nil {
		upstreamGCP := &GCPAccount{}
		if upstreamInstall.GCPAccount != nil {
			upstreamGCP = upstreamInstall.GCPAccount
		}
		diffs = append(diffs, diff.NewDiff(
			diff.WithKey("gcp_account"), diff.WithChildren(
				diff.NewDiff(diff.WithKey("project_id"), diff.WithStringDiff(upstreamGCP.ProjectID, i.GCPAccount.ProjectID)),
				diff.NewDiff(diff.WithKey("region"), diff.WithStringDiff(upstreamGCP.Region, i.GCPAccount.Region)),
			)),
		)
	}

	if i.AzureAccount != nil {
		upstreamAzure := &AzureAccount{}
		if upstreamInstall.AzureAccount != nil {
			upstreamAzure = upstreamInstall.AzureAccount
		}
		diffs = append(diffs, diff.NewDiff(
			diff.WithKey("azure_account"), diff.WithChildren(
				diff.NewDiff(diff.WithKey("location"), diff.WithStringDiff(upstreamAzure.Location, i.AzureAccount.Location)),
				diff.NewDiff(diff.WithKey("subscription_id"), diff.WithStringDiff(upstreamAzure.SubscriptionID, i.AzureAccount.SubscriptionID)),
			)),
		)
	}

	inputDiffs := make([]*diff.Diff, 0)
	installInputs := i.FlattenedInputs()
	upstreamInputs := upstreamInstall.FlattenedInputs()

	for _, key := range slices.Sorted(maps.Keys(installInputs)) {
		val := installInputs[key]
		current, present := upstreamInputs[key]
		node := inputDiffNode(key, current, val)
		if !present && val == "" && !IsComponentOverrideInputName(key) {
			node.Diff.Op = diff.OpAdd
			node.Diff.Diff = "'' -> ''"
		}
		inputDiffs = append(inputDiffs, node)
	}

	// Detect cleared component overrides: present upstream but no longer set
	// locally. Normal inputs are additive (omitting one does not clear it), so
	// this removal pass is scoped to reserved synthetic override keys, which
	// revert their component to app-config values when set back to empty.
	for _, key := range slices.Sorted(maps.Keys(upstreamInputs)) {
		current := upstreamInputs[key]
		if _, ok := installInputs[key]; ok {
			continue
		}
		if !IsComponentOverrideInputName(key) {
			continue
		}
		inputDiffs = append(inputDiffs, inputDiffNode(key, current, ""))
	}
	diffs = append(diffs, diff.NewDiff(
		diff.WithKey("inputs"),
		diff.WithChildren(inputDiffs...),
	))

	installDiff := diff.NewDiff(
		diff.WithKey(i.Name),
		diff.WithChildren(diffs...),
	)

	return installDiff, nil
}
