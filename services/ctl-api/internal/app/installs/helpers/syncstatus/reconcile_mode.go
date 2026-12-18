package syncstatus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/keys"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/driftresolution"
	flowclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/client"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/request"
)

const (
	handoffFailedKey                    = "reconcile_handoff_failed"
	reconcileRestartStageMetadataKey    = "reconcile_restart_stage"
	reconcileRestartApprovalMetadataKey = "reconcile_restart_approval"
)

const (
	continuousStateDriftLimit  = 3
	continuousStateDriftWindow = time.Hour
)

var errCycleStarted = errors.New("a reconcile cycle started while handling a notification")
var errRestartEmpty = errors.New("no eligible work remains for restart")

type SetReconcileModeRequest struct {
	Mode                    app.InstallReconcileMode `json:"mode" validate:"required" swaggertype:"string"`
	CancelActiveDeployments bool                     `json:"cancel_active_deployments,omitempty"`
	ForceCancel             bool                     `json:"force_cancel,omitempty"`
}

func workflowRefs(wfs []app.Workflow) []InstallReconcileWorkflowRef {
	if len(wfs) == 0 {
		return nil
	}
	refs := make([]InstallReconcileWorkflowRef, 0, len(wfs))
	for _, wf := range wfs {
		if wf.DeletedAt != 0 {
			continue
		}
		name := wf.Name
		if name == "" {
			name = wf.Type.Name()
		}
		refs = append(refs, InstallReconcileWorkflowRef{
			Sequence:   wf.CycleSequence,
			WorkflowID: wf.ID,
			Type:       wf.Type,
			Name:       name,
			Status:     wf.Status.Status,
		})
	}
	return refs
}

func (s *Helpers) keepsDriftingCounts(ctx context.Context, orgID, installID string) (map[string]int, error) {
	cutoff := time.Now().Add(-continuousStateDriftWindow)
	var cycles []app.InstallReconcileCycle
	install := &app.Install{ID: installID, OrgID: orgID}
	if err := s.cycles(ctx, install).Where("mode = ?", "continuous").
		Where("created_at >= ?", cutoff).
		Find(&cycles).Error; err != nil {
		return nil, fmt.Errorf("unable to check recent continuous reconciles: %w", err)
	}
	var cycleIDs []string
	drifted := map[string]map[string]bool{}
	for _, target := range cycles {
		if target.Evidence != nil {
			ids := map[string]bool{}
			for _, r := range target.Evidence.Resources {
				if slices.Contains(r.Causes, "state-drift") {
					ids[r.ResourceID] = true
				}
			}
			if len(ids) == 0 {
				continue
			}
			drifted[target.ID] = ids
		} else if target.DriftKind != "state-drift" {
			continue
		}
		cycleIDs = append(cycleIDs, target.ID)
	}
	if len(cycleIDs) == 0 {
		return nil, nil
	}
	var steps []struct {
		CycleID    string
		ResourceID string
	}
	if err := s.executions(ctx, install).Joins("JOIN install_workflow_steps step ON step.install_workflow_id = install_workflows.id AND step.deleted_at=0").
		Select("DISTINCT reconcile_cycle_id AS cycle_id, step.metadata->'reconcile_resource_id' AS resource_id").
		Where("reconcile_cycle_id IN ? AND NOT coalesce(step.retried,false)", cycleIDs).
		Scan(&steps).Error; err != nil {
		return nil, fmt.Errorf("unable to check continuous reconcile steps: %w", err)
	}
	counts := map[string]int{}
	for _, step := range steps {
		resID := step.ResourceID
		if ids := drifted[step.CycleID]; resID == "" || (ids != nil && !ids[resID]) {
			continue
		}
		counts[resID]++
	}
	return counts, nil
}

func (s *Helpers) cancelWorkflow(ctx context.Context, workflowID string, force bool) error {
	if s.canceller == nil {
		return errors.New("workflow cancellation is unavailable")
	}
	if force {
		_, err := s.canceller.CancelWorkflow(ctx, &flowclient.CancelWorkflowRequest{InstallWorkflowID: workflowID})
		return err
	}
	_, err := s.canceller.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{InstallWorkflowID: workflowID})
	return err
}

