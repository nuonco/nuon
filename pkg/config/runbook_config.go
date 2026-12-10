package config

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/invopop/jsonschema"
	"github.com/pkg/errors"

	"github.com/nuonco/nuon/pkg/config/refs"
	"github.com/nuonco/nuon/pkg/generics"
)

type RunbookStepType string
type RunbookTriggerType string

const (
	RunbookTriggerTypeManual RunbookTriggerType = "manual"
	RunbookTriggerTypeCron   RunbookTriggerType = "cron"

	RunbookStepTypeComponentDeploy    RunbookStepType = "component_deploy"
	RunbookStepTypeComponentTearDown  RunbookStepType = "component_tear_down"
	RunbookStepTypeAction             RunbookStepType = "action"
	RunbookStepTypeSandboxReprovision RunbookStepType = "sandbox_reprovision"
	RunbookStepTypeSandboxDeprovision RunbookStepType = "sandbox_deprovision"
	RunbookStepTypeSyncSecrets        RunbookStepType = "sync_secrets"
	RunbookStepTypeWaitForEvent       RunbookStepType = "wait_for_event"

	// RunbookStepTypeDeployLegacy is the prior name for component_deploy. Accepted
	// as input and canonicalized to component_deploy at parse/ingress time.
	RunbookStepTypeDeployLegacy RunbookStepType = "deploy"
)

type RunbookConfig struct {
	Name        string               `mapstructure:"name" toml:"name" jsonschema:"required"`
	Description string               `mapstructure:"description,omitempty" toml:"description,omitempty"`
	Readme      string               `mapstructure:"readme,omitempty" toml:"readme,omitempty" features:"get,template"`
	Labels      map[string]string    `mapstructure:"labels,omitempty" toml:"labels,omitempty"`
	Triggers    []RunbookTrigger     `mapstructure:"triggers,omitempty" toml:"triggers,omitempty"`
	Steps       []*RunbookStepConfig `mapstructure:"steps" toml:"steps" jsonschema:"required"`
	Inputs      []RunbookInput       `mapstructure:"input,omitempty" toml:"input"`

	References   []refs.Ref `mapstructure:"-" jsonschema:"-"`
	Dependencies []string   `mapstructure:"dependencies,omitempty" toml:"dependencies,omitempty"`

	// DeprecationWarnings collects messages about legacy field usage observed during parse().
	// Populated by parse(); consumed by callers (e.g. the CLI sync) to surface to the
	DeprecationWarnings []string `mapstructure:"-" toml:"-" jsonschema:"-"`
}

type RunbookTrigger struct {
	Type         RunbookTriggerType `mapstructure:"type" toml:"type" jsonschema:"required"`
	CronSchedule string             `mapstructure:"cron_schedule,omitempty" toml:"cron_schedule,omitempty"`
}

type RunbookStepConfig struct {
	Name     string          `mapstructure:"name" toml:"name" jsonschema:"required"`
	Type     RunbookStepType `mapstructure:"type" toml:"type" jsonschema:"required"`
	PlanOnly bool            `mapstructure:"plan_only,omitempty" toml:"plan_only,omitempty"`

	// For type = "component_deploy" / "component_tear_down"
	ComponentName      string `mapstructure:"component_name,omitempty" toml:"component_name,omitempty"`
	DeployDependents   bool   `mapstructure:"deploy_dependents,omitempty" toml:"deploy_dependents,omitempty"`
	TearDownDependents bool   `mapstructure:"tear_down_dependents,omitempty" toml:"tear_down_dependents,omitempty"`

	// Legacy alias for DeployDependents — kept for back-compat with TOML configs
	// written before the rename. Folded into DeployDependents in parse().
	DeployDependenciesLegacy bool `mapstructure:"deploy_dependencies,omitempty" toml:"deploy_dependencies,omitempty"`

	// For type = "sandbox_reprovision" — when true, only run the sandbox infra plan + apply
	// and do NOT redeploy components on top.
	SkipComponentDeploys bool `mapstructure:"skip_component_deploys,omitempty" toml:"skip_component_deploys,omitempty"`

	RunLifecycleActions bool `mapstructure:"run_lifecycle_actions,omitempty" toml:"run_lifecycle_actions,omitempty"`

	// For type = "action" — reference existing action
	ActionName string `mapstructure:"action_name,omitempty" toml:"action_name,omitempty"`

	// For type = "action" — inline action (same fields as ActionStepConfig)
	Command        string            `mapstructure:"command,omitempty" toml:"command,omitempty" features:"template"`
	InlineContents string            `mapstructure:"inline_contents,omitempty" toml:"inline_contents,omitempty" features:"get,template"`
	EnvVarMap      map[string]string `mapstructure:"env_vars,omitempty" toml:"env_vars,omitempty"`
	Timeout        string            `mapstructure:"timeout,omitempty" toml:"timeout,omitempty"`
	Role           string            `mapstructure:"role,omitempty" toml:"role,omitempty"`

	Trigger    string                `mapstructure:"trigger,omitempty" toml:"trigger,omitempty"`
	EventTypes []string              `mapstructure:"event_types,omitempty" toml:"event_types,omitempty"`
	Filters    []TriggerFilterConfig `mapstructure:"filters,omitempty" toml:"filters,omitempty"`
	MatchAll   bool                  `mapstructure:"match_all,omitempty" toml:"match_all,omitempty"`

	References []refs.Ref `mapstructure:"-" jsonschema:"-"`
}

