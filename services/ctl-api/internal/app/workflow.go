package app

import (
	"context"
	"database/sql"
	"time"

	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/indexes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/links"
	signaldb "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/db"
)

type WorkflowType string

const (
	WorkflowTypeProvision          WorkflowType = "provision"
	WorkflowTypeDeprovision        WorkflowType = "deprovision"
	WorkflowTypeDeprovisionSandbox WorkflowType = "deprovision_sandbox"

	// day-2 triggers
	WorkflowTypeManualDeploy               WorkflowType = "manual_deploy"
	WorkflowTypeInputUpdate                WorkflowType = "input_update"
	WorkflowTypeDeployComponents           WorkflowType = "deploy_components"
	WorkflowTypeTeardownComponent          WorkflowType = "teardown_component"
	WorkflowTypeTeardownComponents         WorkflowType = "teardown_components"
	WorkflowTypeReprovisionSandbox         WorkflowType = "reprovision_sandbox"
	WorkflowTypeDriftRunReprovisionSandbox WorkflowType = "drift_run_reprovision_sandbox"
	WorkflowTypeActionWorkflowRun          WorkflowType = "action_workflow_run"
	WorkflowTypeSyncSecrets                WorkflowType = "sync_secrets"
	WorkflowTypeDriftRun                   WorkflowType = "drift_run"

	// app branches workflows
	WorkflowTypeAppBranchesRun                 WorkflowType = "app_branches_manual_update"
	WorkflowTypeAppBranchesConfigRepoUpdate    WorkflowType = "app_branches_config_repo_update"
	WorkflowTypeAppBranchesComponentRepoUpdate WorkflowType = "app_branches_component_repo_update"
	WorkflowTypeAppBranchConfigUpdate          WorkflowType = "app_branch_config_update"

	// app install sync workflows
	WorkflowTypeAppInstallSync WorkflowType = "app_install_sync"

	// reprovision everything
	WorkflowTypeReprovision WorkflowType = "reprovision"

	// reprovision the install stack only
	WorkflowTypeReprovisionStack WorkflowType = "reprovision_stack"

	// app config builds
	WorkflowTypeAppConfigBuild WorkflowType = "app_config_build"

	// runbooks
	WorkflowTypeRunbookRun WorkflowType = "runbook_run"

	// toggleable components
	WorkflowTypeComponentEnabled  WorkflowType = "component_enabled"
	WorkflowTypeComponentDisabled WorkflowType = "component_disabled"

	WorkflowTypeRecoverHelmRelease WorkflowType = "recover_helm_release"

	WorkflowTypeReconcile WorkflowType = "reconcile"
)

func AllWorkflowTypes() []WorkflowType {
	return []WorkflowType{
		WorkflowTypeProvision,
		WorkflowTypeDeprovision,
		WorkflowTypeDeprovisionSandbox,
		WorkflowTypeManualDeploy,
		WorkflowTypeInputUpdate,
		WorkflowTypeDeployComponents,
		WorkflowTypeTeardownComponent,
		WorkflowTypeTeardownComponents,
		WorkflowTypeReprovisionSandbox,
		WorkflowTypeDriftRunReprovisionSandbox,
		WorkflowTypeActionWorkflowRun,
		WorkflowTypeSyncSecrets,
		WorkflowTypeDriftRun,
		WorkflowTypeAppBranchesRun,
		WorkflowTypeAppBranchesConfigRepoUpdate,
		WorkflowTypeAppBranchesComponentRepoUpdate,
		WorkflowTypeAppBranchConfigUpdate,
		WorkflowTypeAppInstallSync,
		WorkflowTypeReprovision,
		WorkflowTypeReprovisionStack,
		WorkflowTypeAppConfigBuild,
		WorkflowTypeRunbookRun,
		WorkflowTypeComponentEnabled,
		WorkflowTypeComponentDisabled,
		WorkflowTypeRecoverHelmRelease,
		WorkflowTypeReconcile,
	}
}

