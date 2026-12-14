package syncstatus

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/driftresolution"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/request"
)

const ReconcileResourceStepMetadataKey = "reconcile_resource_id"

type InstallReconcilePhase string // @name service.InstallReconcilePhase

const (
	InstallReconcilePhasePending          InstallReconcilePhase = "pending"
	InstallReconcilePhaseSkipped          InstallReconcilePhase = "skipped"
	InstallReconcilePhaseReconciling      InstallReconcilePhase = "reconciling"
	InstallReconcilePhaseAwaitingApproval InstallReconcilePhase = "awaiting-approval"
	InstallReconcilePhaseFailed           InstallReconcilePhase = "failed"
	InstallReconcilePhaseReconciled       InstallReconcilePhase = "reconciled"
)

type InstallReconcileHook struct {
	Name    string                        `json:"name"`
	Trigger app.ActionWorkflowTriggerType `json:"trigger" swaggertype:"string"`
} // @name service.InstallReconcileHook

type InstallReconcileWorkflowRef struct {
	WorkflowID string           `json:"workflow_id"`
	Type       app.WorkflowType `json:"type" swaggertype:"string"`
	Name       string           `json:"name"`
	Status     app.Status       `json:"status" swaggertype:"string"`
} // @name service.InstallReconcileWorkflowRef

type InstallReconcileResource struct {
	InstallResourceSyncStatusResource
	Stage               int                    `json:"stage"`
	NeedsReconcile      bool                   `json:"needs_reconcile"`
	StateCheckedAt      *time.Time             `json:"state_checked_at,omitempty"`
	Hooks               []InstallReconcileHook `json:"hooks"`
	Phase               InstallReconcilePhase  `json:"phase,omitempty"`
	PhaseStepID         string                 `json:"phase_step_id,omitempty"`
	KeepsDrifting       bool                   `json:"keeps_drifting,omitempty"`
	KeepsDriftingReason string                 `json:"keeps_drifting_reason,omitempty"`
} // @name service.InstallReconcileResource

type InstallReconcileRun struct {
	WorkflowID   string                 `json:"workflow_id"`
	Status       app.Status             `json:"status" swaggertype:"string"`
	Description  string                 `json:"description,omitempty"`
	Active       bool                   `json:"active"`
	Stage        int                    `json:"stage"`
	Trigger      string                 `json:"trigger,omitempty"`
	AppConfigID  string                 `json:"app_config_id"`
	InputsID     string                 `json:"inputs_id,omitempty"`
	BranchRun    *InstallOverviewCommit `json:"branch_run,omitempty"`
	CreatedAt    time.Time              `json:"created_at"`
	FinishedAt   *time.Time             `json:"finished_at,omitempty"`
	RestartStage int                    `json:"restart_stage,omitempty"`
} // @name service.InstallReconcileRun

type InstallReconcile struct {
	Mode              app.InstallReconcileMode      `json:"mode" swaggertype:"string"`
	Draining          bool                          `json:"draining,omitempty"`
	ActiveDeployments []InstallReconcileWorkflowRef `json:"active_deployments,omitempty"`
	ExemptRunbooks    []InstallReconcileWorkflowRef `json:"exempt_runbooks,omitempty"`
	AppConfigID       string                        `json:"app_config_id"`
	InputsID          string                        `json:"inputs_id,omitempty"`
	InputsUpdatedAt   *time.Time                    `json:"inputs_updated_at,omitempty"`
	BranchRun         *InstallOverviewCommit        `json:"branch_run,omitempty"`
	Resources         []InstallReconcileResource    `json:"resources"`
	LatestRun         *InstallReconcileRun          `json:"latest_run,omitempty"`
} // @name service.InstallReconcile

type StartReconcileRequest struct {
	Stage               int                       `json:"stage" validate:"min=1"`
	RequestID           string                    `json:"request_id" validate:"required,max=255"`
	ApprovalOption      app.InstallApprovalOption `json:"approval_option,omitempty" swaggertype:"string"`
	ExpectedAppConfigID string                    `json:"expected_app_config_id" validate:"required"`
	ExpectedInputsID    string                    `json:"expected_inputs_id,omitempty"`
	Restart             bool                      `json:"restart,omitempty"`
}

type StartReconcileResult struct {
	WorkflowID string
	Created    bool
	Restarting bool
	Resources  []string
}