func (s *Helpers) SetReconcileMode(ctx context.Context, orgID, installID string, req *SetReconcileModeRequest) (*InstallReconcile, error) {
	if !req.Mode.Valid() {
		return nil, stderr.ErrUser{
			Err:         fmt.Errorf("invalid reconcile mode %q", req.Mode),
			Description: "mode must be off, manual, or continuous",
		}
	}

	var install app.Install
	if err := s.db.WithContext(ctx).Where(app.Install{ID: installID, OrgID: orgID}).First(&install).Error; err != nil {
		if isNotFound(err) {
			return nil, stderr.ErrNotFound{Err: err, Description: "install not found"}
		}
		return nil, fmt.Errorf("unable to get install: %w", err)
	}

	blockers := func(scoped *Helpers) ([]app.Workflow, error) {
		if req.Mode == app.InstallReconcileModeOff {
			active, err := scoped.installs.ActiveReconcileWorkflow(ctx, installID)
			if active == nil || err != nil {
				return nil, err
			}
			return []app.Workflow{*active}, nil
		}
		blocking, _, err := scoped.installs.ActiveReconcileBlockingWorkflows(ctx, installID)
		return blocking, err
	}
	draining := map[string]bool{}
	if req.CancelActiveDeployments {
		workflows, err := blockers(s)
		if err != nil {
			return nil, err
		}
		for _, wf := range workflows {
			if err := s.cancelWorkflow(ctx, wf.ID, req.ForceCancel); err != nil {
				return nil, fmt.Errorf("unable to cancel workflow %s: %w", wf.ID, err)
			}
			draining[wf.ID] = true
		}
	}
	var wake func()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked, err := driftresolution.LockInstall(ctx, tx, installID)
		if err != nil {
			return err
		}
		install.AppConfigID = locked.AppConfigID
		workflows, err := blockers(s.WithDB(tx))
		if err != nil {
			return err
		}
		for _, wf := range workflows {
			if !draining[wf.ID] {
				return stderr.ErrConflict{Err: fmt.Errorf("workflow %s is active", wf.ID), Description: fmt.Sprintf("Stop %s (%s) before changing Reconcile mode.", wf.Type.Name(), wf.ID)}
			}
		}
		if req.Mode == app.InstallReconcileModeContinuous && len(workflows) > 0 {
			wake, err = s.installs.EnqueueReconcileHandoff(ctx, tx, &install, workflows)
			if err != nil {
				return err
			}
		}
		return tx.Model(&app.Install{}).Where(app.Install{ID: installID, OrgID: orgID}).Update("reconcile_mode", req.Mode).Error
	})
	if err != nil {
		return nil, err
	}
	install.ReconcileMode = req.Mode

	if wake != nil {
		wake()
	} else if req.Mode == app.InstallReconcileModeContinuous {
		if err := s.triggerContinuous(ctx, orgID, installID, "", 1, "", app.ReconcileSource{}); err != nil {
			s.l.Warn("unable to start continuous reconcile after mode switch",
				zap.String("install_id", installID), zap.Error(err))
		}
	}

	return s.ReadReconcileSummary(ctx, &install)
}

func (s *Helpers) MarkHandoffFailed(ctx context.Context, workflowID string) error {
	return s.db.WithContext(ctx).Model(&app.Workflow{}).Where(app.Workflow{ID: workflowID, Type: app.WorkflowTypeReconcile}).
		Update("metadata", gorm.Expr("coalesce(metadata, ''::hstore) || hstore(?, 'true')", handoffFailedKey)).Error
}

func (s *Helpers) DeploymentsDrained(ctx context.Context, installID string) error {
	mode, err := s.installs.InstallReconcileMode(ctx, installID)
	if err != nil || mode != app.InstallReconcileModeContinuous {
		return err
	}
	var install app.Install
	if err := s.db.WithContext(ctx).Select("org_id").Where(app.Install{ID: installID}).Take(&install).Error; err != nil {
		return err
	}
	return s.triggerContinuous(ctx, install.OrgID, installID, "", 1, "", app.ReconcileSource{})
}

