package parse

import (
	"errors"

	"github.com/nuonco/nuon/pkg/config"
)

// NOTE(jm): this is only required as a temporary migration path, while the old config syncing exists.
//
// This will be removed and we will pass the `config.AppConfig` into the directory parser once we have time to remove
// the old version.
type ConfigDir struct {
	Branch         *config.AppBranchConfig   `name:"branch"`
	Branches       []*config.AppBranchConfig `name:"branches"`
	Components     []*config.Component       `name:"components"`
	Actions        []*config.ActionConfig    `name:"actions"`
	Runbooks       []*config.RunbookConfig   `name:"runbooks"`
	Installs       []*config.Install         `name:"installs"`
	InstallsConfig *config.InstallsConfig    `name:"installs"`
	Triggers       *config.TriggersConfig    `name:"triggers"`

	Policies    *config.PoliciesConfig `name:"policies"`
	PoliciesDir []config.AppPolicy     `name:"policies"`

	Secrets    *config.SecretsConfig `name:"secrets"`
	SecretsDir []*config.AppSecret   `name:"secrets"`

	Inputs         *config.AppInputConfig `name:"inputs"`
	InputsDir      []config.AppInput      `name:"inputs"`
	InputGroupsDir []config.AppInputGroup `name:"input_groups"`

	Permissions    *config.PermissionsConfig `name:"permissions"`
	PermissionsDir []*config.AppAWSIAMRole   `name:"permissions"`

	NamedPoliciesDir []config.NamedIAMPolicy `name:"permissions/policies"`

	OperationRolesConfig *config.OperationRolesConfig `name:"operation_roles"`

	KubernetesContexts    *config.KubernetesContextsConfig `name:"kubernetes_contexts"`
	KubernetesContextsDir []*config.KubernetesContext      `name:"kubernetes_contexts"`

	BreakGlass    *config.BreakGlass      `name:"break_glass"`
	BreakGlassDir []*config.AppAWSIAMRole `name:"break_glass"`

	RegistryRetention *config.RegistryRetention    `name:"registry_retention"`
	AWSMarketplace    *config.AWSMarketplaceConfig `name:"aws_marketplace"`

	Stack     *config.StackConfig      `name:"stack"`
	Sandbox   *config.AppSandboxConfig `name:"sandbox"`
	Runner    *config.AppRunnerConfig  `name:"runner"`
	Metadata  *config.MetadataConfig   `name:"metadata,required"`
	Installer *config.InstallerConfig  `name:"installer"`
}

func (c *ConfigDir) getPolicies() (*config.PoliciesConfig, error) {
	if c.Policies == nil && len(c.PoliciesDir) < 1 {
		return nil, nil
	}
	if c.Policies != nil && len(c.PoliciesDir) > 0 {
		return nil, ParseErr{
			Description: "Can not provide policies both with a policies.toml and policies/ directory",
			Err:         errors.New("Can not provide policies both with a policies.toml and policies/ directory"),
		}
	}

	if c.Policies != nil {
		return c.Policies, nil
	}

	return &config.PoliciesConfig{
		Policies: c.PoliciesDir,
	}, nil
}

func (c *ConfigDir) getSecrets() (*config.SecretsConfig, error) {
	if c.Secrets == nil && c.SecretsDir == nil {
		return nil, nil
	}
	if c.Secrets != nil && c.SecretsDir != nil {
		return nil, ParseErr{
			Description: "Can not provide secrets both with a secrets.toml and secrets/ directory",
			Err:         errors.New("Can not provide secrets both with a secrets.toml and secrets/ directory"),
		}
	}

	if c.Secrets != nil {
		return c.Secrets, nil
	}

	return &config.SecretsConfig{
		Secrets: c.SecretsDir,
	}, nil
}

func (c *ConfigDir) getOperationRoles() (*config.OperationRolesConfig, error) {
	if c.OperationRolesConfig == nil {
		return &config.OperationRolesConfig{Type: config.OperationRuleConfigTypeMatrix}, nil
	}

	return c.OperationRolesConfig, nil
}

func (c *ConfigDir) getInputs() (*config.AppInputConfig, error) {
	if c.Inputs == nil && len(c.InputsDir) < 1 && len(c.InputGroupsDir) < 1 {
		return nil, nil
	}
	if c.Inputs != nil && (len(c.InputsDir) > 0 || len(c.InputGroupsDir) > 0) {
		return nil, ParseErr{
			Description: "Can not provide inputs both with a inputs.toml and inputs/ directory",
			Err:         errors.New("Can not provide inputs both with a inputs.toml and inputs/ directory"),
		}
	}

	if c.Inputs != nil {
		return c.Inputs, nil
	}

	return &config.AppInputConfig{
		Inputs: c.InputsDir,
		Groups: c.InputGroupsDir,
	}, nil
}

