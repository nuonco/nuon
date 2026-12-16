package syncstatus

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/appconfiggraph"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/compositeerrors"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/views"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/viewsql"
)

type InstallResourceSyncStatusResourceKind string // @name service.InstallResourceSyncStatusResourceKind

const (
	InstallResourceSyncStatusResourceKindComponent InstallResourceSyncStatusResourceKind = "component"
	InstallResourceSyncStatusResourceKindImage     InstallResourceSyncStatusResourceKind = "image"
	InstallResourceSyncStatusResourceKindSandbox   InstallResourceSyncStatusResourceKind = "sandbox"
	InstallResourceSyncStatusResourceKindStack     InstallResourceSyncStatusResourceKind = "stack"
)

type InstallResourceSyncStatusCategory string // @name service.InstallResourceSyncStatusCategory

const (
	InstallResourceSyncStatusCategoryChangesNotApplied  InstallResourceSyncStatusCategory = "changes-not-applied"
	InstallResourceSyncStatusCategoryStateDriftDetected InstallResourceSyncStatusCategory = "state-drift-detected"
	InstallResourceSyncStatusCategoryInSync             InstallResourceSyncStatusCategory = "in-sync"
	InstallResourceSyncStatusCategoryUnknown            InstallResourceSyncStatusCategory = "unknown"
	InstallResourceSyncStatusCategoryDisabled           InstallResourceSyncStatusCategory = "disabled"
	InstallResourceSyncStatusCategoryTornDown           InstallResourceSyncStatusCategory = "torn-down"
)

type InstallResourceSyncStatusStackVersionSource string // @name service.InstallResourceSyncStatusStackVersionSource

const (
	InstallResourceSyncStatusStackVersionSourceRecorded InstallResourceSyncStatusStackVersionSource = "recorded"
	InstallResourceSyncStatusStackVersionSourceInferred InstallResourceSyncStatusStackVersionSource = "inferred"
)

type InstallResourceSyncStatusStack struct {
	DesiredVersionID     string                                      `json:"desired_version_id,omitempty"`
	DesiredVersionStatus string                                      `json:"desired_version_status,omitempty"`
	AppliedVersionID     string                                      `json:"applied_version_id,omitempty"`
	AppliedVersionSource InstallResourceSyncStatusStackVersionSource `json:"applied_version_source,omitempty"`
} // @name service.InstallResourceSyncStatusStack

type InstallResourceSyncStatusOrigin struct {
	WorkflowID   string                 `json:"workflow_id,omitempty"`
	WorkflowType app.WorkflowType       `json:"workflow_type,omitempty"`
	Run          *InstallOverviewCommit `json:"run,omitempty"`
} // @name service.InstallResourceSyncStatusOrigin

type InstallResourceSyncStatusAttempt struct {
	ID         string                 `json:"id"`
	Status     string                 `json:"status"`
	CreatedAt  time.Time              `json:"created_at"`
	WorkflowID string                 `json:"workflow_id,omitempty"`
	Type       app.WorkflowType       `json:"type,omitempty"`
	BranchRun  *InstallOverviewCommit `json:"branch_run,omitempty"`

	runID string
} // @name service.InstallResourceSyncStatusAttempt

type InstallResourceSyncStatusExplanation struct {
	Summary    string `json:"summary"`
	Status     string `json:"status,omitempty"`
	WorkflowID string `json:"workflow_id,omitempty"`
	StepID     string `json:"step_id,omitempty"`
} // @name service.InstallResourceSyncStatusExplanation

type InstallResourceSyncStatusOpenDeployment struct {
	ID        string           `json:"id"`
	Status    string           `json:"status"`
	CreatedAt time.Time        `json:"created_at"`
	Type      app.WorkflowType `json:"type,omitempty"`
} // @name service.InstallResourceSyncStatusOpenDeployment

type InstallResourceSyncStatusPlan struct {
	WorkflowID     string                       `json:"workflow_id"`
	StepID         string                       `json:"step_id"`
	ApprovalID     string                       `json:"approval_id"`
	OwnerID        string                       `json:"owner_id"`
	OwnerType      string                       `json:"owner_type"`
	Type           app.WorkflowStepApprovalType `json:"type"`
	PlanOnly       bool                         `json:"plan_only"`
	CreatedAt      time.Time                    `json:"created_at"`
	ChangesCreate  int                          `json:"changes_create"`
	ChangesUpdate  int                          `json:"changes_update"`
	ChangesDelete  int                          `json:"changes_delete"`
	ChangesReplace int                          `json:"changes_replace"`
	ChangesNoop    int                          `json:"changes_noop"`
} // @name service.InstallResourceSyncStatusPlan

type InstallResourceSyncStatusResource struct {
	ID                string                                            `json:"id"`
	Kind              InstallResourceSyncStatusResourceKind             `json:"kind"`
	Name              string                                            `json:"name"`
	ComponentID       string                                            `json:"component_id,omitempty"`
	ComponentType     app.ComponentType                                 `json:"component_type,omitempty" swaggertype:"string"`
	Status            string                                            `json:"status"`
	Category          InstallResourceSyncStatusCategory                 `json:"category"`
	DriftCauses       []string                                          `json:"drift_causes,omitempty"`
	Reason            string                                            `json:"reason,omitempty"`
	ExpectedBuildID   string                                            `json:"expected_build_id,omitempty"`
	AppliedBuildID    string                                            `json:"applied_build_id,omitempty"`
	AppliedDeployID   string                                            `json:"applied_deploy_id,omitempty"`
	AppliedDeployAt   *time.Time                                        `json:"applied_deploy_at,omitempty"`
	ExpectedConfigID  string                                            `json:"expected_config_id,omitempty"`
	AppliedConfigID   string                                            `json:"applied_config_id,omitempty"`
	AppliedBy         *InstallResourceSyncStatusOrigin                  `json:"applied_by,omitempty"`
	OpenDeployment    *InstallResourceSyncStatusOpenDeployment          `json:"open_deployment,omitempty"`
	Plan              *InstallResourceSyncStatusPlan                    `json:"plan,omitempty"`
	LastAttempt       *InstallResourceSyncStatusAttempt                 `json:"last_attempt,omitempty"`
	NewerBranchRuns   *int                                              `json:"newer_branch_runs,omitempty" extensions:"x-nullable"`
	PendingBranchRuns []*InstallOverviewCommit                          `json:"pending_branch_runs,omitempty"`
	Explanation       *InstallResourceSyncStatusExplanation             `json:"explanation,omitempty"`
	Stack             *InstallResourceSyncStatusStack                   `json:"stack,omitempty"`
	InputsState       string                                            `json:"inputs_state,omitempty"`
	ChangedInputs     map[string]InstallResourceSyncStatusChangedInput  `json:"changed_inputs,omitempty"`
	OutputsState      string                                            `json:"outputs_state,omitempty"`
	ChangedOutputs    map[string]InstallResourceSyncStatusChangedOutput `json:"changed_outputs,omitempty"`

	appliedAt         *time.Time
	inferredConfig    bool
	appliedWorkflowID string
	appliedWorkflow   app.WorkflowType
	appliedRunID      string
	inputsDiffer      bool
	inputsUnknown     bool
} // @name service.InstallResourceSyncStatusResource

