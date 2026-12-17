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
	InstallReconcilePhaseNotApplied       InstallReconcilePhase = "not-applied"
)

type InstallReconcileHook struct {
	Name    string                        `json:"name"`
	Trigger app.ActionWorkflowTriggerType `json:"trigger" swaggertype:"string"`
} // @name service.InstallReconcileHook

type InstallReconcileWorkflowRef struct {
	Sequence   int              `json:"sequence,omitempty"`
	WorkflowID string           `json:"workflow_id"`
	Type       app.WorkflowType `json:"type" swaggertype:"string"`
	Name       string           `json:"name"`
	Status     app.Status       `json:"status" swaggertype:"string"`
} // @name service.InstallReconcileWorkflowRef

type InstallReconcileResource struct {
	InstallResourceSyncStatusResource
	DependentIDs        []string               `json:"dependent_ids,omitempty"`
	FrozenBy            []string               `json:"frozen_by,omitempty"`
	FrozenUpstreams     []string               `json:"frozen_upstreams,omitempty"`
	Stage               int                    `json:"stage"`
	NeedsReconcile      bool                   `json:"needs_reconcile"`
	StateCheckedAt      *time.Time             `json:"state_checked_at,omitempty"`
	Hooks               []InstallReconcileHook `json:"hooks"`
	Phase               InstallReconcilePhase  `json:"phase,omitempty"`
	PhaseStepID         string                 `json:"phase_step_id,omitempty"`
	FailureCount        int                    `json:"failure_count"`
	StepName            string                 `json:"step_name,omitempty"`
	KeepsDrifting       bool                   `json:"keeps_drifting,omitempty"`
	KeepsDriftingReason string                 `json:"keeps_drifting_reason,omitempty"`
	driftCheckID        string
} // @name service.InstallReconcileResource

type InstallReconcileRun struct {
	ID                string                        `json:"id"`
	Workflows         []InstallReconcileWorkflowRef `json:"workflows"`
	StartedAt         *time.Time                    `json:"started_at,omitempty"`
	WorkflowID        string                        `json:"workflow_id"`
	Status            app.Status                    `json:"status" swaggertype:"string"`
	Description       string                        `json:"description,omitempty"`
	Active            bool                          `json:"active"`
	Stage             int                           `json:"stage"`
	Trigger           string                        `json:"trigger,omitempty"`
	AppConfigID       string                        `json:"app_config_id"`
	InputsID          string                        `json:"inputs_id,omitempty"`
	BranchRun         *InstallOverviewCommit        `json:"branch_run,omitempty"`
	CreatedAt         time.Time                     `json:"created_at"`
	FinishedAt        *time.Time                    `json:"finished_at,omitempty"`
	RestartStage      int                           `json:"restart_stage,omitempty"`
	FollowUp          bool                          `json:"follow_up,omitempty"`
	HandoffFailed     bool                          `json:"handoff_failed,omitempty"`
	ActorID           string                        `json:"actor_id,omitempty"`
	StartReason       string                        `json:"start_reason,omitempty"`
	Incoming          []app.ReconcileSource         `json:"incoming,omitempty"`
	IncomingTruncated bool                          `json:"incoming_truncated,omitempty"`
	Evidence          *app.ReconcileEvidence        `json:"evidence,omitempty"`
	ChangeSummary     *ReconcileChangeSummary       `json:"change_summary,omitempty"`
	DriftedCount      int                           `json:"drifted_count,omitempty"`
	restartActor      string
	Predecessor       string             `json:"predecessor,omitempty"`
	DriftKind         string             `json:"drift_kind,omitempty"`
	Attempts          []ReconcileAttempt `json:"attempts,omitempty"`
	resourceIDs       []string

	InputChanges  map[string]map[string]InstallResourceSyncStatusChangedInput  `json:"input_changes,omitempty"`
	OutputChanges map[string]map[string]InstallResourceSyncStatusChangedOutput `json:"output_changes,omitempty"`
} // @name service.InstallReconcileRun