func runbookStepSupportsLifecycleActions(t RunbookStepType) bool {
	switch t {
	case RunbookStepTypeComponentDeploy, RunbookStepTypeDeployLegacy, RunbookStepTypeComponentTearDown,
		RunbookStepTypeSandboxReprovision, RunbookStepTypeSandboxDeprovision, RunbookStepTypeSyncSecrets:
		return true
	}
	return false
}

func (r RunbookConfig) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("name").Short("name of the runbook").Required().
		Long("The runbook name is displayed in the Runbooks tab of the Nuon dashboard and used to identify it during sync").
		Example("v2.3-update").
		Example("database-migration").
		Field("readme").Short("readme file for the runbook").
		Long("Markdown file with runbook documentation and instructions. Supports Go templating and external file sources: HTTP(S) URLs, git repositories, file paths, and relative paths").
		Example("./release-notes.md").
		Field("triggers").Short("triggers that execute this runbook").
		Long("Runbooks can be triggered manually or on a cron schedule. When omitted, manual triggering is enabled").
		Field("steps").Short("ordered steps to execute in the runbook").Required().
		Long("Sequential list of deploy and action steps. Each step executes in order. Deploy steps can include dependency deployment. Action steps can reference existing actions or define inline actions")
	// Field("input").Short("inputs collected when the runbook is run").
	// Long("List of inputs prompted for when running the runbook. Values are templated into step fields (command, inline_contents, env_vars, role) via {{.runbook_inputs.input_name}}")
}

func (r RunbookTrigger) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("type").Short("type of trigger").Required().
		Long("Supported trigger types: manual and cron").
		Example("manual").
		Example("cron").
		Field("cron_schedule").Short("cron schedule expression for scheduled triggers").
		Long("Standard five-field cron format evaluated in UTC").
		Example("0 0 * * *")
}