type InstallResourceSyncStatusChangedInput struct {
	Old string `json:"old"`
	New string `json:"new"`
} // @name service.InstallResourceSyncStatusChangedInput

type InstallResourceSyncStatusChangedOutput struct {
	Old               any    `json:"old"`
	New               any    `json:"new"`
	OldPresent        bool   `json:"old_present"`
	NewPresent        bool   `json:"new_present"`
	Masked            bool   `json:"masked"`
	SourceComponentID string `json:"source_component_id,omitempty"`
	SourceDeployID    string `json:"source_deploy_id,omitempty"`
}

type InstallResourceSyncStatus struct {
	Error     string                              `json:"error,omitempty"`
	Resources []InstallResourceSyncStatusResource `json:"resources"`
} // @name service.InstallResourceSyncStatus

type syncStatusDeploy struct {
	app.InstallDeploy
	PersistedStatus app.InstallDeployStatus `gorm:"column:persisted_status;->"`
}

func (syncStatusDeploy) TableName() string {
	return "install_deploys"
}

type installResourceSyncStatusState struct {
	summary         bool
	install         *app.Install
	components      []app.InstallComponent
	targets         map[string]*installhelpers.ComponentTarget
	enablement      *appconfiggraph.ComponentEnablementResolver
	appliedDeploys  map[string]*app.InstallDeploy
	sync            map[string]*resourceSync
	lastDeploys     map[string]*syncStatusDeploy
	driftChecks     map[string]*app.InstallDeploy
	sandbox         *app.InstallSandbox
	lastSandboxRun  *app.InstallSandboxRun
	sandboxCheck    *app.InstallSandboxRun
	appliedSandbox  *app.InstallSandboxRun
	expectedSandbox *app.AppSandboxConfig
	stack           *app.InstallStack
	stackSync       resourceSync
	stackWorkflow   *app.Workflow
	inputs          *app.InstallInputs
	appConfigs      map[string]*app.AppConfig
	inputDrift      map[string]*app.InputsDrift

	appliedBuilds         map[string]*app.ComponentBuild
	consumedBuilds        map[string]*app.ComponentBuild
	consumedSandboxBuilds map[string]*app.AppSandboxBuild
	appliedSandboxBuild   *app.AppSandboxBuild
	appliedSandboxConfig  *app.AppSandboxConfig
	sandboxSync           resourceSync
	sandboxPinInvalid     bool
	sandboxChanged        bool
	stackDiff             bool
	stackChanged          bool
	stackErr              error
}

type stateRead struct {
	summary, stackDiff bool
	pinned             *app.ReconcileTarget
}