type InstallReconcile struct {
	Freezes               []app.InstallReconcileFreeze       `json:"freezes,omitempty"`
	RetryBlockedByFreeze  bool                               `json:"retry_blocked_by_freeze,omitempty"`
	Convergence           string                             `json:"convergence" enums:"in-sync,drifted,unknown"`
	InSyncCount           int                                `json:"in_sync_count"`
	DriftedCount          int                                `json:"drifted_count"`
	UnknownCount          int                                `json:"unknown_count"`
	ActiveCycleID         string                             `json:"active_cycle_id,omitempty"`
	LastSuccessfulCycleID string                             `json:"last_successful_cycle_id,omitempty"`
	PendingChanges        bool                               `json:"pending_changes"`
	Mode                  app.InstallReconcileMode           `json:"mode" swaggertype:"string"`
	Draining              bool                               `json:"draining,omitempty"`
	ActiveDeployments     []InstallReconcileWorkflowRef      `json:"active_deployments,omitempty"`
	ExemptRunbooks        []InstallReconcileWorkflowRef      `json:"exempt_runbooks,omitempty"`
	AppConfigID           string                             `json:"app_config_id"`
	InputsID              string                             `json:"inputs_id,omitempty"`
	InputsUpdatedAt       *time.Time                         `json:"inputs_updated_at,omitempty"`
	BranchRun             *InstallOverviewCommit             `json:"branch_run,omitempty"`
	Stack                 *InstallResourceSyncStatusResource `json:"stack,omitempty"`
	Resources             []InstallReconcileResource         `json:"resources"`
	LatestRun             *InstallReconcileRun               `json:"latest_run,omitempty"`
} // @name service.InstallReconcile

type StartReconcileRequest struct {
	Stage               int                       `json:"stage" validate:"min=1"`
	RequestID           string                    `json:"request_id" validate:"required,max=255"`
	ApprovalOption      app.InstallApprovalOption `json:"approval_option,omitempty" swaggertype:"string"`
	ExpectedAppConfigID string                    `json:"expected_app_config_id" validate:"required"`
	ExpectedInputsID    string                    `json:"expected_inputs_id,omitempty"`
	predecessor         string
}