func (r RunbookStepConfig) JSONSchemaExtend(schema *jsonschema.Schema) {
	NewSchemaBuilder(schema).
		Field("name").Short("name of the step").Required().
		Long("Displayed in the workflow UI and runbook detail page").
		Example("deploy-database").
		Example("run-migrations").
		Field("type").Short("type of step").Required().
		Long("One of: 'component_deploy' (deploy a component; 'deploy' is accepted as a legacy alias), 'component_tear_down' (tear down a component), 'action' (run an action), 'sandbox_reprovision', 'sandbox_deprovision' (run the corresponding sandbox lifecycle plan + apply), or 'sync_secrets' (sync configured secrets into the install cluster)").
		Example("component_deploy").
		Example("component_tear_down").
		Example("action").
		Example("sandbox_reprovision").
		Field("component_name").Short("component to deploy or tear down (for component steps)").
		Long("Name of the component to deploy or tear down. Required when type is 'component_deploy' or 'component_tear_down'").
		Example("database").
		Example("api-server").
		Field("deploy_dependents").Short("also deploy transitive dependents").
		Long("When true, deploys the component and all components that transitively depend on it (downstream), in dependency order. Only applies to component_deploy steps").
		Field("deploy_dependencies").Short("legacy alias for deploy_dependents").
		Deprecated("use 'deploy_dependents' instead").
		Field("tear_down_dependents").Short("also tear down transitive dependents").
		Long("When true, tears down the component and all components that transitively depend on it (downstream), with dependents torn down first. Only applies to component_tear_down steps").
		Field("plan_only").Short("generate a plan without applying it").
		Long("Only applies to 'component_deploy' and 'sandbox_reprovision' steps. When true, the step generates its plan but does not apply it. Plan-only sandbox reprovision steps also do not redeploy components").
		Field("action_name").Short("existing action to run (for action steps)").
		Long("Name of a previously defined action workflow to execute. Mutually exclusive with inline action fields (command, inline_contents)").
		Example("database-migration").
		Field("command").Short("command to execute (for inline action steps)").
		Long("Shell command for an inline action. Supports Go templating").
		Example("./validate.sh").
		Field("inline_contents").Short("inline script contents (for inline action steps)").
		Long("Embed script contents directly or reference an external file. Supports Go templating and external URLs").
		Example("./scripts/validate.sh").
		Field("env_vars").Short("environment variables for inline action steps").
		Long("Map of environment variables passed to the inline action command").
		Field("timeout").Short("timeout for inline action steps").
		Long("Maximum execution time for inline action steps. Must be a valid Go duration string").
		Example("30s").
		Example("5m").
		Field("role").Short("IAM role for this step").
		Long("IAM role name for an inline action, a sandbox lifecycle step, or a sync_secrets step. A custom role must be defined in permissions and present in the install stack. Omit to use the runbook role when one is set").
		Field("skip_component_deploys").Short("skip component deployments after sandbox reprovision").
		Long("Only applies to 'sandbox_reprovision' steps. When true, only the sandbox infrastructure is reprovisioned and components are NOT redeployed on top. Matches the dashboard's 'Skip component deployments' option").
		Field("run_lifecycle_actions").Short("run pre and post lifecycle action triggers").
		Long("Only applies to component_deploy, component_tear_down, sandbox_reprovision, sandbox_deprovision, and sync_secrets. A sandbox_reprovision that redeploys components always runs pre-deploy-all-components, post-deploy-all-components, and per-component deploy triggers, even when this is false. When true, also runs the triggers that wrap the step: pre-deploy-component and post-deploy-component, pre-teardown-component and post-teardown-component, pre-reprovision-sandbox and post-reprovision-sandbox, pre-deprovision-sandbox and post-deprovision-sandbox, or pre-secrets-sync and post-secrets-sync. Plan-only steps skip those wrapping triggers. Component and sandbox steps do not sync secrets or update DNS").
		Field("trigger").Short("trigger to wait on").
		Long("Required for wait_for_event steps. The matched normalized event is available to later action steps by step name, for example {{.runbook_outputs.wait_for_tag.event.payload.tag}}. For names containing dashes, use {{(index .runbook_outputs \"wait-for-tag\").event.payload.tag}}. Event fields are id, external_id, source, type, occurred_at, received_at, trigger, and payload").
		Field("event_types").Short("event types that can resume this step").
		Long("For wait_for_event steps, the step resumes when an event from trigger has one of these types and matches every configured filter").
		Field("match_all").Short("explicitly match all event types").
		Long("For wait_for_event steps, permits matching all event types, including when filters contain only exclusion predicates")
}