func (s *Helpers) loadInstallResourceSyncStatusState(ctx context.Context, install *app.Install, opts stateRead) (*installResourceSyncStatusState, error) {
	st := &installResourceSyncStatusState{install: install, summary: opts.summary, stackDiff: opts.stackDiff}

	if err := s.db.WithContext(ctx).
		Preload("Component").
		Where(app.InstallComponent{InstallID: install.ID, OrgID: install.OrgID}).
		Order("created_at ASC").
		Find(&st.components).Error; err != nil {
		return nil, fmt.Errorf("unable to list install components: %w", err)
	}

	targets, err := s.installs.EffectiveComponentTargetConfigs(ctx, install.AppConfigID)
	if err != nil {
		return nil, err
	}
	st.targets = targets

	var enabledInputs map[string]*string
	var inputs *app.InstallInputs
	if opts.pinned == nil {
		inputs, err = s.installs.LatestInstallInputs(ctx, install.ID)
		if err != nil && !isNotFound(err) {
			return nil, err
		}
	} else if id := opts.pinned.InputsID; id != "" {
		inputs = &app.InstallInputs{}
		if err := s.db.WithContext(ctx).Where(app.InstallInputs{InstallID: install.ID, ID: id}).First(inputs).Error; err != nil {
			return nil, err
		}
	}
	if inputs != nil {
		enabledInputs = inputs.Values
	}
	st.inputs = inputs

	columns := []string{
		"resource_id", "resource_type", "expected_artifact_id", "attempt_id", "drift_check_id",
		"attempt_workflow_id", "live_id", "live_config_id", "live_source", "live_state", "live_matches_expected",
	}
	view := app.InstallResourceStateView
	if opts.summary {
		view = views.CurrentViewName(s.db, &app.DriftedObject{})
		columns = append(columns, "inputs_drift", "outputs_drift")
	}
	var rows []resourceSync
	resourceQuery := s.db.WithContext(ctx).
		Table(view).
		Select(columns).
		Where(app.DriftedObject{InstallID: install.ID, OrgID: install.OrgID})
	const pinnedInstall = `WITH installs AS (SELECT id, org_id, deleted_at, ?::text AS app_config_id FROM installs WHERE id = ? AND org_id = ?)`
	if opts.pinned != nil {
		resourceQuery = s.db.WithContext(ctx).Raw(pinnedInstall+` SELECT `+strings.Join(columns, ",")+` FROM (`+viewsql.InstallResourceStateViewV1+`) r WHERE resource_type <> 'install_stack'`, install.AppConfigID, install.ID, install.OrgID)
	}
	if err := resourceQuery.Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("unable to get resource sync state: %w", err)
	}
	st.sync = make(map[string]*resourceSync, len(rows))
	deployIDs := make([]string, 0, 2*len(rows))
	for i := range rows {
		row := &rows[i]
		st.sync[row.ResourceID] = row
		switch row.ResourceType {
		case app.DriftedObjectResourceTypeInstallComponent:
			deployIDs = append(deployIDs, row.AttemptID, row.DriftCheckID)
		case app.DriftedObjectResourceTypeInstallSandbox:
			st.sandboxSync = *row
		case app.DriftedObjectResourceTypeInstallStack:
			st.stackSync = *row
		}
	}
	var deploys []syncStatusDeploy
	if err := s.db.WithContext(ctx).
		Select("*, status AS persisted_status").
		Preload("InstallWorkflow", func(db *gorm.DB) *gorm.DB {
			return db.Select("id", "type", "status", "created_at", "metadata")
		}).
		Where("id IN ?", slices.DeleteFunc(deployIDs, func(id string) bool { return id == "" })).
		Find(&deploys).Error; err != nil {
		return nil, fmt.Errorf("unable to get latest install deploys: %w", err)
	}
	deploysByID := make(map[string]*syncStatusDeploy, len(deploys))
	for i := range deploys {
		deploysByID[deploys[i].ID] = &deploys[i]
	}
	st.lastDeploys = make(map[string]*syncStatusDeploy, len(rows))
	st.driftChecks = make(map[string]*app.InstallDeploy, len(rows))
	for icID, row := range st.sync {
		if row.ResourceType != app.DriftedObjectResourceTypeInstallComponent {
			continue
		}
		if d := deploysByID[row.AttemptID]; d != nil {
			st.lastDeploys[icID] = d
		}
		if d := deploysByID[row.DriftCheckID]; d != nil {
			st.driftChecks[icID] = &d.InstallDeploy
		}
	}

	buildIDs := make([]string, 0, len(st.components))
	liveIDs := make([]string, 0, len(st.components))
	for i := range st.components {
		row := st.sync[st.components[i].ID]
		if row == nil {
			continue
		}
		if st.targets[st.components[i].ComponentID] != nil && row.ExpectedArtifactID != "" {
			buildIDs = append(buildIDs, row.ExpectedArtifactID)
		}
		if row.LiveID != "" {
			liveIDs = append(liveIDs, row.LiveID)
		}
	}
	builds, err := s.installs.ComponentBuildsWithConfigs(ctx, buildIDs)
	if err != nil {
		return nil, err
	}
	for i := range st.components {
		row := st.sync[st.components[i].ID]
		if row == nil || row.ExpectedArtifactID == "" {
			continue
		}
		if target := st.targets[st.components[i].ComponentID]; target != nil {
			target.Build = builds[row.ExpectedArtifactID]
		}
	}

	configIDs := []string{install.AppConfigID}
	for _, target := range targets {
		if target.Build != nil {
			configIDs = append(configIDs, target.Build.ComponentConfigConnection.AppConfigID)
		}
	}
	var appConfigs []app.AppConfig
	if err := s.db.WithContext(ctx).Scopes(scopes.WithDisableViews).Select("id").
		Preload("InputConfig.AppInputs").
		Where("id IN ?", configIDs).Find(&appConfigs).Error; err != nil {
		return nil, fmt.Errorf("unable to get sync status input defaults: %w", err)
	}
	st.appConfigs = make(map[string]*app.AppConfig, len(appConfigs))
	for i := range appConfigs {
		st.appConfigs[appConfigs[i].ID] = &appConfigs[i]
	}
	configs := make(map[string]*app.ComponentConfigConnection, len(targets))
	for id, target := range targets {
		configs[id] = target.Config
	}
	st.enablement = appconfiggraph.NewComponentEnablementResolver(configs, enabledInputs)

	st.appliedDeploys, err = s.installs.AppliedInstallDeploysByIDs(ctx, liveIDs)
	if err != nil {
		return nil, err
	}

	var sandbox app.InstallSandbox
	err = s.db.WithContext(ctx).
		Where(app.InstallSandbox{InstallID: install.ID, OrgID: install.OrgID}).
		First(&sandbox).Error
	if err != nil && !isNotFound(err) {
		return nil, fmt.Errorf("unable to get install sandbox: %w", err)
	}
	if err == nil {
		st.sandbox = &sandbox
		st.appliedSandbox, err = s.installs.AppliedInstallSandboxRun(ctx, &sandbox)
		if err != nil {
			return nil, err
		}
		if st.lastSandboxRun, err = s.latestSandboxRun(ctx, sandbox.ID, false); err != nil {
			return nil, err
		}
		if st.sandboxCheck, err = s.latestSandboxRun(ctx, sandbox.ID, true); err != nil {
			return nil, err
		}
		if install.AppConfigID != "" {
			var cfg app.AppSandboxConfig
			err = s.db.WithContext(ctx).
				Where(app.AppSandboxConfig{AppConfigID: install.AppConfigID}).
				Order("created_at DESC").
				First(&cfg).Error
			if err != nil && !isNotFound(err) {
				return nil, fmt.Errorf("unable to get app sandbox config: %w", err)
			}
			if err == nil {
				st.expectedSandbox = &cfg
			}
		}
	}

	if opts.pinned == nil {
		var stack app.InstallStack
		err = s.db.WithContext(ctx).
			Where(app.InstallStack{InstallID: install.ID, OrgID: install.OrgID}).
			First(&stack).Error
		if err != nil && !isNotFound(err) {
			return nil, fmt.Errorf("unable to get install stack: %w", err)
		}
		if err == nil {
			st.stack = &stack
			row := st.stackSync
			if row.ExpectedArtifactID != "" {
				var version app.InstallStackVersion
				if err := s.db.WithContext(ctx).
					Select("id", "status").
					Where(app.InstallStackVersion{ID: row.ExpectedArtifactID}).
					First(&version).Error; err != nil {
					return nil, fmt.Errorf("unable to get desired install stack version: %w", err)
				}
				row.ExpectedArtifactStatus = string(version.Status.Status)
			}
			st.stackSync = row
			if row.AttemptWorkflowID != "" {
				if st.stackWorkflow, err = s.stackVersionWorkflow(ctx, row.AttemptWorkflowID); err != nil {
					return nil, err
				}
			}
		}

	}
	if !opts.summary {
		var inputRows []app.InputsDrift
		inputQuery := s.db.WithContext(ctx).Table(app.InputsDriftView).Where(app.InputsDrift{InstallID: install.ID, OrgID: install.OrgID})
		if opts.pinned != nil {
			inputQuery = s.db.WithContext(ctx).Raw(pinnedInstall+`, install_inputs AS (SELECT * FROM install_inputs WHERE install_id = ? AND id = ?) SELECT * FROM (`+viewsql.InputsDriftViewV1+`) d`, install.AppConfigID, install.ID, install.OrgID, install.ID, opts.pinned.InputsID)
		}
		if err := inputQuery.Scan(&inputRows).Error; err != nil {
			return nil, fmt.Errorf("unable to get install input comparison: %w", err)
		}
		st.inputDrift = make(map[string]*app.InputsDrift, len(inputRows))
		for i := range inputRows {
			st.inputDrift[inputRows[i].ResourceID] = &inputRows[i]
		}
	}

	if err := s.loadDependencyState(ctx, st); err != nil {
		return nil, err
	}

	return st, nil
}

func (st *installResourceSyncStatusState) componentEnabled(target *installhelpers.ComponentTarget) bool {
	if target == nil || target.Config == nil {
		return true
	}
	return st.enablement.EffectiveEnabled(target.Config.ComponentID)
}

func (st *installResourceSyncStatusState) desiredInputs(buildConfigID string) *state.InputsState {
	current := st.appConfigs[st.install.AppConfigID]
	if current == nil {
		return nil
	}
	inputs := &state.InputsState{}
	if st.inputs != nil {
		inputs = installhelpers.ToInputState(st.inputs, current, false)
	}
	resolved := &state.State{Inputs: inputs}
	if buildConfigID != "" && buildConfigID != current.ID {
		installhelpers.FillInputDefaults(resolved, st.appConfigs[buildConfigID])
	}
	return resolved.Inputs
}