func (i WorkflowType) DeploymentType() string {
	switch i {
	case WorkflowTypeProvision:
		return "provision"
	case WorkflowTypeManualDeploy,
		WorkflowTypeDriftRun,
		WorkflowTypeDeployComponents,
		WorkflowTypeTeardownComponent,
		WorkflowTypeTeardownComponents,
		WorkflowTypeComponentEnabled,
		WorkflowTypeComponentDisabled,
		WorkflowTypeRecoverHelmRelease:
		return "component_deploy"
	case WorkflowTypeReprovisionSandbox, WorkflowTypeDriftRunReprovisionSandbox:
		return "sandbox_reprovision"
	case WorkflowTypeReprovision:
		return "reprovision"
	case WorkflowTypeReprovisionStack:
		return "stack_update"
	case WorkflowTypeAppBranchConfigUpdate,
		WorkflowTypeAppBranchesRun,
		WorkflowTypeAppBranchesConfigRepoUpdate,
		WorkflowTypeAppBranchesComponentRepoUpdate,
		WorkflowTypeAppInstallSync:
		return "app_branch_update"
	case WorkflowTypeInputUpdate, WorkflowTypeSyncSecrets:
		return "install_config_update"
	case WorkflowTypeDeprovision:
		return "deprovision"
	case WorkflowTypeDeprovisionSandbox:
		return "sandbox_deprovision"
	case WorkflowTypeReconcile:
		return "reconcile"
	default:
		return ""
	}
}

// RequiresLiveInstallRunner reports whether creation must reject the workflow
// while the install runner is offline. App branch config updates are exempt:
// their "runner healthy" step checks the runner once the workflow runs, so an
// offline runner fails that step instead of the whole install group.
func (i WorkflowType) RequiresLiveInstallRunner() bool {
	switch i {
	case WorkflowTypeDeprovision,
		WorkflowTypeDeprovisionSandbox,
		WorkflowTypeManualDeploy,
		WorkflowTypeInputUpdate,
		WorkflowTypeDeployComponents,
		WorkflowTypeTeardownComponent,
		WorkflowTypeTeardownComponents,
		WorkflowTypeReprovisionSandbox,
		WorkflowTypeDriftRunReprovisionSandbox,
		WorkflowTypeActionWorkflowRun,
		WorkflowTypeSyncSecrets,
		WorkflowTypeDriftRun,
		WorkflowTypeRunbookRun,
		WorkflowTypeComponentEnabled,
		WorkflowTypeComponentDisabled,
		WorkflowTypeRecoverHelmRelease,
		WorkflowTypeReconcile:
		return true
	default:
		return false
	}
}

func (i WorkflowType) GeneratesStepsAfterBatchCompletion() bool {
	return i == WorkflowTypeReconcile
}

// RequiresInstallRunner reports whether this workflow type dispatches jobs to
// the install runner and therefore cannot make progress while that runner is
// disabled. Callers must scope it to install-owned workflows: app-owned types
// never reach it, and some of them (app config builds) use the org build
// runner, which this says nothing about.
//
// The default is true: a new install workflow almost certainly needs the
// runner, and defaulting to false would silently let it queue work that can
// never run. WorkflowTypeReprovisionStack is deliberately exempt — applying the
// install stack is the only way a customer flips runner_enabled back to true,
// so blocking it would make disabling the runner a one-way door.
func (i WorkflowType) RequiresInstallRunner() bool {
	return i != WorkflowTypeReprovisionStack
}

type WorkflowMetadataKey string

const (
	WorkflowMetadataKeyWorkflowNameSuffix = "workflow-name-suffix"
	WorkflowMetadataKeyRole               = "role"
	WorkflowMetadataKeyOwnerName          = "owner_name"
	WorkflowMetadataKeyChangedInputValues = "changed_input_values"
	WorkflowMetadataKeyStackOnly          = "stack_only"
	WorkflowMetadataKeyInputsOnly         = "inputs_only"
	WorkflowMetadataKeyStackChanged       = "stack_changed"
	WorkflowMetadataKeyTriggeredByID      = "triggered_by_id"
	WorkflowMetadataKeyResolveDrift       = "resolve_drift"

	// misspelled key written by workflows created before triggered_by_id; remove once none remain in flight.
	workflowMetadataKeyTriggeredByIDLegacy = "triggerred_by_id"
)

// AwaitInstallStackStepName is the install workflow step that waits for a stack
// version run. A stack-changing app branch update defers the runner gate until
// this step has finished, because that apply is what brings the runner back.
const (
	AwaitInstallStackStepName = "await install stack"
	RunnerHealthyStepName     = "runner healthy"
)