func NeedsReconcile(res *InstallResourceSyncStatusResource) bool {
	if res.Kind == InstallResourceSyncStatusResourceKindStack || res.ExpectedConfigID == "" {
		return false
	}
	switch res.Category {
	case InstallResourceSyncStatusCategoryChangesNotApplied, InstallResourceSyncStatusCategoryStateDriftDetected:
		return true
	case InstallResourceSyncStatusCategoryUnknown:
		return res.Kind == InstallResourceSyncStatusResourceKindSandbox || res.ExpectedBuildID != ""
	}
	return false
}

func (s *Helpers) ReadReconcile(ctx context.Context, install *app.Install) (*InstallReconcile, error) {
	status, st, err := s.readWithState(ctx, install, false, true)
	if err != nil {
		return nil, err
	}
	hooks, err := s.reconcileHooks(ctx, install.AppConfigID)
	if err != nil {
		return nil, err
	}
	out := &InstallReconcile{
		Mode:        install.EffectiveReconcileMode(),
		AppConfigID: install.AppConfigID,
		Resources:   []InstallReconcileResource{},
	}
	blocking, exempt, err := s.installs.ActiveReconcileBlockingWorkflows(ctx, install.ID)
	if err != nil {
		return nil, err
	}
	out.ActiveDeployments = workflowRefs(blocking)
	out.ExemptRunbooks = workflowRefs(exempt)
	out.Draining = out.Mode != app.InstallReconcileModeOff && len(out.ActiveDeployments) > 0

	var keepsDrifting map[string]int
	if out.Mode == app.InstallReconcileModeContinuous {
		keepsDrifting, err = s.keepsDriftingCounts(ctx, install.OrgID, install.ID)
		if err != nil {
			return nil, err
		}
	}
	if st.inputs != nil {
		out.InputsID = st.inputs.ID
		created := st.inputs.CreatedAt
		out.InputsUpdatedAt = &created
	}
	if out.BranchRun, err = s.branchRunForConfig(ctx, install.OrgID, install.AppConfigID); err != nil {
		return nil, err
	}

	stages := st.reconcileStages()
	for i := range status.Resources {
		res := status.Resources[i]
		if res.Kind == InstallResourceSyncStatusResourceKindStack {
			continue
		}
		row := InstallReconcileResource{
			InstallResourceSyncStatusResource: res,
			Stage:                             stages[res.ID],
			NeedsReconcile:                    NeedsReconcile(&res),
			Hooks:                             []InstallReconcileHook{},
		}
		switch res.Kind {
		case InstallResourceSyncStatusResourceKindSandbox:
			if st.sandboxCheck != nil {
				row.StateCheckedAt = &st.sandboxCheck.CreatedAt
			}
			row.Hooks = hooks.sandbox
		default:
			if check := st.driftChecks[res.ID]; check != nil {
				row.StateCheckedAt = &check.CreatedAt
			}
			row.Hooks = hooks.component(res.ComponentID)
		}
		if count := keepsDrifting[res.ID]; count >= continuousStateDriftLimit {
			row.KeepsDrifting = true
			row.KeepsDriftingReason = fmt.Sprintf("Reconciled for state drift %d times in the last hour.", count)
		}
		out.Resources = append(out.Resources, row)
	}
	slices.SortStableFunc(out.Resources, func(a, b InstallReconcileResource) int {
		if a.Stage != b.Stage {
			return a.Stage - b.Stage
		}
		return strings.Compare(a.Name, b.Name)
	})

	if err := s.applyLatestReconcile(ctx, install, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (st *installResourceSyncStatusState) reconcileStages() map[string]int {
	stages := map[string]int{}
	if st.sandbox != nil {
		stages[st.sandbox.ID] = 1
	}
	byComponent := map[string]int{}
	var visit func(componentID string, seen map[string]bool) int
	visit = func(componentID string, seen map[string]bool) int {
		if stage, ok := byComponent[componentID]; ok {
			return stage
		}
		stage := 2
		if seen[componentID] {
			return stage
		}
		seen[componentID] = true
		if target := st.targets[componentID]; target != nil {
			deps, _ := st.directDependencies(componentID, target.Config)
			for _, dep := range deps {
				stage = max(stage, visit(dep, seen)+1)
			}
		}
		byComponent[componentID] = stage
		return stage
	}
	for _, ic := range st.components {
		stages[ic.ID] = visit(ic.ComponentID, map[string]bool{})
	}
	return stages
}

type reconcileHookSet struct {
	sandbox    []InstallReconcileHook
	components map[string][]InstallReconcileHook
}

func (h reconcileHookSet) component(componentID string) []InstallReconcileHook {
	if hooks := h.components[componentID]; hooks != nil {
		return hooks
	}
	return []InstallReconcileHook{}
}

func (s *Helpers) reconcileHooks(ctx context.Context, appConfigID string) (reconcileHookSet, error) {
	set := reconcileHookSet{sandbox: []InstallReconcileHook{}, components: map[string][]InstallReconcileHook{}}
	if appConfigID == "" {
		return set, nil
	}
	var cfgs []app.ActionWorkflowConfig
	if err := s.db.WithContext(ctx).
		Preload("Triggers").
		Preload("ActionWorkflow").
		Where(app.ActionWorkflowConfig{AppConfigID: appConfigID}).
		Find(&cfgs).Error; err != nil {
		return set, fmt.Errorf("unable to get lifecycle actions: %w", err)
	}
	type indexed struct {
		hook  InstallReconcileHook
		index int
	}
	collect := func(trigger app.ActionWorkflowTriggerType, componentID string) []InstallReconcileHook {
		var found []indexed
		for i := range cfgs {
			cfg := &cfgs[i]
			for _, t := range cfg.Triggers {
				if t.Type == trigger && t.ComponentID.ValueString() == componentID {
					found = append(found, indexed{InstallReconcileHook{Name: cfg.ActionWorkflow.Name, Trigger: trigger}, t.Index})
				}
			}
		}
		slices.SortStableFunc(found, func(a, b indexed) int { return a.index - b.index })
		hooks := make([]InstallReconcileHook, 0, len(found))
		for _, f := range found {
			hooks = append(hooks, f.hook)
		}
		return hooks
	}
	for _, trigger := range []app.ActionWorkflowTriggerType{
		app.ActionWorkflowTriggerTypePreReprovisionSandbox,
		app.ActionWorkflowTriggerTypePreSecretsSync,
		app.ActionWorkflowTriggerTypePostSecretsSync,
		app.ActionWorkflowTriggerTypePostReprovisionSandbox,
	} {
		set.sandbox = append(set.sandbox, collect(trigger, "")...)
	}
	componentIDs := map[string]bool{}
	for _, cfg := range cfgs {
		for _, t := range cfg.Triggers {
			if id := t.ComponentID.ValueString(); id != "" {
				componentIDs[id] = true
			}
		}
	}
	for id := range componentIDs {
		hooks := append(collect(app.ActionWorkflowTriggerTypePreDeployComponent, id),
			collect(app.ActionWorkflowTriggerTypePostDeployComponent, id)...)
		if len(hooks) > 0 {
			set.components[id] = hooks
		}
	}
	return set, nil
}

func (s *Helpers) branchRunForConfig(ctx context.Context, orgID, appConfigID string) (*InstallOverviewCommit, error) {
	if appConfigID == "" {
		return nil, nil
	}
	var run app.AppBranchRun
	err := s.db.WithContext(ctx).
		Preload("VCSConnectionCommit").
		Where(app.AppBranchRun{OrgID: orgID, AppConfigID: appConfigID}).
		Order("created_at DESC, id DESC").
		First(&run).Error
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("unable to get app branch run: %w", err)
	}
	return CommitFromRun(&run), nil
}

func (s *Helpers) applyLatestReconcile(ctx context.Context, install *app.Install, out *InstallReconcile) error {
	var wf app.Workflow
	err := s.db.WithContext(ctx).
		Where(app.Workflow{OrgID: install.OrgID, OwnerID: install.ID, OwnerType: "installs", Type: app.WorkflowTypeReconcile}).
		Order("created_at DESC").
		First(&wf).Error
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("unable to get latest reconcile: %w", err)
	}
	run := &InstallReconcileRun{
		WorkflowID:  wf.ID,
		Status:      wf.Status.Status,
		Description: wf.Status.StatusHumanDescription,
		Active:      wf.FinishedAt.IsZero() && wf.Status.Status != app.StatusSuccess && wf.Status.Status != app.StatusCancelled,
		CreatedAt:   wf.CreatedAt,
	}
	if !wf.FinishedAt.IsZero() {
		finished := wf.FinishedAt
		run.FinishedAt = &finished
	}
	if v := wf.Metadata[reconcileRestartStageMetadataKey]; v != nil && (run.Active || time.Since(wf.FinishedAt) < time.Minute) {
		run.RestartStage, _ = strconv.Atoi(*v)
	}
	var target app.ReconcileTarget
	if wf.Request != nil {
		run.AppConfigID = wf.Request.PinnedAppConfigID
		if wf.Request.Reconcile != nil {
			target = *wf.Request.Reconcile
		}
	}
	run.Stage = target.Stage
	run.Trigger = target.Trigger
	run.InputsID = target.InputsID
	if run.BranchRun, err = s.branchRunForConfig(ctx, install.OrgID, run.AppConfigID); err != nil {
		return err
	}
	out.LatestRun = run
	if !run.Active {
		return nil
	}

	var steps []app.WorkflowStep
	if err := s.db.WithContext(ctx).
		Where(app.WorkflowStep{InstallWorkflowID: wf.ID}).
		Order("group_idx, idx, created_at").
		Find(&steps).Error; err != nil {
		return fmt.Errorf("unable to get reconcile steps: %w", err)
	}
	stepsByResource := map[string][]app.WorkflowStep{}
	cursor := -1
	for _, step := range steps {
		id := ""
		if v := step.Metadata[ReconcileResourceStepMetadataKey]; v != nil {
			id = *v
		}
		if id == "" || step.Retried {
			continue
		}
		stepsByResource[id] = append(stepsByResource[id], step)
		cursor = max(cursor, slices.Index(target.ResourceIDs, id))
	}
	for i := range out.Resources {
		res := &out.Resources[i]
		pos := slices.Index(target.ResourceIDs, res.ID)
		if pos < 0 {
			continue
		}
		resSteps := stepsByResource[res.ID]
		switch {
		case len(resSteps) > 0:
			res.Phase, res.PhaseStepID = reconcileStepPhase(resSteps)
		case pos < cursor:
			res.Phase = InstallReconcilePhaseSkipped
		case res.NeedsReconcile:
			res.Phase = InstallReconcilePhasePending
		}
	}
	return nil
}