func (st *installResourceSyncStatusState) applyInputDrift(res *InstallResourceSyncStatusResource, names []string, desired *state.InputsState, appliedDigest string) {
	if row := st.sync[res.ID]; st.summary && row != nil && row.InputsDrift != nil {
		res.InputsState = "in-sync"
		if *row.InputsDrift {
			res.InputsState = "changed"
		}
		if res.InputsState == "changed" && res.Category == InstallResourceSyncStatusCategoryInSync {
			res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
			res.inputsDiffer = true
			res.Reason = "Saved input changes haven’t taken effect."
		}
		return
	}
	drift := st.inputDrift[res.ID]
	if drift == nil || drift.LiveInputs == nil {
		res.InputsState = "unknown"
		if appliedDigest != "" {
			res.InputsState = "in-sync"
			if appliedDigest != installhelpers.InputsDigest(names, desired) {
				res.InputsState = "changed"
				if res.Category == InstallResourceSyncStatusCategoryInSync {
					res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
					res.inputsDiffer = true
					res.Reason = "Saved input changes haven’t taken effect."
				}
			}
		} else if res.Category == InstallResourceSyncStatusCategoryInSync {
			res.inputsUnknown = true
			res.Reason = "Inputs not verified. Applied input values weren’t recorded for this deployment."
		}
		return
	}
	res.InputsState = drift.InputsState
	namesMatch := inputNamesMatch(names, drift.LiveInputs)
	if !namesMatch {
		res.InputsState = "changed"
	}
	changed := make(map[string]InstallResourceSyncStatusChangedInput)
	var changedNames []string
	for name, old := range drift.LiveInputs {
		oldValue, newValue := generics.FromPtrStr(old), generics.FromPtrStr(drift.DesiredInputs[name])
		if oldValue == newValue {
			continue
		}
		changedNames = append(changedNames, name)
		if _, sensitive := drift.SensitiveInputs[name]; sensitive {
			oldValue, newValue = "********", "********"
		}
		changed[name] = InstallResourceSyncStatusChangedInput{Old: oldValue, New: newValue}
	}
	res.ChangedInputs = changed
	if (len(changedNames) > 0 || !namesMatch) && res.Category == InstallResourceSyncStatusCategoryInSync {
		slices.Sort(changedNames)
		for i, name := range changedNames {
			changedNames[i] = "`" + name + "`"
		}
		res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
		res.inputsDiffer = true
		res.Reason = fmt.Sprintf("Inputs %s changed and haven’t been applied.", strings.Join(changedNames, ", "))
		if len(changedNames) == 0 {
			res.Reason = "Input references changed and haven’t been applied."
		}
	}
}

func inputNamesMatch(names []string, values pgtype.Hstore) bool {
	if values == nil || len(names) != len(values) {
		return false
	}
	for _, name := range names {
		if _, ok := values[name]; !ok {
			return false
		}
	}
	return true
}

func (st *installResourceSyncStatusState) componentResource(ic *app.InstallComponent) InstallResourceSyncStatusResource {
	kind := InstallResourceSyncStatusResourceKindComponent
	if ic.Component.Type.IsImage() {
		kind = InstallResourceSyncStatusResourceKindImage
	}
	res := InstallResourceSyncStatusResource{
		ID:            ic.ID,
		Kind:          kind,
		Name:          ic.Component.Name,
		ComponentID:   ic.ComponentID,
		ComponentType: ic.Component.Type,
		Status:        string(ic.Status),
	}
	if res.Status == "" {
		res.Status = string(app.InstallComponentStatusUnknown)
	}

	target := st.targets[ic.ComponentID]
	if target != nil {
		res.ExpectedConfigID = st.install.AppConfigID
		if target.Build != nil {
			res.ExpectedBuildID = target.Build.ID
		}
	}
	applied := st.appliedDeploys[ic.ID]
	if applied != nil {
		res.AppliedBuildID = applied.ComponentBuildID
		res.AppliedDeployID = applied.ID
		res.AppliedDeployAt = applied.AppliedAt
		if res.AppliedDeployAt == nil {
			res.AppliedDeployAt = &applied.UpdatedAt
		}
		res.AppliedConfigID = applied.AppConfigID
		if res.AppliedConfigID == "" {
			res.AppliedConfigID = ic.AppConfigRef.AppliedConfigID
		}
		if res.AppliedConfigID == "" && applied.ComponentBuild != nil {
			res.AppliedConfigID = applied.ComponentBuild.ComponentConfigConnection.AppConfigID
			res.inferredConfig = true
		}
		res.appliedAt = applied.AppliedAt
		res.appliedWorkflowID = generics.FromPtrStr(applied.InstallWorkflowID)
	}
	if applied != nil && applied.InstallWorkflow != nil {
		res.appliedWorkflow = applied.InstallWorkflow.Type
		res.appliedRunID = generics.FromPtrStr(applied.InstallWorkflow.Metadata["app_branch_run_id"])
	}
	inactive := ic.Status == app.InstallComponentStatusInactive || ic.Status == app.InstallComponentStatusDeleted || ic.Status == app.InstallComponentStatusDisabled
	row := st.sync[ic.ID]
	tornDown := row != nil && row.LiveState == "torn_down"

	switch {
	case tornDown && (target == nil || st.componentEnabled(target)):
		res.Category = InstallResourceSyncStatusCategoryTornDown
		res.Reason = "component was explicitly torn down on this install"
	case target == nil:
		res.Category = InstallResourceSyncStatusCategoryUnknown
		res.Reason = "component is not part of the install's selected app config"
	case !st.componentEnabled(target) && !inactive && (applied != nil || ic.EverDeployed()):
		res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
		res.Reason = "This component is disabled, but is still deployed."
	case !st.componentEnabled(target):
		res.Category = InstallResourceSyncStatusCategoryDisabled
		res.Reason = "component is disabled on this install"
	case target.Build == nil:
		res.Category = InstallResourceSyncStatusCategoryUnknown
		res.Reason = "no build is associated with the selected component config"
	case target.Build.Status != app.ComponentBuildStatusActive:
		res.Category = InstallResourceSyncStatusCategoryUnknown
		res.Reason = fmt.Sprintf("the selected build is %s and cannot be deployed", target.Build.Status)
	case inactive:
		res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
		res.Reason = "This component is enabled, but hasn’t been deployed."
	case applied == nil && ic.EverDeployed():
		res.Category = InstallResourceSyncStatusCategoryUnknown
		res.Reason = "the applied deploy for this component could not be determined"
	case applied == nil:
		res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
		res.Reason = "This component hasn’t been deployed yet."
	case row == nil || (row.LiveMatchesExpected != nil && !*row.LiveMatchesExpected):
		res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
		res.Reason = "The deployed version doesn’t match this install’s configuration."
		if row != nil && row.LiveMatchesExpected != nil && !*row.LiveMatchesExpected {
			res.DriftCauses = append(res.DriftCauses, "template-change")
		}
	default:
		res.Category = InstallResourceSyncStatusCategoryInSync
	}
	if res.Category == InstallResourceSyncStatusCategoryInSync {
		switch changed, verified := st.dependenciesAppliedSince(ic.ComponentID, target.Config, applied); {
		case changed:
			res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
			res.Reason = "Component dependency changes haven’t been applied."
		case !verified:
			res.Reason = "Dependencies not verified. Upstream builds weren’t recorded for this deployment."
		}
	}
	if res.Kind == InstallResourceSyncStatusResourceKindComponent && target != nil && target.Build != nil && applied != nil {
		cfg := &target.Build.ComponentConfigConnection
		inputs := st.desiredInputs(cfg.AppConfigID)
		st.applyInputDrift(&res, installhelpers.ComponentInputNames(cfg, inputs), inputs, applied.AppliedInputsDigest)
	}
	return res
}