// IsStackOnly reports whether this workflow was asked to stop once the install
// stack and runner are up, leaving the sandbox and components unprovisioned so
// inputs can be set first.
func (w *Workflow) IsStackOnly() bool {
	return generics.FromPtrStr(w.Metadata[WorkflowMetadataKeyStackOnly]) == "true"
}

// IsInputsOnly reports whether this workflow should record input values without
// deploying anything against them.
func (w *Workflow) IsInputsOnly() bool {
	return generics.FromPtrStr(w.Metadata[WorkflowMetadataKeyInputsOnly]) == "true"
}

func (w *Workflow) TriggeredByID() (string, bool) {
	for _, key := range []string{WorkflowMetadataKeyTriggeredByID, workflowMetadataKeyTriggeredByIDLegacy} {
		if v, ok := w.Metadata[key]; ok && v != nil {
			return *v, true
		}
	}
	return "", false
}

// IsStackChanged reports whether this app-branch config update includes a stack
// change. That apply can restore a runner that is offline or disabled, so the
// runner gates defer until AwaitInstallStackStepName finishes.
func (w *Workflow) IsStackChanged() bool {
	return w.Type == WorkflowTypeAppBranchConfigUpdate &&
		generics.FromPtrStr(w.Metadata[WorkflowMetadataKeyStackChanged]) == "true"
}

func (i WorkflowType) PastTenseName() string {
	switch i {
	case WorkflowTypeProvision:
		return "Provisioned install"
	case WorkflowTypeReprovision:
		return "Reprovisioned install"
	case WorkflowTypeReprovisionSandbox, WorkflowTypeDriftRunReprovisionSandbox:
		return "Reprovisioned sandbox"
	case WorkflowTypeReprovisionStack:
		return "Reprovisioned stack"
	case WorkflowTypeDeprovision:
		return "Deprovisioned install"
	case WorkflowTypeDeprovisionSandbox:
		return "Deprovisioned sandbox"
	case WorkflowTypeManualDeploy, WorkflowTypeDriftRun:
		return "Deployed to install"
	case WorkflowTypeInputUpdate:
		return "Updated Input"
	case WorkflowTypeTeardownComponent:
		return "Tore down component"
	case WorkflowTypeTeardownComponents:
		return "Tore down all components"
	case WorkflowTypeDeployComponents:
		return "Deployed all components"
	case WorkflowTypeSyncSecrets:
		return "Synced secrets"
	case WorkflowTypeActionWorkflowRun:
		return "Action run"
	case WorkflowTypeAppConfigBuild:
		return "Built app config components"
	case WorkflowTypeRunbookRun:
		return "Runbook run"
	case WorkflowTypeComponentEnabled:
		return "Enabled component"
	case WorkflowTypeComponentDisabled:
		return "Disabled component"
	case WorkflowTypeRecoverHelmRelease:
		return "Recovered Helm release"
	case WorkflowTypeAppBranchesConfigRepoUpdate:
		return "Config repo updated"
	case WorkflowTypeAppBranchesComponentRepoUpdate:
		return "Component repo updated"
	case WorkflowTypeAppBranchConfigUpdate:
		return "Branch config updated"
	case WorkflowTypeReconcile:
		return "Reconciled install"
	default:
	}

	return ""
}

func (i WorkflowType) Name() string {
	switch i {
	case WorkflowTypeProvision:
		return "Provisioning install"
	case WorkflowTypeReprovision:
		return "Reprovisioning install"
	case WorkflowTypeDeprovision:
		return "Deprovisioning install"
	case WorkflowTypeDeprovisionSandbox:
		return "Deprovisioning sandbox"
	case WorkflowTypeManualDeploy, WorkflowTypeDriftRun:
		return "Deploying to install"
	case WorkflowTypeInputUpdate:
		return "Input Update"
	case WorkflowTypeTeardownComponent:
		return "Tearing down component"
	case WorkflowTypeTeardownComponents:
		return "Tearing down all components"
	case WorkflowTypeDeployComponents:
		return "Deploying all components"
	case WorkflowTypeReprovisionSandbox, WorkflowTypeDriftRunReprovisionSandbox:
		return "Reprovisioning sandbox"
	case WorkflowTypeReprovisionStack:
		return "Reprovisioning stack"
	case WorkflowTypeSyncSecrets:
		return "Syncing secrets"
	case WorkflowTypeActionWorkflowRun:
		return "Action run"
	case WorkflowTypeAppConfigBuild:
		return "Building app config components"
	case WorkflowTypeRunbookRun:
		return "Running runbook"
	case WorkflowTypeComponentEnabled:
		return "Enabling component"
	case WorkflowTypeComponentDisabled:
		return "Disabling component"
	case WorkflowTypeRecoverHelmRelease:
		return "Recovering Helm release"
	case WorkflowTypeAppBranchesConfigRepoUpdate:
		return "Config repo update"
	case WorkflowTypeAppBranchesComponentRepoUpdate:
		return "Component repo update"
	case WorkflowTypeAppBranchConfigUpdate:
		return "Branch config update"
	case WorkflowTypeReconcile:
		return "Reconciling install"
	default:
	}

	return ""
}