func (s *Helpers) triggerContinuous(ctx context.Context, orgID, installID, driftKind string, fromStage int, predecessor string, source app.ReconcileSource) error {
	if fromStage < 1 {
		fromStage = 1
	}
	var install app.Install
	if err := s.db.WithContext(ctx).Where(app.Install{ID: installID, OrgID: orgID}).First(&install).Error; err != nil {
		if isNotFound(err) {
			return nil
		}
		return fmt.Errorf("unable to get install: %w", err)
	}
	if install.EffectiveReconcileMode() != app.InstallReconcileModeContinuous {
		return nil
	}

	requestID := fmt.Sprintf("continuous:%s:%d:%d", driftKind, fromStage, time.Now().UnixNano())
	if predecessor != "" {
		requestID = "follow-up:" + predecessor
	}
	hash, err := request.Hash(struct {
		Trigger   string `json:"trigger"`
		DriftKind string `json:"drift_kind"`
		Stage     int    `json:"stage"`
		RequestID string `json:"request_id"`
	}{"continuous", driftKind, fromStage, requestID})
	if err != nil {
		return err
	}

	errSkipContinuous := errors.New("skip continuous reconcile")
	_, err = s.createReconcileExecution(ctx, &install, requestID, hash, app.InstallApprovalOptionApproveAll, func(view *InstallReconcile, exec *reconcileExecution) error {
		if view.Mode != app.InstallReconcileModeContinuous || view.Draining {
			return errSkipContinuous
		}
		latest := view.LatestRun
		busy := latest != nil && (latest.Active || latest.RestartStage != 0)
		if busy && driftKind != "" {
			return errCycleStarted
		}
		if busy || (predecessor != "" && (latest == nil || latest.ID != predecessor)) {
			return errSkipContinuous
		}
		stage := fromStage
		if predecessor == "" {
			stage = earliestDriftStage(view.Resources, driftKind, fromStage)
		}
		exec.target = view.pinTarget(stage, "continuous", driftKind, predecessor, source)
		if len(exec.target.Evidence.Resources) == 0 {
			return errSkipContinuous
		}
		return nil
	})
	if errors.Is(err, errSkipContinuous) {
		return nil
	}
	return err
}

func (s *Helpers) NotifyTargetChanged(ctx context.Context, orgID, installID, driftKind string, fromStage int, source app.ReconcileSource) error {
	mode, err := s.installs.InstallReconcileMode(ctx, installID)
	if err != nil || mode == app.InstallReconcileModeOff {
		return err
	}
	for {
		var marked string
		err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			locked, err := driftresolution.LockInstall(ctx, tx, installID)
			if err != nil {
				return err
			}
			mode = locked.EffectiveReconcileMode()
			if mode == app.InstallReconcileModeOff {
				return nil
			}
			scoped := s.WithDB(tx)
			install := &app.Install{ID: installID, OrgID: orgID}
			run, err := scoped.latestExecution(ctx, install, scoped.cycles(ctx, install).Clauses(clause.Locking{Strength: "UPDATE"}))
			if err != nil || run == nil {
				return err
			}
			if !run.Active && run.RestartStage == 0 {
				return nil
			}
			marked = run.WorkflowID
			if source.ID != "" && run.Evidence != nil && slices.Contains(run.Evidence.Sources, source) {
				return nil
			}
			return recordIncoming(tx, run.ID, source, true)
		})
		if err != nil {
			return err
		}
		if marked != "" {
			return s.ReconcileFinished(ctx, marked)
		}
		if mode != app.InstallReconcileModeContinuous {
			return nil
		}
		err = s.triggerContinuous(ctx, orgID, installID, driftKind, fromStage, "", source)
		if !errors.Is(err, errCycleStarted) {
			return err
		}
	}
}

func (s *Helpers) RecordSavedInputs(ctx context.Context, installID, inputsID string) error {
	mode, err := s.installs.InstallReconcileMode(ctx, installID)
	if err != nil || mode == app.InstallReconcileModeOff {
		return err
	}
	active, err := s.installs.ActiveReconcileWorkflow(ctx, installID)
	if err != nil || active == nil {
		return err
	}
	return recordIncoming(s.db.WithContext(ctx), active.ReconcileCycleID, app.ReconcileSource{Kind: "inputs", ID: inputsID}, false)
}