func (st *installResourceSyncStatusState) sandboxResource() *InstallResourceSyncStatusResource {
	if st.sandbox == nil {
		return nil
	}
	res := InstallResourceSyncStatusResource{
		ID:     st.sandbox.ID,
		Kind:   InstallResourceSyncStatusResourceKindSandbox,
		Name:   "sandbox",
		Status: string(st.sandbox.Status),
	}
	if st.sandbox.StatusV2.Status != "" {
		res.Status = string(st.sandbox.StatusV2.Status)
	}
	if st.expectedSandbox != nil {
		res.ExpectedConfigID = st.install.AppConfigID
	}
	if st.appliedSandbox != nil {
		res.AppliedConfigID = st.appliedSandbox.AppSandboxConfig.AppConfigID
		res.appliedAt = st.appliedSandbox.AppliedAt
		res.appliedWorkflowID = generics.FromPtrStr(st.appliedSandbox.InstallWorkflowID)
		if wf := st.appliedSandbox.InstallWorkflow; wf != nil {
			res.appliedWorkflow = wf.Type
			res.appliedRunID = generics.FromPtrStr(wf.Metadata["app_branch_run_id"])
		}
	}

	switch {
	case st.expectedSandbox == nil:
		res.Category = InstallResourceSyncStatusCategoryUnknown
		res.Reason = "the selected app config has no sandbox config"
	case st.appliedSandbox == nil && st.sandbox.AppConfigRef.AppliedConfigByID != "":
		res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
		res.Reason = "The sandbox isn’t currently provisioned."
	case st.appliedSandbox == nil && st.sandbox.Status == app.InstallSandboxStatusActive:
		res.Category = InstallResourceSyncStatusCategoryUnknown
		res.Reason = "the applied sandbox run could not be determined"
	case st.appliedSandbox == nil:
		res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
		res.Reason = "The sandbox hasn’t been set up yet."
	case st.sandboxPinInvalid:
		res.Category = InstallResourceSyncStatusCategoryUnknown
		res.Reason = "the selected app config pins a sandbox build that isn’t usable"
	case st.sandboxChanged:
		res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
		res.Reason = "Sandbox configuration changes haven’t been applied."
		res.DriftCauses = append(res.DriftCauses, "template-change")
	default:
		res.Category = InstallResourceSyncStatusCategoryInSync
	}
	if st.expectedSandbox != nil && st.appliedSandbox != nil {
		st.applyInputDrift(&res, installhelpers.InputNames(st.expectedSandbox.Refs), st.desiredInputs(""), st.appliedSandbox.AppliedInputsDigest)
	}
	return &res
}

func (st *installResourceSyncStatusState) appliedStackConfigID() string {
	if st.stackSync.LiveConfigID != "" {
		return st.stackSync.LiveConfigID
	}
	if st.stack == nil {
		return ""
	}
	return st.stack.AppConfigRef.AppliedConfigID
}

func (st *installResourceSyncStatusState) stackHasVersions() bool {
	return st.stackSync.LiveID != "" || st.stackSync.ExpectedArtifactID != "" || st.stackSync.LiveState == "unknown"
}

func (st *installResourceSyncStatusState) stackResource() *InstallResourceSyncStatusResource {
	if st.stack == nil {
		return nil
	}
	applied := st.appliedStackConfigID()
	res := InstallResourceSyncStatusResource{
		ID:               st.stack.ID,
		Kind:             InstallResourceSyncStatusResourceKindStack,
		Name:             "stack",
		ExpectedConfigID: st.install.AppConfigID,
		AppliedConfigID:  applied,
		appliedAt:        st.stack.AppConfigRef.AppliedConfigAt,
		Stack:            st.stackVersions(),
	}
	switch {
	case st.install.AppConfigID == "":
		res.Category = InstallResourceSyncStatusCategoryUnknown
		res.Reason = "the install has no selected app config"
	case res.Stack != nil && res.Stack.DesiredVersionID != "" && res.Stack.DesiredVersionID == res.Stack.AppliedVersionID:
		res.Category = InstallResourceSyncStatusCategoryInSync
		res.Reason = "stack state drift is not scanned"
	case applied == "" && st.stackHasVersions() && st.stackSync.ExpectedArtifactID == "":
		res.Category = InstallResourceSyncStatusCategoryUnknown
		res.Reason = "the applied stack version could not be determined"
	case applied == "":
		res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
		res.Reason = st.stackPendingReason("The stack hasn’t been set up yet.")
	case st.desiredStackUnapplied():
		res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
		res.Reason = st.stackPendingReason("Stack configuration changes haven’t been applied.")
		if st.stackChanged || (res.Stack != nil && res.Stack.DesiredVersionID != res.Stack.AppliedVersionID) {
			res.DriftCauses = append(res.DriftCauses, "template-change")
		}
	case applied == st.install.AppConfigID:
		res.Category = InstallResourceSyncStatusCategoryInSync
		res.Reason = "stack state drift is not scanned"
	case st.stackErr != nil:
		res.Category = InstallResourceSyncStatusCategoryUnknown
		res.Reason = "unable to compare the applied stack config with the selected config"
	case st.stackChanged:
		res.Category = InstallResourceSyncStatusCategoryChangesNotApplied
		res.Reason = st.stackPendingReason("Stack configuration changes haven’t been applied.")
		res.DriftCauses = append(res.DriftCauses, "template-change")
	default:
		res.Category = InstallResourceSyncStatusCategoryInSync
		res.Reason = "stack state drift is not scanned"
	}
	if app.IsAWSMarketplaceInstall(st.install) &&
		(res.Category == InstallResourceSyncStatusCategoryChangesNotApplied || res.Category == InstallResourceSyncStatusCategoryStateDriftDetected) {
		res.Category = InstallResourceSyncStatusCategoryUnknown
		res.Reason = "This is an AWS Marketplace install: " + app.AWSMarketplaceStackUpdateHint + "."
		res.DriftCauses = nil
	}
	return &res
}

func (st *installResourceSyncStatusState) stackVersions() *InstallResourceSyncStatusStack {
	var out InstallResourceSyncStatusStack
	if st.stackSync.ExpectedArtifactID != "" {
		out.DesiredVersionID = st.stackSync.ExpectedArtifactID
		out.DesiredVersionStatus = st.stackSync.ExpectedArtifactStatus
	}
	if st.stackSync.LiveID != "" {
		out.AppliedVersionID = st.stackSync.LiveID
		out.AppliedVersionSource = InstallResourceSyncStatusStackVersionSource(st.stackSync.LiveSource)
	}
	if out == (InstallResourceSyncStatusStack{}) {
		return nil
	}
	return &out
}

func (st *installResourceSyncStatusState) desiredStackPending() bool {
	switch app.Status(st.stackSync.ExpectedArtifactStatus) {
	case app.InstallStackVersionStatusGenerating, app.InstallStackVersionStatusPendingUser, app.InstallStackVersionStatusProvisioning:
		return true
	}
	return false
}

func (st *installResourceSyncStatusState) desiredStackUnapplied() bool {
	if st.desiredStackPending() {
		return true
	}
	switch app.Status(st.stackSync.ExpectedArtifactStatus) {
	case app.InstallStackVersionStatusExpired, app.StatusCancelled:
		return true
	}
	return false
}

func (st *installResourceSyncStatusState) stackPendingReason(fallback string) string {
	if st.stackSync.ExpectedArtifactID == "" {
		if st.stackHasVersions() {
			return "A stack template for the selected config hasn’t been generated yet."
		}
		return fallback
	}
	if st.desiredStackPending() {
		return "The new stack template is waiting to be applied in the customer’s cloud account."
	}
	switch app.Status(st.stackSync.ExpectedArtifactStatus) {
	case app.InstallStackVersionStatusExpired:
		return "The stack template for the selected config expired before it was applied."
	case app.StatusCancelled:
		return "The stack template for the selected config was cancelled before it was applied."
	}
	return fallback
}