func (i WorkflowType) Description() string {
	switch i {
	case WorkflowTypeProvision:
		return "Creates a runner stack, waits for it to be applied and then provisions the sandbox and deploys all components."
	case WorkflowTypeReprovision:
		return "Creates a new runner stack, waits for it to be applied and then reprovisions the sandbox and deploys all components."
	case WorkflowTypeReprovisionSandbox, WorkflowTypeDriftRunReprovisionSandbox:
		return "Reprovisions the sandbox and redeploys everything on top of it."
	case WorkflowTypeReprovisionStack:
		return "Creates a new runner stack, waits for it to be applied and then regenerates install state. Optionally redeploys all components."
	case WorkflowTypeDeprovision:
		return "Deprovisions all components, deprovisions the sandbox and then waits for the cloudformation stack to be deleted."
	case WorkflowTypeManualDeploy, WorkflowTypeActionWorkflowRun:
		return "Deploys a single component."
	case WorkflowTypeInputUpdate:
		return "Depending on which input was changed, will reprovision the sandbox and deploy one or all components."
	case WorkflowTypeDeployComponents:
		return "Deploy all components in the order of their dependencies."
	case WorkflowTypeTeardownComponents:
		return "Teardown components in the reverse order of their dependencies."
	case WorkflowTypeSyncSecrets:
		return "Syncing customer secrets into cluster."
	case WorkflowTypeAppConfigBuild:
		return "Builds all components defined in an app config."
	case WorkflowTypeRunbookRun:
		return "Executes an ordered set of deploy and action steps defined in a runbook."
	case WorkflowTypeComponentEnabled:
		return "Enables a toggleable component by deploying it."
	case WorkflowTypeComponentDisabled:
		return "Disables a toggleable component by tearing it down."
	case WorkflowTypeRecoverHelmRelease:
		return "Returns a Helm release left mid-operation to a usable state, so the component can be deployed again. Deploys nothing."
	case WorkflowTypeReconcile:
		return "Deploys drifted resources from a chosen stage onward in dependency order, skipping resources that are in sync."
	}

	return "unknown"
}

// DEPRECATED: this is no longer used, but kept for historical data integrity
type StepErrorBehavior string

const (
	// abort on error
	StepErrorBehaviorAbort StepErrorBehavior = "abort"

	// continue on error
	// DEPRECATED: this is no longer used, but kept for historical data integrity
	// StepErrorBehaviorContinue StepErrorBehavior = "continue"
)

// GenerateStepsResult holds the output of a workflow step generator.
type GenerateStepsResult struct {
	Steps  []*WorkflowStep      `json:"steps"`
	Groups []*WorkflowStepGroup `json:"groups"`
}

