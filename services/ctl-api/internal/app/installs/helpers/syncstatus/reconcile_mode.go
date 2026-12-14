package syncstatus

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/driftresolution"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/request"
)

const (
	ReconcileFollowUpMetadataKey        = "reconcile_follow_up"
	reconcileRestartStageMetadataKey    = "reconcile_restart_stage"
	reconcileRestartApprovalMetadataKey = "reconcile_restart_approval"
)

const (
	continuousStateDriftLimit  = 3
	continuousStateDriftWindow = time.Hour
)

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
		name := wf.Name
		if name == "" {
			name = wf.Type.Name()
		}
		refs = append(refs, InstallReconcileWorkflowRef{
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
	var wfs []app.Workflow
	if err := s.db.WithContext(ctx).
		Where(app.Workflow{OrgID: orgID, OwnerID: installID, OwnerType: "installs", Type: app.WorkflowTypeReconcile}).
		Where("created_at >= ?", cutoff).
		Find(&wfs).Error; err != nil {
		return nil, fmt.Errorf("unable to check recent continuous reconciles: %w", err)
	}
	var wfIDs []string
	for _, wf := range wfs {
		if wf.Request == nil || wf.Request.Reconcile == nil {
			continue
		}
		if wf.Request.Reconcile.Trigger == "continuous" && wf.Request.Reconcile.DriftKind == "state-drift" {
			wfIDs = append(wfIDs, wf.ID)
		}
	}
	if len(wfIDs) == 0 {
		return nil, nil
	}
	var steps []app.WorkflowStep
	if err := s.db.WithContext(ctx).
		Where("install_workflow_id IN ?", wfIDs).
		Find(&steps).Error; err != nil {
		return nil, fmt.Errorf("unable to check continuous reconcile steps: %w", err)
	}
	seen := map[string]map[string]struct{}{}
	counts := map[string]int{}
	for _, step := range steps {
		if step.Retried {
			continue
		}
		resID := ""
		if v := step.Metadata[ReconcileResourceStepMetadataKey]; v != nil {
			resID = *v
		}
		if resID == "" {
			continue
		}
		if seen[step.InstallWorkflowID] == nil {
			seen[step.InstallWorkflowID] = map[string]struct{}{}
		}
		if _, dup := seen[step.InstallWorkflowID][resID]; dup {
			continue
		}
		seen[step.InstallWorkflowID][resID] = struct{}{}
		counts[resID]++
	}
	return counts, nil
}

func (s *Helpers) cancelWorkflow(ctx context.Context, workflowID string, force bool) error {
	if s.canceller == nil {
		return nil
	}
	if force {
		return s.canceller.CancelWorkflow(ctx, workflowID)
	}
	return s.canceller.GracefulCancelWorkflow(ctx, workflowID)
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

	if req.Mode == app.InstallReconcileModeOff {
		active, err := s.installs.ActiveReconcileWorkflow(ctx, installID)
		if err != nil {
			return nil, err
		}
		if active != nil {
			if !req.CancelActiveDeployments {
				return nil, stderr.ErrConflict{
					Err:         fmt.Errorf("reconcile %s is active", active.ID),
					Description: "A reconciliation is running on this install. Cancel it before exiting Reconcile mode.",
				}
			}
			if err := s.cancelWorkflow(ctx, active.ID, req.ForceCancel); err != nil {
				return nil, fmt.Errorf("unable to cancel active reconcile: %w", err)
			}
		}
	} else {
		blocking, _, err := s.installs.ActiveReconcileBlockingWorkflows(ctx, installID)
		if err != nil {
			return nil, err
		}
		if len(blocking) > 0 {
			if !req.CancelActiveDeployments {
				names := make([]string, 0, len(blocking))
				for _, wf := range blocking {
					names = append(names, fmt.Sprintf("%s (%s)", wf.Type.Name(), wf.ID))
				}
				return nil, stderr.ErrConflict{
					Err:         fmt.Errorf("active deployments: %s", strings.Join(names, ", ")),
					Description: "Active deployments must stop before entering Reconcile mode: " + strings.Join(names, ", "),
				}
			}
			for _, wf := range blocking {
				if err := s.cancelWorkflow(ctx, wf.ID, req.ForceCancel); err != nil {
					return nil, fmt.Errorf("unable to cancel workflow %s: %w", wf.ID, err)
				}
			}
		}
	}

	if err := s.db.WithContext(ctx).
		Model(&app.Install{}).
		Where(app.Install{ID: install.ID, OrgID: orgID}).
		Update("reconcile_mode", req.Mode).Error; err != nil {
		return nil, fmt.Errorf("unable to update reconcile mode: %w", err)
	}
	install.ReconcileMode = req.Mode

	if req.Mode == app.InstallReconcileModeContinuous {
		if _, err := s.TriggerContinuousReconcile(ctx, orgID, installID, "", 1); err != nil {
			s.l.Warn("unable to start continuous reconcile after mode switch",
				zap.String("install_id", installID), zap.Error(err))
		}
	}

	return s.ReadReconcile(ctx, &install)
}

func (s *Helpers) TriggerContinuousReconcile(ctx context.Context, orgID, installID, driftKind string, fromStage int) (*StartReconcileResult, error) {
	if fromStage < 1 {
		fromStage = 1
	}
	var install app.Install
	if err := s.db.WithContext(ctx).Where(app.Install{ID: installID, OrgID: orgID}).First(&install).Error; err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("unable to get install: %w", err)
	}
	if install.EffectiveReconcileMode() != app.InstallReconcileModeContinuous {
		return nil, nil
	}

	requestID := fmt.Sprintf("continuous:%s:%d:%d", driftKind, fromStage, time.Now().UnixNano())
	hash, err := request.Hash(struct {
		Trigger   string `json:"trigger"`
		DriftKind string `json:"drift_kind"`
		Stage     int    `json:"stage"`
		RequestID string `json:"request_id"`
	}{"continuous", driftKind, fromStage, requestID})
	if err != nil {
		return nil, err
	}

	var target *app.ReconcileTarget
	metadata := map[string]string{
		app.WorkflowMetadataKeyResolveDrift: "true",
		"skip_components":                   "true",
		"reconcile_stage":                   strconv.Itoa(fromStage),
		"reconcile_trigger":                 "continuous",
	}
	if driftKind != "" {
		metadata["reconcile_drift_kind"] = driftKind
	}

	var skippedReason error
	errSkipContinuous := errors.New("skip continuous reconcile")

	wf, created, err := s.installs.RunIdempotentInstallWorkflow(ctx, installhelpers.IdempotentInstallWorkflowRequest{
		InstallID: install.ID, WorkflowType: app.WorkflowTypeReconcile, Metadata: metadata,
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
			if install.EffectiveReconcileMode() != app.InstallReconcileModeContinuous {
				skippedReason = errSkipContinuous
				return nil, errSkipContinuous
			}
			view, err := scoped.ReadReconcile(ctx, &install)
			if err != nil {
				return nil, err
			}
			if view.Draining {
				skippedReason = errSkipContinuous
				return nil, errSkipContinuous
			}
			if view.LatestRun != nil && view.LatestRun.Active {
				skippedReason = errSkipContinuous
				return nil, errSkipContinuous
			}
			fromStage = earliestDriftStage(view.Resources, driftKind, fromStage)
			target = &app.ReconcileTarget{
				Stage:     fromStage,
				InputsID:  view.InputsID,
				Trigger:   "continuous",
				DriftKind: driftKind,
			}
			if view.BranchRun != nil {
				target.AppBranchRunID = view.BranchRun.RunID
			}
			hasWork := false
			for _, res := range view.Resources {
				if res.Stage < fromStage || res.KeepsDrifting {
					continue
				}
				target.ResourceIDs = append(target.ResourceIDs, res.ID)
				if res.NeedsReconcile {
					hasWork = true
				}
			}
			if !hasWork {
				skippedReason = errSkipContinuous
				return nil, errSkipContinuous
			}
			return map[string]string{"reconcile_stage": strconv.Itoa(fromStage)}, nil
		},
		AfterCreate: func(tx *gorm.DB, wf *app.Workflow) error {
			wf.Request.Reconcile = target
			wf.ApprovalOption = app.InstallApprovalOptionApproveAll
			return tx.WithContext(ctx).Model(wf).Select("request", "approval_option").Updates(wf).Error
		},
	})
	if errors.Is(err, errSkipContinuous) || errors.Is(skippedReason, errSkipContinuous) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	result := &StartReconcileResult{WorkflowID: wf.ID, Created: created}
	if target != nil {
		result.Resources = target.ResourceIDs
	}
	return result, nil
}