func (r *RunbookConfig) parse() error {
	if r == nil {
		return nil
	}

	triggerTypes := make(map[RunbookTriggerType]struct{}, len(r.Triggers))
	for _, trigger := range r.Triggers {
		if _, exists := triggerTypes[trigger.Type]; exists {
			return ErrConfig{Description: fmt.Sprintf("runbook %q has duplicate %s trigger", r.Name, trigger.Type)}
		}
		triggerTypes[trigger.Type] = struct{}{}
		switch trigger.Type {
		case RunbookTriggerTypeManual:
			if trigger.CronSchedule != "" {
				return ErrConfig{Description: fmt.Sprintf("runbook %q manual trigger cannot set cron_schedule", r.Name)}
			}
		case RunbookTriggerTypeCron:
			if trigger.CronSchedule == "" {
				return ErrConfig{Description: fmt.Sprintf("runbook %q cron trigger requires cron_schedule", r.Name)}
			}
		default:
			return ErrConfig{Description: fmt.Sprintf("runbook %q has unsupported trigger type %q", r.Name, trigger.Type)}
		}
	}

	waitStepNames := make(map[string]struct{})
	for _, step := range r.Steps {
		if step.PlanOnly && step.Type != RunbookStepTypeComponentDeploy && step.Type != RunbookStepTypeDeployLegacy && step.Type != RunbookStepTypeSandboxReprovision {
			return ErrConfig{
				Description: fmt.Sprintf("runbook %q step %q: plan_only is only supported for component_deploy and sandbox_reprovision", r.Name, step.Name),
			}
		}
		if step.RunLifecycleActions && !runbookStepSupportsLifecycleActions(step.Type) {
			return ErrConfig{
				Description: fmt.Sprintf("runbook %q step %q: run_lifecycle_actions is only supported for component_deploy, component_tear_down, sandbox_reprovision and sandbox_deprovision", r.Name, step.Name),
			}
		}
		if step.Type == RunbookStepTypeWaitForEvent {
			if _, exists := waitStepNames[step.Name]; exists {
				return ErrConfig{Description: fmt.Sprintf("wait_for_event step names must be unique: %s", step.Name), Err: fmt.Errorf("duplicate wait_for_event step name")}
			}
			waitStepNames[step.Name] = struct{}{}
			if step.Trigger == "" {
				return ErrConfig{Description: fmt.Sprintf("wait_for_event step %s requires trigger", step.Name), Err: fmt.Errorf("missing trigger")}
			}
			if err := ValidateTriggerMatch(step.EventTypes, step.Filters, step.MatchAll); err != nil {
				return ErrConfig{Description: fmt.Sprintf("invalid event match for step %s", step.Name), Err: err}
			}
		}
		if step.Timeout != "" {
			_, err := time.ParseDuration(step.Timeout)
			if err != nil {
				return ErrConfig{
					Description: fmt.Sprintf("unable to parse timeout %s for step %s", step.Timeout, step.Name),
					Err:         err,
				}
			}
		}
		// Fold the legacy alias into the canonical field. New code should only read DeployDependents.
		if step.DeployDependenciesLegacy {
			step.DeployDependents = true
			r.DeprecationWarnings = append(r.DeprecationWarnings, fmt.Sprintf("runbook %q step %q: 'deploy_dependencies' is deprecated, use 'deploy_dependents' instead", r.Name, step.Name))
		}
		// Canonicalize the legacy "deploy" type to "component_deploy".
		if step.Type == RunbookStepTypeDeployLegacy {
			step.Type = RunbookStepTypeComponentDeploy
			r.DeprecationWarnings = append(r.DeprecationWarnings, fmt.Sprintf("runbook %q step %q: type 'deploy' is deprecated, use 'component_deploy' instead", r.Name, step.Name))
		}
	}

	for _, input := range r.Inputs {
		if input.Type == "json" && input.Default != nil {
			str, ok := input.Default.(string)
			if !ok {
				return ErrConfig{
					Description: fmt.Sprintf("runbook %q input %q default value must be a json string", r.Name, input.Name),
					Err:         fmt.Errorf("input %s default value must be a json string", input.Name),
				}
			}
			if !json.Valid([]byte(str)) {
				return ErrConfig{
					Description: fmt.Sprintf("runbook %q input %q has an invalid JSON string default", r.Name, input.Name),
					Err:         fmt.Errorf("input %s default value is not valid JSON", input.Name),
				}
			}
		}
	}

	references, err := refs.Parse(r)
	if err != nil {
		return errors.Wrap(err, "unable to parse runbook")
	}
	r.References = references

	for _, ref := range r.References {
		if !generics.SliceContains(ref.Type, []refs.RefType{refs.RefTypeComponents}) {
			continue
		}
		r.Dependencies = append(r.Dependencies, ref.Name)
	}
	r.Dependencies = generics.UniqueSlice(r.Dependencies)
	return nil
}