// TODO(jm): make install workflows a top level concept called a "workflow", and they belong to either an app or an
// install.
//
// We start with this to make it easier to iterate on them, for now.
type Workflow struct {
	ID          string                `gorm:"primary_key;check:id_checker,char_length(id)=26" json:"id,omitzero" temporaljson:"id,omitzero,omitempty"`
	CreatedByID string                `json:"created_by_id,omitzero" gorm:"not null;default:null" temporaljson:"created_by_id,omitzero,omitempty"`
	CreatedBy   Account               `json:"created_by" temporaljson:"created_by,omitzero,omitempty"`
	CreatedAt   time.Time             `json:"created_at,omitzero" gorm:"notnull" temporaljson:"created_at,omitzero,omitempty"`
	UpdatedAt   time.Time             `json:"updated_at,omitzero" gorm:"notnull" temporaljson:"updated_at,omitzero,omitempty"`
	DeletedAt   soft_delete.DeletedAt `json:"-" temporaljson:"deleted_at,omitzero,omitempty"`

	OwnerID   string `json:"owner_id,omitzero" gorm:"type:text;check:owner_id_checker,char_length(id)=26" temporaljson:"owner_id,omitzero,omitempty"`
	OwnerType string `json:"owner_type,omitzero" gorm:"type:text;" temporaljson:"owner_type,omitzero,omitempty"`
	// OwnerName is a derived, non-persisted convenience field. It is
	// populated by activities that need a human-readable owner label
	// (e.g. workflow lifecycle webhooks) via a small switch on OwnerType
	// — see PkgWorkflowsFlowGetFlow. Empty unless the loading path
	// explicitly fills it.
	OwnerName string `json:"owner_name,omitzero" gorm:"-" temporaljson:"owner_name,omitzero,omitempty"`

	// used for RLS
	OrgID string `json:"org_id,omitzero" gorm:"notnull" swaggerignore:"true" temporaljson:"org_id,omitzero,omitempty"`
	Org   Org    `json:"-" faker:"-" temporaljson:"org,omitzero,omitempty"`

	Type     WorkflowType    `json:"type,omitzero" gorm:"not null;default null" temporaljson:"type,omitzero,omitempty"`
	Metadata pgtype.Hstore   `json:"metadata,omitzero" gorm:"type:hstore" swaggertype:"object,string" temporaljson:"metadata,omitzero,omitempty"`
	Status   CompositeStatus `json:"status,omitzero" temporaljson:"status,omitzero,omitempty"`

	Role string `json:"role,omitzero,omitempty" temporaljson:"role" gorm:"column:role"`

	// DEPRECATED: for now we always abort on step errors
	StepErrorBehavior StepErrorBehavior `json:"step_error_behavior,omitzero" temporaljson:"step_error_behavior,omitzero,omitempty" swaggertype:"string"`

	ApprovalOption InstallApprovalOption `json:"approval_option,omitzero" gorm:"default 'prompt'" temporaljson:"approval_option,omitzero,omitempty"`

	PlanOnly bool `json:"plan_only"`

	// GenerateStepsSignal is an optional queue signal that generates workflow steps.
	// When set, the conductor enqueues this signal and calls its "FetchSteps" update
	// handler instead of using the hardcoded Generators map.
	GenerateStepsSignal *signaldb.SignalData `json:"generate_steps_signal,omitempty" gorm:"type:jsonb"`

	// ResultDirective is set by the currently executing group signal to communicate
	// the group outcome back to the flow signal. Values: continue, stop, retry-group,
	// skip-group, await-approval.
	ResultDirective string `json:"result_directive,omitzero" gorm:"type:text;default:''" temporaljson:"result_directive,omitzero,omitempty"`

	StartedAt  time.Time `json:"started_at,omitzero" gorm:"default:null" temporaljson:"started_at,omitzero,omitempty"`
	FinishedAt time.Time `json:"finished_at,omitzero" gorm:"default:null" temporaljson:"finished_at,omitzero,omitempty"`
	Finished   bool      `json:"finished,omitzero" gorm:"-" temporaljson:"finished,omitzero,omitempty"`

	// step groups represent logical groupings of steps within the workflow
	StepGroups []WorkflowStepGroup `json:"step_groups,omitzero" gorm:"foreignKey:WorkflowID;constraint:OnDelete:CASCADE;" temporaljson:"step_groups,omitzero,omitempty"`

	// steps represent each piece of the workflow
	Steps []WorkflowStep `json:"steps,omitzero" gorm:"foreignKey:InstallWorkflowID;constraint:OnDelete:CASCADE;" temporaljson:"steps,omitzero,omitempty"`
	// Name is the human-readable workflow title shown in the UI (e.g.
	// "Deploying to install (rds_cluster_temporal)"). Populated by
	// BeforeSave via computeWorkflowName — callers that mutate Type,
	// Metadata, or FinishedAt must go through GORM (Save / struct-based
	// Updates) so the hook fires.
	Name string `json:"name,omitzero" gorm:"column:name;index" temporaljson:"name,omitzero,omitempty"`

	ExecutionTime time.Duration `json:"execution_time,omitzero" gorm:"-" swaggertype:"primitive,integer" temporaljson:"execution_time,omitzero,omitempty"`

	InstallSandboxRuns        []InstallSandboxRun        `json:"install_sandbox_runs,omitzero" gorm:"foreignKey:InstallWorkflowID;constraint:OnDelete:CASCADE;" temporaljson:"install_sandbox_runs,omitzero,omitempty"`
	InstallDeploys            []InstallDeploy            `json:"install_deploys,omitzero" gorm:"foreignKey:InstallWorkflowID;constraint:OnDelete:CASCADE;" temporaljson:"install_deploys,omitzero,omitempty"`
	InstallActionWorkflowRuns []InstallActionWorkflowRun `json:"install_action_workflow_runs,omitzero" gorm:"foreignKey:InstallWorkflowID;constraint:OnDelete:CASCADE;" temporaljson:"install_action_runs,omitzero,omitempty"`
	AppBranchRuns             []AppBranchRun             `json:"app_branch_runs,omitzero" gorm:"foreignKey:WorkflowID;constraint:OnDelete:CASCADE;" temporaljson:"app_branch_runs,omitzero,omitempty"`
	WorkflowRuns              []WorkflowRun              `json:"workflow_runs,omitzero" gorm:"foreignKey:WorkflowID;constraint:OnDelete:CASCADE;" temporaljson:"workflow_runs,omitzero,omitempty"`

	Links map[string]any `json:"links,omitzero,omitempty" temporaljson:"-" gorm:"-"`

	Request          *WorkflowRequest `json:"-" gorm:"column:request;type:jsonb;serializer:json" swaggerignore:"true" temporaljson:"request,omitzero,omitempty"`
	ReconcileCycleID string           `json:"-" gorm:"default:null;<-:create" temporaljson:"-"`
	CycleSequence    int              `json:"-" gorm:"default:null;<-:create" temporaljson:"-"`
}