// Reconcile runs are never interrupted by a new desired target. A run applies
// the config and inputs it pinned at start and finishes; changes that arrive
// meanwhile only mark the run, and once it ends Continuous mode starts one
// follow-up cycle against the latest target. Changes that land during a run
// therefore deploy together (a deploy merge), not one cycle per change. Queuing
// a cycle per change is deliberately not the default; it could later be built
// on operational queues if a customer needs changes applied individually.
func (s *Helpers) NotifyTargetChanged(ctx context.Context, orgID, installID, driftKind string, fromStage int) error {
	mode, err := s.installs.InstallReconcileMode(ctx, installID)
	if err != nil || mode == app.InstallReconcileModeOff {
		return err
	}
	active, err := s.installs.ActiveReconcileWorkflow(ctx, installID)
	if err != nil {
		return err
	}
	if active != nil {
		return s.markFollowUp(ctx, active.ID)
	}
	if mode == app.InstallReconcileModeContinuous {
		if _, err := s.TriggerContinuousReconcile(ctx, orgID, installID, driftKind, fromStage); err != nil {
			return err
		}
	}
	return nil
}

func (s *Helpers) markFollowUp(ctx context.Context, workflowID string) error {
	if err := s.db.WithContext(ctx).Model(&app.Workflow{}).Where(app.Workflow{ID: workflowID}).
		Update("metadata", gorm.Expr("coalesce(metadata, ''::hstore) || hstore(?, 'true')", ReconcileFollowUpMetadataKey)).Error; err != nil {
		return fmt.Errorf("unable to mark reconcile follow-up: %w", err)
	}
	return nil
}