type StartReconcileResult struct {
	CycleID    string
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
	out, err := s.reconcileState(ctx, install, stateRead{stackDiff: true})
	if err != nil {
		return nil, err
	}
	hooks, err := s.reconcileHooks(ctx, install.AppConfigID)
	if err != nil {
		return nil, err
	}
	for i := range out.Resources {
		r := &out.Resources[i]
		if r.Kind == InstallResourceSyncStatusResourceKindSandbox {
			r.Hooks = hooks.sandbox
		} else {
			r.Hooks = hooks.component(r.ComponentID)
		}
	}
	if out.BranchRun, err = s.branchRunForConfig(ctx, install.OrgID, install.AppConfigID); err != nil {
		return nil, err
	}
	if err := s.populatePendingRuns(ctx, install, out); err != nil {
		return nil, err
	}
	if err := s.applyLatestReconcile(ctx, install, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Helpers) reconcileState(ctx context.Context, install *app.Install, opts stateRead) (*InstallReconcile, error) {
	status, st, err := s.evaluate(ctx, install, opts)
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
	stages, children := st.reconcileGraph()
	for i := range status.Resources {
		res := status.Resources[i]
		if res.Kind == InstallResourceSyncStatusResourceKindStack {
			if opts.stackDiff {
				res.AppliedDeployAt = res.appliedAt
				out.Stack = &res
			}
			continue
		}
		row := InstallReconcileResource{
			InstallResourceSyncStatusResource: res,
			Stage:                             stages[res.ID],
			NeedsReconcile:                    NeedsReconcile(&res),
		}
		switch res.Kind {
		case InstallResourceSyncStatusResourceKindSandbox:
			if st.sandboxCheck != nil {
				row.StateCheckedAt = &st.sandboxCheck.CreatedAt
				row.driftCheckID = st.sandboxCheck.ID
			}
		default:
			if check := st.driftChecks[res.ID]; check != nil {
				row.StateCheckedAt = &check.CreatedAt
				row.driftCheckID = check.ID
			}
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
	if err := s.db.WithContext(ctx).Where(app.InstallReconcileFreeze{OrgID: install.OrgID, InstallID: install.ID}).Where(activeFreeze).Order("created_at, id").Find(&out.Freezes).Error; err != nil {
		return nil, err
	}
	out.applyFreezes(children, st.stack, opts.stackDiff)
	return out, nil
}

func (st *installResourceSyncStatusState) reconcileGraph() (map[string]int, map[string][]string) {
	stages := map[string]int{}
	children := map[string][]string{}
	ids := map[string]string{}
	for _, ic := range st.components {
		ids[ic.ComponentID] = ic.ID
	}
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
			deps, sandbox := st.directDependencies(componentID, target.Config)
			if sandbox && st.sandbox != nil && ids[componentID] != "" {
				children[st.sandbox.ID] = append(children[st.sandbox.ID], ids[componentID])
			}
			for _, dep := range deps {
				if ids[dep] != "" && ids[componentID] != "" {
					children[ids[dep]] = append(children[ids[dep]], ids[componentID])
				}
				stage = max(stage, visit(dep, seen)+1)
			}
		}
		byComponent[componentID] = stage
		return stage
	}
	for _, ic := range st.components {
		stages[ic.ID] = visit(ic.ComponentID, map[string]bool{})
	}
	return stages, children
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

func (s *Helpers) reconcileDecision(ctx context.Context, install *app.Install) (*InstallReconcile, error) {
	view, err := s.reconcileState(ctx, install, stateRead{})
	if err != nil {
		return nil, err
	}
	view.LatestRun, err = s.LatestReconcileCycle(ctx, install)
	return view, err
}

func (s *Helpers) applyLatestReconcile(ctx context.Context, install *app.Install, out *InstallReconcile) error {
	runs, err := s.reconcileRuns(ctx, install, s.cycles(ctx, install), 1)
	if err != nil || len(runs) == 0 {
		return err
	}
	run := &runs[0]
	out.LatestRun = run
	if !run.Active || run.WorkflowID == "" {
		return nil
	}
	return s.applyReconcileSteps(ctx, run, out)
}

func reconcileRun(c *app.InstallReconcileCycle, workflows []app.Workflow) InstallReconcileRun {
	run := InstallReconcileRun{
		ID: c.ID, Workflows: workflowRefs(workflows), ActorID: c.RequestedByID,
		CreatedAt:   c.CreatedAt,
		Predecessor: c.PredecessorCycleID, Incoming: c.Incoming, IncomingTruncated: c.IncomingTruncated, FollowUp: c.FollowUpRequested,
		Stage: c.Stage, Trigger: c.Trigger, InputsID: c.InputsID, AppConfigID: c.AppConfigID, DriftKind: c.DriftKind,
		StartReason: c.StartReason, Evidence: c.Evidence, resourceIDs: c.ResourceIDs,
		ChangeSummary: summarizeChanges(c),
	}
	if c.Evidence != nil {
		run.DriftedCount = len(c.Evidence.Resources)
	}
	if len(workflows) == 0 {
		return run
	}
	for i := range workflows {
		if !workflows[i].StartedAt.IsZero() {
			run.StartedAt = &workflows[i].StartedAt
			break
		}
	}
	wf := workflows[len(workflows)-1]
	run.Status, run.Description = wf.Status.Status, wf.Status.StatusHumanDescription
	if !wf.FinishedAt.IsZero() {
		run.FinishedAt = &wf.FinishedAt
	} else if run.Status == app.StatusSuccess || run.Status == app.StatusCancelled || wf.DeletedAt != 0 {
		run.FinishedAt = &wf.UpdatedAt
	} else {
		run.Active = true
	}
	if wf.DeletedAt != 0 {
		return run
	}
	run.WorkflowID = wf.ID
	run.HandoffFailed = wf.Metadata[handoffFailedKey] != nil
	if v := wf.Metadata[restartActorKey]; v != nil {
		run.restartActor = *v
	}
	if v := wf.Metadata[reconcileRestartStageMetadataKey]; v != nil && !run.HandoffFailed {
		run.RestartStage, _ = strconv.Atoi(*v)
	}
	return run
}

func (s *Helpers) applyReconcileSteps(ctx context.Context, run *InstallReconcileRun, out *InstallReconcile) error {
	var steps []app.WorkflowStep
	if err := s.db.WithContext(ctx).
		Where(app.WorkflowStep{InstallWorkflowID: run.WorkflowID}).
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
		cursor = max(cursor, slices.Index(run.resourceIDs, id))
	}
	for i := range out.Resources {
		res := &out.Resources[i]
		pos := slices.Index(run.resourceIDs, res.ID)
		if pos < 0 {
			continue
		}
		resSteps := stepsByResource[res.ID]
		switch {
		case len(resSteps) > 0:
			res.Phase, res.PhaseStepID = reconcileStepPhase(resSteps)
			for _, step := range resSteps {
				if step.ID == res.PhaseStepID {
					res.StepName = step.Name
				}
			}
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
	notApplied := false
	for _, step := range steps {
		switch step.Status.Status {
		case app.AwaitingApproval:
			return InstallReconcilePhaseAwaitingApproval, step.ID
		case app.StatusError, app.StatusFailedPendingRetry:
			return InstallReconcilePhaseFailed, step.ID
		case app.StatusUserSkipped, app.StatusDiscarded, app.StatusNotAttempted:
			notApplied = true
		case app.StatusSuccess, app.StatusAutoSkipped:
		default:
			done = false
		}
	}
	if done {
		if notApplied {
			return InstallReconcilePhaseNotApplied, ""
		}
		return InstallReconcilePhaseReconciled, ""
	}
	for _, step := range steps {
		if step.Status.Status != app.StatusSuccess && step.Status.Status != app.StatusPending {
			return InstallReconcilePhaseReconciling, step.ID
		}
	}
	return InstallReconcilePhaseReconciling, steps[0].ID
}

func (req *StartReconcileRequest) validateApproval() error {
	switch req.ApprovalOption {
	case "", app.InstallApprovalOptionPrompt, app.InstallApprovalOptionApproveAll:
		return nil
	default:
		return stderr.ErrUser{Err: fmt.Errorf("invalid approval option %q", req.ApprovalOption), Description: "approval_option must be prompt or approve-all"}
	}
}

func (req *StartReconcileRequest) hash(cycleID, workflowID string) (string, error) {
	return request.Hash(struct {
		Stage               int    `json:"stage"`
		ApprovalOption      string `json:"approval_option"`
		ExpectedAppConfigID string `json:"expected_app_config_id"`
		ExpectedInputsID    string `json:"expected_inputs_id"`
		RetryCycleID        string `json:"retry_cycle_id,omitempty"`
		ExpectedWorkflowID  string `json:"expected_workflow_id,omitempty"`
	}{req.Stage, string(req.ApprovalOption), req.ExpectedAppConfigID, req.ExpectedInputsID, cycleID, workflowID})
}

func (s *Helpers) RestartReconcile(ctx context.Context, install *app.Install, cycleID, workflowID string, req *StartReconcileRequest) (*StartReconcileResult, error) {
	if err := req.validateApproval(); err != nil {
		return nil, err
	}
	view, err := s.reconcileDecision(ctx, install)
	if err != nil {
		return nil, err
	}
	active := view.LatestRun
	if active == nil || active.ID != cycleID || !active.Active || active.WorkflowID != workflowID ||
		view.AppConfigID != req.ExpectedAppConfigID || view.InputsID != req.ExpectedInputsID ||
		!slices.ContainsFunc(view.Resources, func(r InstallReconcileResource) bool { return r.Stage == req.Stage }) {
		return nil, stderr.ErrConflict{Err: errors.New("stale restart"), Description: "The cycle, stage or target changed. Review the latest state before restarting."}
	}
	if err := s.requestRestart(ctx, workflowID, req); err != nil {
		return nil, err
	}
	return &StartReconcileResult{CycleID: cycleID, WorkflowID: workflowID, Restarting: true}, nil
}

func (s *Helpers) RetryReconcile(ctx context.Context, install *app.Install, cycle *app.InstallReconcileCycle, workflowID, requestID string) (*StartReconcileResult, error) {
	req := StartReconcileRequest{Stage: cycle.Stage, ExpectedAppConfigID: cycle.AppConfigID, ExpectedInputsID: cycle.InputsID}
	hash, err := req.hash(cycle.ID, workflowID)
	if err != nil {
		return nil, err
	}
	return s.createReconcileExecution(ctx, install, requestID, hash, "", func(view *InstallReconcile, exec *reconcileExecution) error {
		if err := req.checkTarget(view); err != nil {
			return err
		}
		latest := view.LatestRun
		if latest == nil || latest.ID != cycle.ID || latest.WorkflowID != workflowID || latest.Status != app.StatusError || len(latest.resourceIDs) == 0 {
			return stderr.ErrConflict{Err: errors.New("stale cycle retry"), Description: "Only the latest failed cycle can retry against its original target. Review the current cycle and target."}
		}
		if view.retryTouchesFreeze() {
			return stderr.ErrConflict{Err: errors.New("frozen retry scope"), Description: "This cycle includes frozen resources. Start a new cycle to skip them."}
		}
		exec.retry = latest
		return nil
	})
}

func (s *Helpers) StartReconcile(ctx context.Context, orgID, installID string, req *StartReconcileRequest) (*StartReconcileResult, error) {
	var install app.Install
	if err := s.db.WithContext(ctx).Where(app.Install{ID: installID, OrgID: orgID}).First(&install).Error; err != nil {
		if isNotFound(err) {
			return nil, stderr.ErrNotFound{Err: err, Description: "install not found"}
		}
		return nil, fmt.Errorf("unable to get install: %w", err)
	}
	if err := req.validateApproval(); err != nil {
		return nil, err
	}
	hash, err := req.hash("", "")
	if err != nil {
		return nil, err
	}
	return s.createReconcileExecution(ctx, &install, req.RequestID, hash, req.ApprovalOption, func(view *InstallReconcile, exec *reconcileExecution) error {
		if err := req.checkTarget(view); err != nil {
			return err
		}
		exec.target = view.pinTarget(req.Stage, "manual", "", req.predecessor, app.ReconcileSource{})
		if req.predecessor != "" && len(exec.target.Evidence.Resources) == 0 {
			return errRestartEmpty
		}
		if len(exec.target.Evidence.Resources) == 0 && slices.ContainsFunc(view.Resources, func(r InstallReconcileResource) bool {
			return r.Stage >= req.Stage && len(r.FrozenBy) > 0
		}) {
			return stderr.ErrConflict{Err: errors.New("frozen scope"), Description: "No work is eligible. Unfreeze resources to include them in reconciliation."}
		}
		if len(exec.target.ResourceIDs) == 0 {
			return stderr.ErrUser{Err: fmt.Errorf("stage %d does not exist", req.Stage), Description: fmt.Sprintf("Stage %d does not exist on this install.", req.Stage)}
		}
		if len(exec.target.Evidence.Resources) == 0 {
			return stderr.ErrUser{Err: errors.New("nothing to reconcile"), Description: fmt.Sprintf("Every resource from stage %d onward is in sync.", req.Stage)}
		}
		return nil
	})
}

func RequireReconcileMode(mode app.InstallReconcileMode) error {
	if mode != app.InstallReconcileModeManual && mode != app.InstallReconcileModeContinuous {
		return stderr.ErrConflict{Err: errors.New("reconcile mode is off"), Description: "Enable Manual or Continuous mode before starting a reconcile cycle."}
	}
	return nil
}

func (req *StartReconcileRequest) checkTarget(view *InstallReconcile) error {
	if view.AppConfigID != req.ExpectedAppConfigID {
		return stderr.ErrConflict{Err: fmt.Errorf("app config moved to %s", view.AppConfigID), Description: "The install's desired app branch run changed. Review the Reconcile page again and restart."}
	}
	if view.InputsID != req.ExpectedInputsID {
		return stderr.ErrConflict{Err: fmt.Errorf("inputs moved to %s", view.InputsID), Description: "Install inputs changed. Review the Reconcile page again and restart."}
	}
	latest := view.LatestRun
	if req.predecessor != "" && (latest == nil || latest.ID != req.predecessor) {
		return stderr.ErrConflict{Err: errors.New("stale restart"), Description: "The cycle changed. Review the latest cycle before restarting."}
	}
	if latest != nil && (latest.Active || (latest.RestartStage != 0 && req.predecessor != latest.ID)) {
		return stderr.ErrConflict{Err: fmt.Errorf("reconcile %s is active", latest.WorkflowID), Description: "A reconciliation is already running on this install."}
	}
	if running := view.ActiveDeployments; len(running) > 0 {
		names := make([]string, 0, len(running))
		for _, wf := range running {
			names = append(names, fmt.Sprintf("%s (%s)", wf.Type.Name(), wf.WorkflowID))
		}
		return stderr.ErrConflict{Err: fmt.Errorf("active deployments: %s", strings.Join(names, ", ")), Description: "Other deployments are running on this install: " + strings.Join(names, ", ") + ". Wait for them to finish or cancel them first."}
	}
	return RequireReconcileMode(view.Mode)
}

type reconcileExecution struct {
	target *app.ReconcileTarget
	retry  *InstallReconcileRun
}

func (s *Helpers) createReconcileExecution(ctx context.Context, install *app.Install, requestID, hash string, approval app.InstallApprovalOption, prepare func(*InstallReconcile, *reconcileExecution) error) (*StartReconcileResult, error) {
	var exec reconcileExecution
	var wake func()
	wf, created, err := s.installs.RunIdempotentInstallWorkflow(ctx, installhelpers.IdempotentInstallWorkflowRequest{
		InstallID: install.ID, WorkflowType: app.WorkflowTypeReconcile, Metadata: reconcileMetadata(),
		RequestID: requestID, RequestHash: hash, Operation: "reconcile",
		QueueName: installhelpers.InstallWorkflowsQueueName,
	}, &installhelpers.IdempotentInstallWorkflowHooks{
		Prepare: func(tx *gorm.DB) (map[string]string, error) {
			scoped := s.WithDB(tx)
			locked, err := driftresolution.LockInstall(ctx, tx, install.ID)
			if err != nil {
				return nil, err
			}
			install.AppConfigID = locked.AppConfigID
			install.ReconcileMode = locked.ReconcileMode
			view, err := scoped.reconcileDecision(ctx, install)
			if err != nil {
				return nil, err
			}
			return nil, prepare(view, &exec)
		},
		BeforeCreate: func(tx *gorm.DB, wf *app.Workflow) error {
			if approval != "" {
				wf.ApprovalOption = approval
			}
			return attachExecution(tx, wf, install, exec.target, exec.retry)
		},
		AfterCreate: func(tx *gorm.DB, wf *app.Workflow) error {
			var err error
			wake, err = s.installs.EnqueueReconcileHandoff(ctx, tx, install, []app.Workflow{*wf})
			return err
		},
	})
	if err != nil {
		return nil, err
	}
	if created {
		wake()
	}
	result := &StartReconcileResult{CycleID: wf.ReconcileCycleID, WorkflowID: wf.ID, Created: created}
	if exec.target != nil {
		result.Resources = exec.target.ResourceIDs
	}
	return result, nil
}