func recordIncoming(tx *gorm.DB, id string, source app.ReconcileSource, followUp bool) error {
	updates := map[string]any{}
	q := tx.Model(&app.InstallReconcileCycle{}).Where("id = ?", id)
	if followUp {
		updates["follow_up_requested"] = true
	} else {
		q = q.Where("EXISTS (SELECT 1 FROM install_workflows WHERE reconcile_cycle_id = ? AND deleted_at = 0 AND finished_at IS NULL AND status->>'status' NOT IN ('cancelled','success'))", id)
	}
	if source.ID != "" {
		ref, err := json.Marshal([]app.ReconcileSource{source})
		if err != nil {
			return err
		}
		updates["incoming"] = gorm.Expr(`CASE WHEN incoming @> ?::jsonb OR jsonb_array_length(incoming) >= ? THEN incoming ELSE coalesce(incoming,'[]'::jsonb) || ?::jsonb END`, string(ref), maxSources, string(ref))
		updates["incoming_truncated"] = gorm.Expr(`coalesce(incoming_truncated,false) OR (coalesce(jsonb_array_length(incoming),0) >= ? AND NOT incoming @> ?::jsonb)`, maxSources, string(ref))
	}
	return q.Updates(updates).Error
}

// requestRestart stops the active reconcile gracefully and records where the
// next run should start. The new run starts only once the active one has
// stopped, from ReconcileFinished, so two runs never touch resources at once.
func (s *Helpers) requestRestart(ctx context.Context, workflowID string, req *StartReconcileRequest) error {
	result := s.db.WithContext(ctx).Model(&app.Workflow{}).Where(app.Workflow{ID: workflowID}).
		Where("finished_at IS NULL AND status->>'status' NOT IN ('cancelled','success') AND (metadata->?) IS NULL", reconcileRestartStageMetadataKey).
		Update("metadata", gorm.Expr("coalesce(metadata, ''::hstore) || hstore(ARRAY[?, ?, ?, ?, ?, ?])",
			restartActorKey, keys.CreatedByIDFromContext(ctx),
			reconcileRestartStageMetadataKey, strconv.Itoa(req.Stage),
			reconcileRestartApprovalMetadataKey, string(req.ApprovalOption)))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return stderr.ErrConflict{Err: errors.New("stale restart"), Description: "The cycle stopped or a restart is already in progress. Refresh and review the current cycle."}
	}
	if err := s.cancelWorkflow(ctx, workflowID, false); err != nil {
		clearErr := s.db.WithContext(ctx).Model(&app.Workflow{}).Where(app.Workflow{ID: workflowID}).Update("metadata", gorm.Expr("delete(metadata, ARRAY[?, ?, ?]::text[])", reconcileRestartStageMetadataKey, reconcileRestartApprovalMetadataKey, restartActorKey)).Error
		return errors.Join(fmt.Errorf("unable to stop active reconcile: %w", err), clearErr)
	}
	return nil
}

// ReconcileFinished decides what runs after a reconcile ends. A requested
// restart starts from the chosen stage against the latest target. Otherwise,
// in Continuous mode, a run that saw target changes or started past stage 1
// is followed by one check from stage 1, skipping clean resources. Runs
// cancelled by a person without a restart start nothing.
func (s *Helpers) ReconcileFinished(ctx context.Context, workflowID string) error {
	var wf app.Workflow
	if err := s.db.WithContext(ctx).Where(app.Workflow{ID: workflowID, Type: app.WorkflowTypeReconcile}).
		Where("finished_at IS NOT NULL OR status->>'status' IN ('cancelled','success')").First(&wf).Error; err != nil {
		if isNotFound(err) {
			return nil
		}
		return err
	}
	var cycle app.InstallReconcileCycle
	err := s.cycles(ctx, &app.Install{ID: wf.OwnerID, OrgID: wf.OrgID}).Where("id = ?", wf.ReconcileCycleID).
		Where("NOT EXISTS (SELECT 1 FROM install_workflows WHERE reconcile_cycle_id = ? AND cycle_sequence > ?)", wf.ReconcileCycleID, wf.CycleSequence).Take(&cycle).Error
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if wf.Metadata[handoffFailedKey] != nil {
		return nil
	}
	if v := wf.Metadata[reconcileRestartStageMetadataKey]; v != nil {
		return s.startRestart(ctx, &wf, *v)
	}
	if wf.Status.Status != app.StatusSuccess && wf.Status.Status != app.StatusError {
		return nil
	}
	if !cycle.FollowUpRequested && cycle.Stage <= 1 {
		return nil
	}
	return s.triggerContinuous(ctx, wf.OrgID, wf.OwnerID, "", 1, cycle.ID, app.ReconcileSource{})
}