type WorkflowRequest struct {
	RequestID         string                 `json:"request_id" temporaljson:"request_id"`
	RequestHash       string                 `json:"request_hash" temporaljson:"request_hash"`
	PinnedAppConfigID string                 `json:"pinned_app_config_id" temporaljson:"pinned_app_config_id"`
	DriftResolution   *DriftResolutionTarget `json:"drift_resolution,omitempty" temporaljson:"drift_resolution,omitempty"`
	Reconcile         *ReconcileTarget       `json:"reconcile,omitempty" temporaljson:"reconcile,omitempty"`
}

type InstallReconcileCycle struct {
	ID                string `gorm:"primaryKey"`
	OrgID             string `gorm:"not null;<-:create"`
	InstallID         string `gorm:"not null;<-:create"`
	AppConfigID       string `gorm:"default:null;<-:create"`
	ReconcileTarget   `gorm:"embedded"`
	CreatedAt         time.Time         `gorm:"not null;<-:create"`
	Incoming          []ReconcileSource `gorm:"type:jsonb;serializer:json"`
	IncomingTruncated bool
	FollowUpRequested bool

	Org              *Org                   `json:"-" faker:"-" gorm:"constraint:install_reconcile_cycles_org_id_fkey,"`
	Install          *Install               `json:"-" faker:"-" gorm:"constraint:install_reconcile_cycles_install_id_fkey,OnDelete:CASCADE"`
	AppConfig        *AppConfig             `json:"-" faker:"-" gorm:"constraint:install_reconcile_cycles_app_config_id_fkey,"`
	Inputs           *InstallInputs         `json:"-" faker:"-" gorm:"foreignKey:InputsID;constraint:install_reconcile_cycles_install_inputs_id_fkey,"`
	AppBranchRun     *AppBranchRun          `json:"-" faker:"-" gorm:"constraint:install_reconcile_cycles_app_branch_run_id_fkey,"`
	RequestedBy      *Account               `json:"-" faker:"-" gorm:"constraint:install_reconcile_cycles_requested_by_id_fkey,"`
	PredecessorCycle *InstallReconcileCycle `json:"-" faker:"-" gorm:"belongsTo:InstallReconcileCycle;foreignKey:PredecessorCycleID;constraint:install_reconcile_cycles_predecessor_cycle_id_fkey,"`
}

func (*InstallReconcileCycle) Indexes(*gorm.DB) []migrations.Index {
	return []migrations.Index{
		{
			Name:         "install_reconcile_cycles_id_org_id_install_id_key",
			Columns:      []string{"id", "org_id", "install_id"},
			UniqueValue:  sql.NullBool{Bool: true, Valid: true},
			Concurrently: true,
		},
		{
			Name:         "idx_reconcile_successor",
			Columns:      []string{"predecessor_cycle_id"},
			UniqueValue:  sql.NullBool{Bool: true, Valid: true},
			Option:       "WHERE predecessor_cycle_id IS NOT NULL",
			Concurrently: true,
		},
		{
			Name:         "idx_reconcile_history",
			Columns:      []string{"org_id", "install_id", "created_at DESC", "id DESC"},
			Concurrently: true,
		},
	}
}