func (s *Helpers) stackVersionWorkflow(ctx context.Context, workflowID string) (*app.Workflow, error) {
	var wf app.Workflow
	err := s.db.WithContext(ctx).
		Select("id", "type", "status", "created_at").
		First(&wf, "id = ?", workflowID).Error
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("unable to get install stack version workflow: %w", err)
	}
	return &wf, nil
}

func (s *Helpers) Read(ctx context.Context, install *app.Install) (*InstallResourceSyncStatus, error) {
	return s.read(ctx, install, false, true)
}

func (s *Helpers) ReadSummary(ctx context.Context, install *app.Install) (*InstallResourceSyncStatus, error) {
	return s.read(ctx, install, true, true)
}

func (s *Helpers) read(ctx context.Context, install *app.Install, summary, stackDiff bool) (*InstallResourceSyncStatus, error) {
	status, _, err := s.evaluate(ctx, install, stateRead{summary: summary, stackDiff: stackDiff})
	return status, err
}

func (s *Helpers) EvaluateReconcile(ctx context.Context, install *app.Install, configID, inputsID string) (*InstallResourceSyncStatus, error) {
	pinned := *install
	pinned.AppConfigID = configID
	status, _, err := s.evaluate(ctx, &pinned, stateRead{pinned: &app.ReconcileTarget{InputsID: inputsID}})
	return status, err
}

func (s *Helpers) evaluate(ctx context.Context, install *app.Install, opts stateRead) (*InstallResourceSyncStatus, *installResourceSyncStatusState, error) {
	st, err := s.loadInstallResourceSyncStatusState(ctx, install, opts)
	if err != nil {
		return nil, nil, err
	}

	syncStatus := &InstallResourceSyncStatus{Resources: []InstallResourceSyncStatusResource{}}
	if r := st.stackResource(); r != nil {
		syncStatus.Resources = append(syncStatus.Resources, *r)
	}
	if r := st.sandboxResource(); r != nil {
		syncStatus.Resources = append(syncStatus.Resources, *r)
	}
	for i := range st.components {
		syncStatus.Resources = append(syncStatus.Resources, st.componentResource(&st.components[i]))
	}

	if opts.pinned != nil {
		ev := driftEvidence(st)
		for i := range syncStatus.Resources {
			syncStatus.Resources[i].applyDriftEvidence(ev)
		}
		return syncStatus, st, s.applyOutputDrift(ctx, st, syncStatus, false)
	}
	ev, err := s.loadAlignmentEvidence(ctx, st)
	if err != nil {
		return nil, nil, err
	}
	open := st.openDeployments()
	attempts, explanations, err := s.lastAttempts(ctx, st)
	if err != nil {
		return nil, nil, err
	}

	for i := range syncStatus.Resources {
		res := &syncStatus.Resources[i]
		res.OpenDeployment = open[res.ID]
		res.LastAttempt = attempts[res.ID]
		res.Explanation = explanations[res.ID]
		res.applyDriftEvidence(ev)
		res.Plan = ev.plans[res.ID]
		if scan := ev.scanPlans[res.ID]; scan != nil && res.Category == InstallResourceSyncStatusCategoryStateDriftDetected {
			res.Plan = scan
		}
		if res.Plan != nil && res.appliedAt != nil && res.Plan.CreatedAt.Before(*res.appliedAt) {
			res.Plan = nil
		}
	}
	if err := s.applyOutputDrift(ctx, st, syncStatus, opts.summary); err != nil {
		return nil, nil, err
	}
	for i := range syncStatus.Resources {
		res := &syncStatus.Resources[i]
		if res.InputsState == "changed" {
			res.DriftCauses = append(res.DriftCauses, "inputs-change")
		}
		if res.OutputsState == "changed" {
			res.DriftCauses = append(res.DriftCauses, "upstream-output-change")
		}
	}
	if err := s.loadOrigins(ctx, install.OrgID, syncStatus); err != nil {
		return nil, nil, err
	}
	return syncStatus, st, nil
}

func (res *InstallResourceSyncStatusResource) applyDriftEvidence(ev *syncStatusEvidence) {
	if ev.drifted[res.ID] && (res.Category == InstallResourceSyncStatusCategoryInSync || res.Category == InstallResourceSyncStatusCategoryChangesNotApplied) {
		res.DriftCauses = append(res.DriftCauses, "state-drift")
	}
	if (res.inputsDiffer || res.inputsUnknown) && ev.inputsAligned[res.ID] {
		res.Category = InstallResourceSyncStatusCategoryInSync
		res.Reason = ""
		res.InputsState = "in-sync"
		res.ChangedInputs = nil
	}
	if res.Category != InstallResourceSyncStatusCategoryInSync && !res.inputsUnknown {
		return
	}
	if ev.drifted[res.ID] {
		res.Category = InstallResourceSyncStatusCategoryStateDriftDetected
		res.Reason = "Live resources differ from what was last applied."
	}
}

type syncStatusEvidence struct {
	plans         map[string]*InstallResourceSyncStatusPlan
	scanPlans     map[string]*InstallResourceSyncStatusPlan
	drifted       map[string]bool
	inputsAligned map[string]bool
}

func driftEvidence(st *installResourceSyncStatusState) *syncStatusEvidence {
	ev := &syncStatusEvidence{
		plans:         map[string]*InstallResourceSyncStatusPlan{},
		scanPlans:     map[string]*InstallResourceSyncStatusPlan{},
		drifted:       map[string]bool{},
		inputsAligned: map[string]bool{},
	}

	for i := range st.components {
		icID := st.components[i].ID
		applied := st.appliedDeploys[icID]
		target := st.targets[st.components[i].ComponentID]
		if last := st.lastDeploys[icID]; last != nil && target != nil && target.Build != nil && target.Build.ID == last.ComponentBuildID &&
			last.Status == app.InstallDeployStatusAutoSkipped && last.PlannedAt != nil && last.StatusV2.Metadata["policy_action"] != "skip_apply" &&
			(applied == nil || applied.AppliedAt == nil || !last.PlannedAt.Before(*applied.AppliedAt)) {
			cfg := &target.Build.ComponentConfigConnection
			inputs := st.desiredInputs(cfg.AppConfigID)
			drift := st.inputDrift[icID]
			names := installhelpers.ComponentInputNames(cfg, inputs)
			if drift != nil && drift.PlannedInputs != nil {
				ev.inputsAligned[icID] = drift.PlannedInputsState == "in-sync" && inputNamesMatch(names, drift.PlannedInputs)
			} else {
				ev.inputsAligned[icID] = last.PlannedInputsDigest != "" && last.PlannedInputsDigest == installhelpers.InputsDigest(names, inputs)
			}
		}
		if check := st.driftChecks[icID]; check != nil {
			ev.drifted[icID] = check.Status == app.InstallDeployStatus(app.WorkflowStepDrifted)
		}
	}

	if st.sandbox != nil {
		last, check := st.lastSandboxRun, st.sandboxCheck
		if last != nil && st.expectedSandbox != nil && last.AppSandboxConfigID == st.expectedSandbox.ID &&
			last.Status == app.SandboxRunAutoSkipped && last.PlannedAt != nil &&
			last.StatusV2.Metadata["policy_action"] != "skip_apply" &&
			(st.appliedSandbox == nil || st.appliedSandbox.AppliedAt == nil || !last.PlannedAt.Before(*st.appliedSandbox.AppliedAt)) {
			drift := st.inputDrift[st.sandbox.ID]
			names := installhelpers.InputNames(st.expectedSandbox.Refs)
			if drift != nil && drift.PlannedInputs != nil {
				ev.inputsAligned[st.sandbox.ID] = drift.PlannedInputsState == "in-sync" && inputNamesMatch(names, drift.PlannedInputs)
			} else {
				ev.inputsAligned[st.sandbox.ID] = last.PlannedInputsDigest != "" && last.PlannedInputsDigest == installhelpers.InputsDigest(names, st.desiredInputs(""))
			}
		}
		if check != nil && st.appliedSandbox != nil && sandboxScanMatchesApplied(st, check.AppSandboxConfigID) &&
			(st.appliedSandbox.AppliedAt == nil || !check.CreatedAt.Before(*st.appliedSandbox.AppliedAt)) &&
			(last == nil || !check.CreatedAt.Before(last.CreatedAt)) {
			ev.drifted[st.sandbox.ID] = check.Status == app.SandboxRunStatus(app.WorkflowStepDrifted)
		}
	}
	return ev
}