func reconcileStepPhase(steps []app.WorkflowStep) (InstallReconcilePhase, string) {
	done := true
	for _, step := range steps {
		switch step.Status.Status {
		case app.AwaitingApproval:
			return InstallReconcilePhaseAwaitingApproval, step.ID
		case app.StatusError, app.StatusFailedPendingRetry:
			return InstallReconcilePhaseFailed, step.ID
		case app.StatusSuccess, app.StatusUserSkipped, app.StatusAutoSkipped, app.StatusDiscarded, app.StatusNotAttempted:
		default:
			done = false
		}
	}
	if done {
		return InstallReconcilePhaseReconciled, ""
	}
	for _, step := range steps {
		if step.Status.Status != app.StatusSuccess && step.Status.Status != app.StatusPending {
			return InstallReconcilePhaseReconciling, step.ID
		}
	}
	return InstallReconcilePhaseReconciling, steps[0].ID
}

func (s *Helpers) StartReconcile(ctx context.Context, orgID, installID string, req *StartReconcileRequest) (*StartReconcileResult, error) {
	var install app.Install
	if err := s.db.WithContext(ctx).Where(app.Install{ID: installID, OrgID: orgID}).First(&install).Error; err != nil {
		if isNotFound(err) {
			return nil, stderr.ErrNotFound{Err: err, Description: "install not found"}
		}
		return nil, fmt.Errorf("unable to get install: %w", err)
	}
	switch req.ApprovalOption {
	case "", app.InstallApprovalOptionPrompt, app.InstallApprovalOptionApproveAll:
	default:
		return nil, stderr.ErrUser{Err: fmt.Errorf("invalid approval option %q", req.ApprovalOption), Description: "approval_option must be prompt or approve-all"}
	}
	hash, err := request.Hash(struct {
		Stage               int    `json:"stage"`
		ApprovalOption      string `json:"approval_option"`
		ExpectedAppConfigID string `json:"expected_app_config_id"`
		ExpectedInputsID    string `json:"expected_inputs_id"`
	}{req.Stage, string(req.ApprovalOption), req.ExpectedAppConfigID, req.ExpectedInputsID})
	if err != nil {
		return nil, err
	}

	if req.Restart {
		active, err := s.installs.ActiveReconcileWorkflow(ctx, install.ID)
		if err != nil {
			return nil, err
		}
		if active != nil {
			if err := s.requestRestart(ctx, active.ID, req); err != nil {
				return nil, err
			}
			return &StartReconcileResult{WorkflowID: active.ID, Restarting: true}, nil
		}
	}

	var target *app.ReconcileTarget
	metadata := map[string]string{
		app.WorkflowMetadataKeyResolveDrift: "true",
		"skip_components":                   "true",
		"reconcile_stage":                   strconv.Itoa(req.Stage),
	}
	wf, created, err := s.installs.RunIdempotentInstallWorkflow(ctx, installhelpers.IdempotentInstallWorkflowRequest{
		InstallID: install.ID, WorkflowType: app.WorkflowTypeReconcile, Metadata: metadata,
		RequestID: req.RequestID, RequestHash: hash, Operation: "reconcile",
		QueueName: installhelpers.InstallWorkflowsQueueName,
	}, &installhelpers.IdempotentInstallWorkflowHooks{
		Prepare: func(tx *gorm.DB) (map[string]string, error) {
			scoped := s.WithDB(tx)
			locked, err := driftresolution.LockInstall(ctx, tx, install.ID)
			if err != nil {
				return nil, err
			}
			if locked.AppConfigID != req.ExpectedAppConfigID {
				return nil, stderr.ErrConflict{Err: fmt.Errorf("app config moved to %s", locked.AppConfigID), Description: "The install's desired app branch run changed. Review the Reconcile page again and restart."}
			}
			install.AppConfigID = locked.AppConfigID
			view, err := scoped.ReadReconcile(ctx, &install)
			if err != nil {
				return nil, err
			}
			if view.InputsID != req.ExpectedInputsID {
				return nil, stderr.ErrConflict{Err: fmt.Errorf("inputs moved to %s", view.InputsID), Description: "Install inputs changed. Review the Reconcile page again and restart."}
			}
			if view.LatestRun != nil && view.LatestRun.Active {
				return nil, stderr.ErrConflict{Err: fmt.Errorf("reconcile %s is active", view.LatestRun.WorkflowID), Description: "A reconciliation is already running on this install."}
			}
			running, err := scoped.installs.ActiveDeployWorkflows(ctx, install.ID)
			if err != nil {
				return nil, err
			}
			if len(running) > 0 {
				names := make([]string, 0, len(running))
				for _, wf := range running {
					names = append(names, fmt.Sprintf("%s (%s)", wf.Type.Name(), wf.ID))
				}
				return nil, stderr.ErrConflict{
					Err:         fmt.Errorf("active deployments: %s", strings.Join(names, ", ")),
					Description: "Other deployments are running on this install: " + strings.Join(names, ", ") + ". Wait for them to finish or cancel them first.",
				}
			}
			target = &app.ReconcileTarget{Stage: req.Stage, InputsID: view.InputsID, Trigger: "manual"}
			if view.BranchRun != nil {
				target.AppBranchRunID = view.BranchRun.RunID
			}
			maxStage := 0
			for _, res := range view.Resources {
				maxStage = max(maxStage, res.Stage)
				if res.Stage >= req.Stage {
					target.ResourceIDs = append(target.ResourceIDs, res.ID)
				}
			}
			if req.Stage > maxStage {
				return nil, stderr.ErrUser{Err: fmt.Errorf("stage %d does not exist", req.Stage), Description: fmt.Sprintf("This install has %d stages.", maxStage)}
			}
			if !slices.ContainsFunc(view.Resources, func(r InstallReconcileResource) bool { return r.Stage >= req.Stage && r.NeedsReconcile }) {
				return nil, stderr.ErrUser{Err: errors.New("nothing to reconcile"), Description: fmt.Sprintf("Every resource from stage %d onward is in sync.", req.Stage)}
			}
			return nil, nil
		},
		AfterCreate: func(tx *gorm.DB, wf *app.Workflow) error {
			wf.Request.Reconcile = target
			columns := []string{"request"}
			if req.ApprovalOption != "" {
				wf.ApprovalOption = req.ApprovalOption
				columns = append(columns, "approval_option")
			}
			return tx.WithContext(ctx).Model(wf).Select(columns).Updates(wf).Error
		},
	})
	if err != nil {
		return nil, err
	}
	result := &StartReconcileResult{WorkflowID: wf.ID, Created: created}
	if target != nil {
		result.Resources = target.ResourceIDs
	}
	return result, nil
}
