package config

import (
	"fmt"
	"sort"
	"time"

	"github.com/invopop/jsonschema"
	"github.com/pkg/errors"

	"github.com/nuonco/nuon/pkg/config/refs"
	"github.com/nuonco/nuon/pkg/generics"
)

type ActionConfig struct {
	Name     string                 `mapstructure:"name" toml:"name" jsonschema:"required"`
	Timeout  string                 `mapstructure:"timeout,omitempty" toml:"timeout,omitempty"`
	Labels   map[string]string      `mapstructure:"labels,omitempty" toml:"labels,omitempty"`
	Triggers []*ActionTriggerConfig `mapstructure:"triggers" toml:"triggers" jsonschema:"required"`
	Steps    []*ActionStepConfig    `mapstructure:"steps" toml:"steps" jsonschema:"required"`

	References     []refs.Ref `mapstructure:"-" jsonschema:"-"`
	Dependencies   []string   `mapstructure:"dependencies,omitempty" toml:"dependencies,omitempty"`
	BreakGlassRole string     `mapstructure:"break_glass_role,omitempty" toml:"break_glass_role,omitempty"`
	Role           string     `mapstructure:"role,omitempty" toml:"role,omitempty"`

	EnableKubeConfig *bool `mapstructure:"enable_kube_config,omitempty" toml:"enable_kube_config,omitempty"`

	// IsHealthcheck marks this action as an install health check. The install
	// health timeline lists it, and a failed run makes the health axis unhealthy.
	IsHealthcheck bool `mapstructure:"is_healthcheck,omitempty" toml:"is_healthcheck,omitempty"`

	// SkipOnFailure lets the parent workflow continue when a lifecycle run of
	// this action exhausts its retries. Unset stops the workflow.
	SkipOnFailure bool `mapstructure:"skip_on_failure,omitempty" toml:"skip_on_failure,omitempty"`

	// Image is an optional container image the action's steps run inside. When
	// set, Nuon mounts the actions-supervisor into the image and executes each
	// step's command, inline_contents, or repo-backed script there.
	Image string `mapstructure:"image,omitempty" toml:"image,omitempty" features:"template"`

	// KubernetesContext is the name of a kubernetes_context this action
	// targets. Empty means fall back to the implicit sandbox default (when
	// the sandbox emits cluster outputs). See pkg/config/kubernetes_context.go.
	KubernetesContext string `mapstructure:"kubernetes_context,omitempty" toml:"kubernetes_context,omitempty" nuonhash:"omitempty"`
}

type ActionTriggerConfig struct {
	Type string `mapstructure:"type" toml:"type" jsonschema:"required"`

	Index         int64  `mapstructure:"index,omitempty" toml:"index,omitempty"`
	CronSchedule  string `mapstructure:"cron_schedule,omitempty" toml:"cron_schedule,omitempty"`
	ComponentName string `mapstructure:"component_name,omitempty" toml:"component_name,omitempty"`
}

type ActionStepConfig struct {
	Name          string               `mapstructure:"name" toml:"name" jsonschema:"required"`
	EnvVarMap     map[string]string    `mapstructure:"env_vars,omitempty" toml:"env_vars,omitempty"`
	PublicRepo    *PublicRepoConfig    `mapstructure:"public_repo,omitempty" toml:"public_repo,omitempty"`
	ConnectedRepo *ConnectedRepoConfig `mapstructure:"connected_repo,omitempty" toml:"connected_repo,omitempty"`

	Command        string `mapstructure:"command" toml:"command" features:"template"`
	InlineContents string `mapstructure:"inline_contents" toml:"inline_contents" features:"get,template"`

	// created during parsing
	References []refs.Ref `mapstructure:"-" jsonschema:"-"`
}

func (a ActionConfig) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("name").Short("name of the action").Required().
		Long("The action name is displayed in the Actions tab of the Nuon dashboard").
		Example("http_healthcheck").
		Example("database_migration").
		Field("labels").Short("key/value labels for the action").
		Long("Arbitrary key/value metadata used to group and categorize actions").
		Field("timeout").Short("timeout for action execution").Required().
		Long("Maximum time the action can run. Maximum allowed is 1 hour. Must be a valid Go duration string (e.g., 30s, 5m, 30m)").
		Example("15s").
		Example("5m").
		Example("30m").
		Field("triggers").Short("triggers that execute this action").Required().
		Long("Actions can be triggered manually, on a cron schedule, or by install lifecycle events (provision, deploy, teardown, etc). Define multiple triggers if needed").
		Field("steps").Short("steps to execute in this action").Required().
		Long("Ordered list of steps to execute. Each step requires a command and can optionally load scripts from repositories").
		Field("dependencies").Short("component dependencies referenced in this action").
		Long("Automatically extracted from template references in steps (e.g., {{.component.component_name}})").
		Example("database").Example("api-server").
		Field("break_glass_role").Short("deprecated: use role").
		Long("Deprecated. Set role to the break glass role name instead. If both are set, break_glass_role wins. See https://docs.nuon.co/concepts/break-glass").
		Example("bucket-operations-break-glass").
		Example("database-migration-break-glass").
		Field("role").Short("role name for action execution").
		Long("An operation or break glass role in the install stack. If not set, operation_roles rules apply, then the default role. If the role is off, the default role is used").
		Example("{{.nuon.install.id}}-maintenance").
		Field("is_healthcheck").Short("whether this action is an install health check").
		Long("When true, the install health view lists this action and a failed run marks the install unhealthy. Defaults to false").
		Example("true").
		Example("false").
		Field("skip_on_failure").Short("whether a failed lifecycle run lets the parent workflow continue").
		Long("When true, a lifecycle trigger step for this action is marked failed after its retries are exhausted and the parent workflow continues. When false or unset, that failure stops the workflow. Defaults to false").
		Example("true").
		Example("false").
		Field("enable_kube_config").Short("whether to fetch and inject kubeconfig for this action").
		Long("When set to false, the action runner will not fetch the install's kubeconfig or set the KUBECONFIG env var. Defaults to true. Set to false for actions that do not need Kubernetes access to avoid the overhead of fetching cluster credentials").
		Example("true").
		Example("false").
		Field("image").Short("container image the action's steps run inside").
		Long("Optional container image supplying the tools the action needs. Each step's command, inline_contents, or repo-backed script runs inside it via the mounted actions-supervisor. A public ref (e.g. ghcr.io/acme/kubernetes-tools:v1) is mirrored into the install registry first. Templating the digest-pinned image.ref output of a container_image component instead pulls it straight from the install's own registry, which allows a private image and skips the mirror. Supported on AWS, Azure, and GCP VM-based runners").
		Example("ghcr.io/acme/kubernetes-tools:v1").
		Example("{{.nuon.components.runbook-tools.outputs.image.ref}}").
		Field("kubernetes_context").Short("kubernetes context this action targets").
		Long("Name of a top-level kubernetes_context binding to target when this action runs. When set, the action's runner receives the cluster connection details from that context's source component. Empty falls back to the implicit sandbox default. Only takes effect when enable_kube_config is true").
		Example("compute").
		Example("data-cluster")
}