func (s *Helpers) loadAlignmentEvidence(ctx context.Context, st *installResourceSyncStatusState) (*syncStatusEvidence, error) {
	ev := driftEvidence(st)
	deployIDs := map[string]string{}
	driftCheckIDs := map[string]string{}
	for icID, row := range st.sync {
		if row.ResourceType == app.DriftedObjectResourceTypeInstallComponent {
			deployIDs[icID], driftCheckIDs[icID] = row.AttemptID, row.DriftCheckID
		}
	}
	if st.sandbox != nil {
		if last := st.lastSandboxRun; last != nil {
			deployIDs[st.sandbox.ID] = last.ID
		}
		if check := st.sandboxCheck; check != nil {
			driftCheckIDs[st.sandbox.ID] = check.ID
		}
	}
	plans, err := s.loadAlignmentPlans(ctx, append(slices.Collect(maps.Values(deployIDs)), slices.Collect(maps.Values(driftCheckIDs))...))
	if err != nil {
		return nil, err
	}
	for id, ownerID := range deployIDs {
		if plan := plans[ownerID]; plan != nil {
			ev.plans[id] = plan
		}
	}
	for id, ownerID := range driftCheckIDs {
		if plan := plans[ownerID]; plan != nil {
			ev.scanPlans[id] = plan
		}
	}

	return ev, nil
}

func sandboxScanMatchesApplied(st *installResourceSyncStatusState, scanAppSandboxConfigID string) bool {
	if scanAppSandboxConfigID == st.appliedSandbox.AppSandboxConfigID {
		return true
	}
	if st.expectedSandbox == nil || scanAppSandboxConfigID != st.expectedSandbox.ID {
		return false
	}
	if st.appliedSandbox.AppSandboxConfigID == st.expectedSandbox.ID {
		return true
	}
	return !st.sandboxChanged
}

type syncStatusApproval struct {
	approval *app.WorkflowStepApproval
	workflow *app.Workflow
}

func (s *Helpers) loadAlignmentPlans(ctx context.Context, ownerIDs []string) (map[string]*InstallResourceSyncStatusPlan, error) {
	ownerIDs = slices.DeleteFunc(ownerIDs, func(id string) bool { return id == "" })
	if len(ownerIDs) == 0 {
		return nil, nil
	}
	var approvals []app.WorkflowStepApproval
	if err := s.db.WithContext(ctx).
		Select("id", "org_id", "install_workflow_step_id", "owner_id", "owner_type", "type", "created_at",
			"changes_create", "changes_update", "changes_delete", "changes_replace", "changes_noop").
		Preload("InstallWorkflowStep", func(db *gorm.DB) *gorm.DB {
			return db.Select("id", "install_workflow_id")
		}).
		Where("owner_id IN ?", ownerIDs).
		Order("created_at ASC").
		Find(&approvals).Error; err != nil {
		return nil, fmt.Errorf("unable to load plans: %w", err)
	}
	newest := make(map[string]*app.WorkflowStepApproval, len(approvals))
	workflowIDs := make([]string, 0, len(approvals))
	for i := range approvals {
		newest[approvals[i].OwnerID] = &approvals[i]
		workflowIDs = append(workflowIDs, approvals[i].InstallWorkflowStep.InstallWorkflowID)
	}
	workflowsByID := map[string]*app.Workflow{}
	if len(workflowIDs) > 0 {
		var workflows []app.Workflow
		if err := s.db.WithContext(ctx).
			Select("id", "plan_only").
			Where("id IN ?", workflowIDs).
			Find(&workflows).Error; err != nil {
			return nil, fmt.Errorf("unable to load plan workflows: %w", err)
		}
		for i := range workflows {
			workflowsByID[workflows[i].ID] = &workflows[i]
		}
	}
	out := make(map[string]*InstallResourceSyncStatusPlan, len(newest))
	for ownerID, a := range newest {
		if wf := workflowsByID[a.InstallWorkflowStep.InstallWorkflowID]; wf != nil {
			out[ownerID] = syncStatusPlanFromApproval(&syncStatusApproval{approval: a, workflow: wf})
		}
	}
	return out, nil
}

func syncStatusPlanFromApproval(aa *syncStatusApproval) *InstallResourceSyncStatusPlan {
	a := aa.approval
	plan := &InstallResourceSyncStatusPlan{
		WorkflowID:     aa.workflow.ID,
		StepID:         a.InstallWorkflowStepID,
		ApprovalID:     a.ID,
		OwnerID:        a.OwnerID,
		OwnerType:      a.OwnerType,
		Type:           a.Type,
		PlanOnly:       aa.workflow.PlanOnly,
		CreatedAt:      a.CreatedAt,
		ChangesCreate:  a.ChangesCreate,
		ChangesUpdate:  a.ChangesUpdate,
		ChangesDelete:  a.ChangesDelete,
		ChangesReplace: a.ChangesReplace,
		ChangesNoop:    a.ChangesNoop,
	}
	return plan
}

type resourceSync struct {
	ResourceID             string
	ResourceType           app.DriftedObjectResourceType
	ExpectedArtifactID     string
	ExpectedArtifactStatus string `gorm:"-"`
	AttemptID              string
	DriftCheckID           string
	AttemptWorkflowID      string
	LiveID                 string
	LiveConfigID           string
	LiveSource             string
	LiveState              string
	LiveMatchesExpected    *bool
	InputsDrift            *bool
	OutputsDrift           *bool
}