func (c *ConfigDir) getPermissions() (*config.PermissionsConfig, error) {
	if c.Permissions == nil && len(c.PermissionsDir) < 1 && len(c.NamedPoliciesDir) < 1 {
		return nil, nil
	}

	if c.Permissions != nil && (len(c.PermissionsDir) > 0 || len(c.NamedPoliciesDir) > 0) {
		return nil, ParseErr{
			Description: "Can not provide permissions both with a permissions.toml and permissions/ directory",
			Err:         errors.New("Can not provide permissions both with a permissions.toml and permissions/ directory"),
		}
	}

	if c.Permissions != nil {
		return c.Permissions, nil
	}

	return &config.PermissionsConfig{
		Roles:         c.PermissionsDir,
		NamedPolicies: c.NamedPoliciesDir,
	}, nil
}

func (c *ConfigDir) getKubernetesContexts() (*config.KubernetesContextsConfig, error) {
	if c.KubernetesContexts == nil && len(c.KubernetesContextsDir) < 1 {
		return nil, nil
	}

	if c.KubernetesContexts != nil && len(c.KubernetesContextsDir) > 0 {
		return nil, ParseErr{
			Description: "Can not provide kubernetes_contexts both with a kubernetes_contexts.toml and kubernetes_contexts/ directory",
			Err:         errors.New("Can not provide kubernetes_contexts both with a kubernetes_contexts.toml and kubernetes_contexts/ directory"),
		}
	}

	if c.KubernetesContexts != nil {
		return c.KubernetesContexts, nil
	}

	return &config.KubernetesContextsConfig{
		Contexts: c.KubernetesContextsDir,
	}, nil
}

func (c *ConfigDir) getBreakGlass() (*config.BreakGlass, error) {
	if c.BreakGlass == nil && len(c.BreakGlassDir) < 1 {
		return nil, nil
	}

	if c.BreakGlass != nil && len(c.BreakGlassDir) > 0 {
		return nil, ParseErr{
			Description: "Can not provide break_glass both with a break_glass.toml and break_glass/ directory",
			Err:         errors.New("Can not provide break_glass both with a break_glass.toml and break_glass/ directory"),
		}
	}

	if c.BreakGlass != nil {
		return c.BreakGlass, nil
	}

	return &config.BreakGlass{
		Roles: c.BreakGlassDir,
	}, nil
}

func (c *ConfigDir) getBranches(skipValidate bool) (*config.AppBranchConfig, []*config.AppBranchConfig, error) {
	if c.Branch != nil && len(c.Branches) > 0 {
		return nil, nil, ParseErr{
			Description: "Can not provide branches both with a branch.toml and branches/ directory",
			Err:         errors.New("Can not provide branches both with a branch.toml and branches/ directory"),
		}
	}
	if skipValidate {
		return c.Branch, c.Branches, nil
	}
	if c.Branch != nil {
		if err := c.Branch.Validate(); err != nil {
			return nil, nil, err
		}
	}
	for _, branch := range c.Branches {
		if err := branch.Validate(); err != nil {
			return nil, nil, err
		}
	}
	return c.Branch, c.Branches, nil
}

func (c *ConfigDir) toAppConfig(skipBranches bool) (*config.AppConfig, error) {
	permissions, err := c.getPermissions()
	if err != nil {
		return nil, err
	}

	secrets, err := c.getSecrets()
	if err != nil {
		return nil, err
	}
	inputs, err := c.getInputs()
	if err != nil {
		return nil, err
	}
	policies, err := c.getPolicies()
	if err != nil {
		return nil, err
	}
	operationRoles, err := c.getOperationRoles()
	if err != nil {
		return nil, err
	}
	breakGlass, err := c.getBreakGlass()
	if err != nil {
		return nil, err
	}
	branch, branches, err := c.getBranches(skipBranches)
	if err != nil {
		return nil, err
	}
	kubernetesContexts, err := c.getKubernetesContexts()
	if err != nil {
		return nil, err
	}

	cfg := &config.AppConfig{
		Components:         c.Components,
		Actions:            c.Actions,
		Runbooks:           c.Runbooks,
		Installs:           c.Installs,
		InstallsConfig:     c.InstallsConfig,
		BreakGlass:         breakGlass,
		RegistryRetention:  c.RegistryRetention,
		AWSMarketplace:     c.AWSMarketplace,
		Secrets:            secrets,
		Branch:             branch,
		Branches:           branches,
		Inputs:             inputs,
		Sandbox:            c.Sandbox,
		Runner:             c.Runner,
		Permissions:        permissions,
		Stack:              c.Stack,
		Policies:           policies,
		OperationRoles:     operationRoles,
		KubernetesContexts: kubernetesContexts,
		Triggers:           c.Triggers,
	}

	if c.Metadata != nil {
		cfg.Version = c.Metadata.Version
		cfg.Description = c.Metadata.Description
		cfg.DisplayName = c.Metadata.DisplayName
		cfg.SlackWebhookURL = c.Metadata.SlackWebhookURL
		cfg.Readme = c.Metadata.Readme
		cfg.LabelColors = c.Metadata.LabelColors
		cfg.DefaultLabels = c.Metadata.DefaultLabels
	}

	return cfg, nil
}