func (a ActionTriggerConfig) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("type").Short("type of trigger").Required().
		Long("Supported trigger types: manual, cron, pre-provision, post-provision, post-provision-sandbox, pre-reprovision, post-reprovision, pre-deprovision, post-deprovision, pre-deploy-all-components, post-deploy-all-components, pre-teardown-all-components, post-teardown-all-components, pre-deploy-component, post-deploy-component, pre-teardown-component, post-teardown-component, pre-enable-component, post-enable-component, pre-disable-component, post-disable-component, pre-deprovision-sandbox, post-deprovision-sandbox, pre-reprovision-sandbox, post-reprovision-sandbox, pre-update-inputs, post-update-inputs, pre-secrets-sync, post-secrets-sync, role-enabled, role-disabled").
		Example("manual").
		Example("cron").
		Example("post-provision").
		Field("cron_schedule").Short("cron schedule expression for scheduled triggers").
		Long("Standard cron format (minute hour day month weekday). For example, '*/5 * * * *' runs every 5 minutes").
		Example("*/5 * * * *").
		Example("0 */4 * * *").
		Field("component_name").Short("component name for component-specific triggers").
		Long("Required for pre-deploy-component, post-deploy-component, pre-teardown-component, post-teardown-component, pre-enable-component, post-enable-component, pre-disable-component, and post-disable-component triggers").
		Example("database").
		Example("api-server").
		Field("index").Short("index for manual trigger").
		Long("Used to differentiate multiple manual triggers in the same action").
		Example("0").Example("1")
}

func (a ActionStepConfig) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("name").Short("name of the step").Required().
		Long("Displayed in action logs and the Nuon dashboard").
		Example("healthcheck").
		Example("database_migration").
		Field("command").Short("command to execute").
		Long("Single-line command to execute. Mutually exclusive with inline_contents. Supports Go templating (e.g., {{.nuon.install.id}}). Runs on the install runner, or inside the action's image when image is set").
		Example("./healthcheck").
		Example("bash -c 'curl https://example.com'").
		Field("env_vars").Short("environment variables to pass to the step").
		Long("Map of environment variables that will be available to the command. Supports Go templating for values").
		Field("public_repo").Short("public repository containing the step script").OneOfRequired("script_source").
		Long("Clone a public GitHub repository to load scripts from. Requires 'repo', 'branch', and optionally 'directory' fields").
		Field("connected_repo").Short("connected repository containing the step script").OneOfRequired("script_source").
		Long("Use a Nuon-connected repository to load scripts from. Requires 'repo', 'branch', and optionally 'directory' fields").
		Field("inline_contents").Short("inline script contents").
		Long("Embed script contents directly in the config file. Supports Go templating and external URLs: HTTP(S) (https://example.com/script.sh), git repositories (git::https://github.com/org/repo//path/to/script), file paths (file:///path/to/script.sh), and relative paths (./local/path)").
		Example("./src/healthcheck.sh").
		Example("#!/usr/bin/env sh\nkubectl get pods -n default")
}

func (a *ActionConfig) parse() error {
	if a == nil {
		return nil
	}

	if a.Timeout != "" {
		_, err := time.ParseDuration(a.Timeout)
		if err != nil {
			return ErrConfig{
				Description: fmt.Sprintf("unable to parse timeout %s", a.Timeout),
				Err:         err,
			}
		}
	}

	if a.Image != "" {
		for _, step := range a.Steps {
			if step.InlineContents == "" && step.Command == "" && step.PublicRepo == nil && step.ConnectedRepo == nil {
				return ErrConfig{
					Description: fmt.Sprintf("action %s sets an image, so step %s must use command, inline_contents, or a repo", a.Name, step.Name),
				}
			}
		}
	}

	references, err := refs.Parse(a)
	if err != nil {
		return errors.Wrap(err, "unable to parse components")
	}
	a.References = references

	for _, ref := range a.References {
		if !generics.SliceContains(ref.Type, []refs.RefType{refs.RefTypeComponents}) {
			continue
		}

		a.Dependencies = append(a.Dependencies, ref.Name)
	}
	a.Dependencies = generics.UniqueSlice(a.Dependencies)
	sort.Strings(a.Dependencies)
	return nil
}