type ReconcileTarget struct {
	Stage              int                `json:"stage" gorm:"column:start_stage;<-:create"`
	ResourceIDs        []string           `json:"resource_ids" gorm:"type:jsonb;serializer:json;<-:create"`
	InputsID           string             `json:"inputs_id,omitempty" gorm:"column:install_inputs_id;default:null;<-:create"`
	AppBranchRunID     string             `json:"app_branch_run_id,omitempty" gorm:"default:null;<-:create"`
	Trigger            string             `json:"trigger,omitempty" gorm:"column:mode;<-:create"`
	DriftKind          string             `json:"drift_kind,omitempty" gorm:"<-:create"`
	StartReason        string             `json:"start_reason,omitempty" gorm:"<-:create"`
	RequestedByID      string             `json:"requested_by_id,omitempty" gorm:"default:null;<-:create"`
	PredecessorCycleID string             `json:"predecessor_cycle_id,omitempty" gorm:"default:null;<-:create"`
	Evidence           *ReconcileEvidence `json:"evidence,omitempty" gorm:"type:jsonb;serializer:json;<-:create"`
}

type ReconcileEvidence struct {
	Freezes          []ReconcileFreezeExclusion `json:"freezes,omitempty"`
	Sources          []ReconcileSource          `json:"sources,omitempty"`
	SourcesTruncated bool                       `json:"sources_truncated,omitempty"`
	Resources        []ReconcileResourceDrift   `json:"resources"`
}

type ReconcileFreezeExclusion struct {
	FreezeID  string            `json:"freeze_id"`
	Origin    string            `json:"origin"`
	Reason    string            `json:"reason,omitempty"`
	Resources map[string]string `json:"resources"`
}

type ReconcileSource struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type ReconcileResourceDrift struct {
	ResourceID      string            `json:"resource_id"`
	ResourceName    string            `json:"resource_name,omitempty"`
	Stage           int               `json:"stage"`
	Causes          []string          `json:"causes,omitempty"`
	AppliedDeployID string            `json:"applied_deploy_id,omitempty"`
	ExpectedBuildID string            `json:"expected_build_id,omitempty"`
	DriftCheckID    string            `json:"drift_check_id,omitempty"`
	InputNames      []string          `json:"input_names,omitempty"`
	OutputNames     []string          `json:"output_names,omitempty"`
	OutputDeployIDs map[string]string `json:"output_deploy_ids,omitempty"`
}

type DriftResolutionTarget struct {
	ResourceID       string     `json:"resource_id"`
	Kind             string     `json:"kind"`
	ComponentID      string     `json:"component_id,omitempty"`
	AppConfigID      string     `json:"app_config_id"`
	BuildAppConfigID string     `json:"build_app_config_id,omitempty"`
	BuildID          string     `json:"build_id,omitempty"`
	InputNames       []string   `json:"input_names"`
	InputsDigest     string     `json:"inputs_digest"`
	AppliedByID      string     `json:"applied_by_id"`
	AppliedAt        *time.Time `json:"applied_at"`
	ApplyStepID      string     `json:"apply_step_id,omitempty"`
}

func (i *Workflow) TableName() string {
	// Workflows used to be called InstallWorkflows
	return "install_workflows"
}

func (i *Workflow) BeforeCreate(tx *gorm.DB) error {
	if i.ID == "" {
		i.ID = domains.NewWorkflowID()
	}

	i.CreatedByID = createdByIDFromContext(tx.Statement.Context)
	i.OrgID = orgIDFromContext(tx.Statement.Context)

	return nil
}

// BeforeSave keeps install_workflows.name in sync with computeWorkflowName.
// Callers that mutate type, metadata, or finished_at must pass a fully
// populated struct (load-then-Save) so this hook can see the post-update
// state. Partial Updates(map / struct-with-only-finished_at) and raw SQL
// bypass the hook's view and will leave name stale.
func (i *Workflow) BeforeSave(tx *gorm.DB) error {
	i.Name = computeWorkflowName(i)
	return nil
}