func (s *Helpers) latestSandboxRun(ctx context.Context, sandboxID string, planOnly bool) (*app.InstallSandboxRun, error) {
	query := s.db.WithContext(ctx).
		Where(app.InstallSandboxRun{InstallSandboxID: &sandboxID})
	if planOnly {
		query = query.
			Joins("JOIN install_workflows w ON w.id = install_sandbox_runs.install_workflow_id AND w.deleted_at = 0").
			Where("w.plan_only = ?", true)
	} else {
		query = query.
			Preload("InstallWorkflow", func(db *gorm.DB) *gorm.DB {
				return db.Select("id", "type", "status", "created_at", "metadata")
			}).
			Joins("LEFT JOIN install_workflows w ON w.id = install_sandbox_runs.install_workflow_id AND w.deleted_at = 0").
			Where("w.plan_only IS NOT TRUE")
	}
	var run app.InstallSandboxRun
	err := query.Order("install_sandbox_runs.created_at DESC").First(&run).Error
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("unable to get latest install sandbox run: %w", err)
	}
	return &run, nil
}

func (s *Helpers) lastAttempts(ctx context.Context, st *installResourceSyncStatusState) (map[string]*InstallResourceSyncStatusAttempt, map[string]*InstallResourceSyncStatusExplanation, error) {
	attempts := map[string]*InstallResourceSyncStatusAttempt{}
	failures := map[string]string{}
	healthFailed := map[string]bool{}
	add := func(resourceID, id, status string, createdAt time.Time, wf *app.Workflow, failure string) {
		attempt := &InstallResourceSyncStatusAttempt{ID: id, Status: status, CreatedAt: createdAt}
		if wf != nil {
			attempt.WorkflowID = wf.ID
			attempt.Type = wf.Type
			attempt.runID = generics.FromPtrStr(wf.Metadata["app_branch_run_id"])
		}
		attempts[resourceID] = attempt
		if failure != "" {
			failures[resourceID] = failure
		}
	}
	for icID, last := range st.lastDeploys {
		status := last.Status
		if last.PersistedStatus == app.InstallDeployStatusHealthFailed && status == app.InstallDeployStatusError {
			status = app.InstallDeployStatusHealthFailed
		}
		failure := ""
		switch status {
		case app.InstallDeployStatusError, app.InstallDeployStatusHealthFailed, app.InstallDeployApprovalDenied:
			failure = failureSummary(last.CompositeError, last.StatusV2.CompositeError, last.StatusDescription, string(status))
		}
		if status == app.InstallDeployStatusHealthFailed {
			healthFailed[icID] = true
		}
		add(icID, last.ID, string(status), last.CreatedAt, last.InstallWorkflow, failure)
	}
	if st.sandbox != nil && st.lastSandboxRun != nil {
		last := st.lastSandboxRun
		failure := ""
		switch last.Status {
		case app.SandboxRunStatusError, app.SandboxRunStatusAccessError, app.SandboxRunApprovalDenied:
			failure = failureSummary(last.CompositeError, last.StatusV2.CompositeError, last.StatusDescription, string(last.Status))
		}
		add(st.sandbox.ID, last.ID, string(last.Status), last.CreatedAt, last.InstallWorkflow, failure)
	}
	if len(failures) == 0 {
		return attempts, nil, nil
	}

	attemptTargetIDs := make([]string, 0, len(failures))
	healthTargetIDs := make([]string, 0, len(healthFailed))
	healthWorkflowIDs := make([]string, 0, len(healthFailed))
	for resourceID := range failures {
		attemptTargetIDs = append(attemptTargetIDs, attempts[resourceID].ID)
		if healthFailed[resourceID] && attempts[resourceID].WorkflowID != "" {
			healthTargetIDs = append(healthTargetIDs, resourceID)
			healthWorkflowIDs = append(healthWorkflowIDs, attempts[resourceID].WorkflowID)
		}
	}
	query := s.db.WithContext(ctx).
		Select("id", "install_workflow_id", "step_target_id", "status", "idx", "created_at")
	if len(healthTargetIDs) > 0 {
		query = query.Where(
			"step_target_id IN ? OR (install_workflow_id IN ? AND step_target_id IN ?)",
			attemptTargetIDs, healthWorkflowIDs, healthTargetIDs,
		)
	} else {
		query = query.Where("step_target_id IN ?", attemptTargetIDs)
	}
	var steps []app.WorkflowStep
	if err := query.Order("idx ASC, created_at ASC").Find(&steps).Error; err != nil {
		return nil, nil, fmt.Errorf("unable to get sync status attempt steps: %w", err)
	}
	type workflowTargetKey struct {
		workflowID string
		targetID   string
	}
	type candidate struct {
		id     string
		failed bool
	}
	best := make(map[workflowTargetKey]candidate, len(steps))
	for _, step := range steps {
		key := workflowTargetKey{targetID: step.StepTargetID}
		if healthFailed[step.StepTargetID] {
			key.workflowID = step.InstallWorkflowID
		}
		failed := step.Status.Status == app.StatusError || step.Status.Status == app.WorkflowStepApprovalStatusApprovalDenied
		if failed || !best[key].failed {
			best[key] = candidate{id: step.ID, failed: failed}
		}
	}

	explanations := make(map[string]*InstallResourceSyncStatusExplanation, len(failures))
	for resourceID, summary := range failures {
		attempt := attempts[resourceID]
		stepID := best[workflowTargetKey{targetID: attempt.ID}].id
		if healthFailed[resourceID] && attempt.WorkflowID != "" {
			if healthStepID := best[workflowTargetKey{workflowID: attempt.WorkflowID, targetID: resourceID}].id; healthStepID != "" {
				stepID = healthStepID
			}
		}
		explanations[resourceID] = &InstallResourceSyncStatusExplanation{
			Summary:    summary,
			Status:     attempt.Status,
			WorkflowID: attempt.WorkflowID,
			StepID:     stepID,
		}
	}
	return attempts, explanations, nil
}

func failureSummary(compositeError, statusCompositeError *compositeerrors.CompositeErrorData, description, status string) string {
	if compositeError != nil && compositeError.Message != "" {
		return compositeError.Message
	}
	if statusCompositeError != nil && statusCompositeError.Message != "" {
		return statusCompositeError.Message
	}
	if description != "" {
		return description
	}
	if status == string(app.InstallDeployApprovalDenied) {
		return "Plan approval was denied."
	}
	return "The last deployment failed."
}

func (st *installResourceSyncStatusState) openDeployments() map[string]*InstallResourceSyncStatusOpenDeployment {
	out := map[string]*InstallResourceSyncStatusOpenDeployment{}
	add := func(resourceID string, wf *app.Workflow) {
		if wf == nil {
			return
		}
		status := string(wf.Status.Status)
		if status != string(app.StatusFailedPendingRetry) && !slices.Contains(installhelpers.InstallDeploymentActiveStatuses, status) {
			return
		}
		if status == "" {
			status = string(app.StatusPending)
		}
		out[resourceID] = &InstallResourceSyncStatusOpenDeployment{ID: wf.ID, Status: status, CreatedAt: wf.CreatedAt, Type: wf.Type}
	}
	for icID, last := range st.lastDeploys {
		add(icID, last.InstallWorkflow)
	}
	if st.sandbox != nil && st.lastSandboxRun != nil {
		add(st.sandbox.ID, st.lastSandboxRun.InstallWorkflow)
	}
	if st.stack != nil {
		add(st.stack.ID, st.stackWorkflow)
	}
	return out
}