func (s *Helpers) startRestart(ctx context.Context, wf *app.Workflow, stageValue string) error {
	stage, err := strconv.Atoi(stageValue)
	if err != nil || stage < 1 {
		return fmt.Errorf("invalid restart stage %q", stageValue)
	}
	var install app.Install
	if err := s.db.WithContext(ctx).Where(app.Install{ID: wf.OwnerID, OrgID: wf.OrgID}).First(&install).Error; err != nil {
		return err
	}
	view, err := s.reconcileDecision(ctx, &install)
	if err != nil {
		return err
	}
	if view.LatestRun == nil || view.LatestRun.WorkflowID != wf.ID {
		return nil
	}
	req := &StartReconcileRequest{
		predecessor:         wf.ReconcileCycleID,
		Stage:               stage,
		RequestID:           "restart:" + wf.ReconcileCycleID,
		ExpectedAppConfigID: install.AppConfigID,
		ExpectedInputsID:    view.InputsID,
	}
	if v := wf.Metadata[reconcileRestartApprovalMetadataKey]; v != nil {
		req.ApprovalOption = app.InstallApprovalOption(*v)
	}
	_, err = s.StartReconcile(ctx, wf.OrgID, wf.OwnerID, req)
	if !errors.Is(err, errRestartEmpty) {
		return err
	}
	if err := s.db.WithContext(ctx).Model(&app.Workflow{}).Where(app.Workflow{ID: wf.ID}).Update("metadata", gorm.Expr("delete(metadata, ?::text)", reconcileRestartStageMetadataKey)).Error; err != nil {
		return err
	}
	return s.triggerContinuous(ctx, wf.OrgID, wf.OwnerID, "", 1, wf.ReconcileCycleID, app.ReconcileSource{})
}

func (s *Helpers) NotifyDriftDetected(ctx context.Context, orgID, installID, ownerID, ownerType, stepID string) error {
	mode, err := s.installs.InstallReconcileMode(ctx, installID)
	if err != nil || mode == app.InstallReconcileModeOff {
		return err
	}
	if mode == app.InstallReconcileModeManual {
		return s.NotifyTargetChanged(ctx, orgID, installID, "state-drift", 1, app.ReconcileSource{Kind: "drift-step", ID: stepID})
	}
	var install app.Install
	if err := s.db.WithContext(ctx).Where(app.Install{ID: installID, OrgID: orgID}).First(&install).Error; err != nil {
		if isNotFound(err) {
			return nil
		}
		return err
	}
	fromStage := 1
	if ownerType == "install_deploys" && ownerID != "" {
		var deploy app.InstallDeploy
		if err := s.db.WithContext(ctx).Preload("InstallComponent").Where(app.InstallDeploy{ID: ownerID}).First(&deploy).Error; err == nil {
			if view, err := s.reconcileState(ctx, &install, stateRead{}); err == nil {
				if idx := slices.IndexFunc(view.Resources, func(r InstallReconcileResource) bool {
					return r.ComponentID == deploy.InstallComponent.ComponentID
				}); idx >= 0 {
					if view.Resources[idx].KeepsDrifting {
						return nil
					}
					fromStage = max(1, view.Resources[idx].Stage)
				}
			}
		}
	}
	return s.NotifyTargetChanged(ctx, orgID, installID, "state-drift", fromStage, app.ReconcileSource{Kind: "drift-step", ID: stepID})
}

func earliestDriftStage(resources []InstallReconcileResource, driftKind string, fromStage int) int {
	earliest := 0
	for _, res := range resources {
		if !res.NeedsReconcile || len(res.FrozenBy) > 0 || res.Stage < fromStage || (driftKind != "" && !slices.Contains(res.DriftCauses, driftKind)) {
			continue
		}
		if earliest == 0 || res.Stage < earliest {
			earliest = res.Stage
		}
	}
	if earliest == 0 {
		return fromStage
	}
	return earliest
}