func (w *Workflow) Migrations() []migrations.Migration {
	return []migrations.Migration{{
		Name: "install-workflows-reconcile-constraints",
		Fn: func(ctx context.Context, db *gorm.DB) error {
			db = db.WithContext(ctx)
			if db.Migrator().HasConstraint(w, "reconcile_sequence_pair") {
				return nil
			}
			return db.Exec(`ALTER TABLE install_workflows
  ADD FOREIGN KEY (reconcile_cycle_id, org_id, owner_id) REFERENCES install_reconcile_cycles(id, org_id, install_id) NOT VALID,
  ADD CONSTRAINT reconcile_sequence_pair CHECK ((reconcile_cycle_id IS NULL AND cycle_sequence IS NULL) OR
    (type = 'reconcile' AND owner_type = 'installs' AND reconcile_cycle_id IS NOT NULL AND cycle_sequence IS NOT NULL AND cycle_sequence > 0)) NOT VALID`).Error
		},
	}}
}

func (i *Workflow) Indexes(db *gorm.DB) []migrations.Index {
	return []migrations.Index{
		{
			Name:         "idx_reconcile_active_install",
			Columns:      []string{"owner_id"},
			UniqueValue:  sql.NullBool{Bool: true, Valid: true},
			Option:       "WHERE type = 'reconcile' AND owner_type = 'installs' AND deleted_at = 0 AND finished_at IS NULL AND (status->>'status') NOT IN ('success','cancelled')",
			Concurrently: true,
		},
		{
			Name:         "idx_reconcile_sequence",
			Columns:      []string{"reconcile_cycle_id", "cycle_sequence"},
			UniqueValue:  sql.NullBool{Bool: true, Valid: true},
			Option:       "WHERE reconcile_cycle_id IS NOT NULL",
			Concurrently: true,
		},
		{
			Name: "idx_install_workflows_owner",
			Columns: []string{
				"owner_id",
				"created_at DESC",
			},
		},
		{
			Name: "idx_install_workflows_owner_type_created_at",
			Columns: []string{
				"owner_id",
				"type",
				"created_at DESC",
			},
		},
		{
			Name: "idx_install_workflows_owner_status_created_at",
			Columns: []string{
				"owner_id",
				"(status->>'status')",
				"created_at DESC",
			},
		},
		{
			Name: indexes.Name(db, &Workflow{}, "org_id"),
			Columns: []string{
				"org_id",
			},
		},
		{
			Name: "idx_install_workflows_org_created_at",
			Columns: []string{
				"org_id",
				"created_at DESC",
			},
		},
		{
			Name:         "idx_install_workflows_org_active_created_at",
			Columns:      []string{"org_id", "created_at DESC"},
			Option:       "WHERE deleted_at = 0 AND finished_at IS NULL AND (status->>'status') NOT IN ('cancelled', 'error', 'success')",
			Concurrently: true,
		},
		{
			// admin fleet-wide sweeps for workflows stuck in a given status
			Name: "idx_install_workflows_status_created_at",
			Columns: []string{
				"(status->>'status')",
				"created_at DESC",
			},
		},
		{
			Name: "idx_install_workflows_active_prompt",
			Columns: []string{
				"org_id",
			},
			Option: "WHERE finished_at IS NULL AND deleted_at = 0 AND approval_option = 'prompt'",
		},
		{
			Name: "idx_install_workflows_request_id",
			Columns: []string{
				"org_id",
				"owner_id",
				"type",
				"(request->>'request_id')",
			},
			UniqueValue: sql.NullBool{Bool: true, Valid: true},
			Option:      "WHERE deleted_at = 0 AND request->>'request_id' IS NOT NULL",
		},
		{
			Name: "idx_install_workflows_provision_request_lookup",
			Columns: []string{
				"org_id",
				"type",
				"(request->>'request_id')",
			},
			Option: "WHERE deleted_at = 0 AND type = 'provision' AND request->>'request_id' IS NOT NULL",
		},
	}
}

func (r *Workflow) AfterQuery(tx *gorm.DB) error {
	r.Links = links.InstallWorkflowLinks(tx.Statement.Context, r.ID)

	r.ExecutionTime = generics.GetTimeDuration(r.StartedAt, r.FinishedAt)
	r.Finished = !r.FinishedAt.IsZero()

	return nil
}