// requestRestart stops the active reconcile gracefully and records where the
// next run should start. The new run starts only once the active one has
// stopped, from ReconcileFinished, so two runs never touch resources at once.
func (s *Helpers) requestRestart(ctx context.Context, workflowID string, req *StartReconcileRequest) error {
	if err := s.db.WithContext(ctx).Model(&app.Workflow{}).Where(app.Workflow{ID: workflowID}).
		Update("metadata", gorm.Expr("coalesce(metadata, ''::hstore) || hstore(ARRAY[?, ?, ?, ?])",
			reconcileRestartStageMetadataKey, strconv.Itoa(req.Stage),
			reconcileRestartApprovalMetadataKey, string(req.ApprovalOption))).Error; err != nil {
		return fmt.Errorf("unable to record reconcile restart: %w", err)
	}
	if err := s.cancelWorkflow(ctx, workflowID, false); err != nil {
		return fmt.Errorf("unable to stop active reconcile: %w", err)
	}
	return nil
}

// ReconcileFinished decides what runs after a reconcile ends. A requested
// restart starts from the chosen stage against the latest target. Otherwise,
// in Continuous mode, a run that saw target changes or started past stage 1
// is followed by one cycle from the first stage that still needs work. Runs
// cancelled by a person without a restart start nothing.
func (s *Helpers) ReconcileFinished(ctx context.Context, workflowID string) error {
	var wf app.Workflow
	if err := s.db.WithContext(ctx).Where(app.Workflow{ID: workflowID, Type: app.WorkflowTypeReconcile}).First(&wf).Error; err != nil {
		if isNotFound(err) {
			return nil
		}
		return err
	}
	switch wf.Status.Status {
	case app.StatusSuccess, app.StatusError, app.StatusCancelled:
	default:
		return nil
	}
	if v := wf.Metadata[reconcileRestartStageMetadataKey]; v != nil {
		return s.startRestart(ctx, &wf, *v)
	}
	if wf.Status.Status == app.StatusCancelled {
		return nil
	}
	followUp := wf.Metadata[ReconcileFollowUpMetadataKey]
	startedLate := wf.Request != nil && wf.Request.Reconcile != nil && wf.Request.Reconcile.Stage > 1
	if (followUp == nil || *followUp != "true") && !startedLate {
		return nil
	}
	_, err := s.TriggerContinuousReconcile(ctx, wf.OrgID, wf.OwnerID, "", 1)
	return err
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
	view, err := s.ReadReconcile(ctx, &install)
	if err != nil {
		return err
	}
	req := &StartReconcileRequest{
		Stage:               stage,
		RequestID:           "restart:" + wf.ID,
		ExpectedAppConfigID: install.AppConfigID,
		ExpectedInputsID:    view.InputsID,
	}
	if v := wf.Metadata[reconcileRestartApprovalMetadataKey]; v != nil {
		req.ApprovalOption = app.InstallApprovalOption(*v)
	}
	_, err = s.StartReconcile(ctx, wf.OrgID, wf.OwnerID, req)
	return err
}

func (s *Helpers) NotifyDriftDetected(ctx context.Context, orgID, installID, ownerID, ownerType string) error {
	mode, err := s.installs.InstallReconcileMode(ctx, installID)
	if err != nil || mode != app.InstallReconcileModeContinuous {
		return err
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
			if view, err := s.ReadReconcile(ctx, &install); err == nil {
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
	active, err := s.installs.ActiveReconcileWorkflow(ctx, installID)
	if err != nil {
		return err
	}
	if active != nil {
		return s.markFollowUp(ctx, active.ID)
	}
	_, err = s.TriggerContinuousReconcile(ctx, orgID, installID, "state-drift", fromStage)
	return err
}

func earliestDriftStage(resources []InstallReconcileResource, driftKind string, fromStage int) int {
	earliest := 0
	for _, res := range resources {
		if !res.NeedsReconcile || res.Stage < fromStage || (driftKind != "" && !slices.Contains(res.DriftCauses, driftKind)) {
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
