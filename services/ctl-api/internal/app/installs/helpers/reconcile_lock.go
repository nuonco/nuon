package helpers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
)

func DeploysToInstall(workflowType app.WorkflowType, metadata map[string]string, planOnly bool) bool {
	if planOnly || inputsOnlyUpdate(workflowType, metadata) {
		return false
	}
	switch workflowType {
	case app.WorkflowTypeActionWorkflowRun, app.WorkflowTypeReprovisionStack,
		app.WorkflowTypeDriftRun, app.WorkflowTypeDriftRunReprovisionSandbox,
		app.WorkflowTypeAppConfigBuild, app.WorkflowTypeAppBranchesRun,
		app.WorkflowTypeAppBranchesConfigRepoUpdate, app.WorkflowTypeAppBranchesComponentRepoUpdate,
		app.WorkflowTypeAppInstallSync:
		return false
	case app.WorkflowTypeRunbookRun:
		var targets app.InstallExecutionTargets
		if raw, ok := metadata[app.RunbookTargetsMetadataKey]; ok && json.Unmarshal([]byte(raw), &targets) == nil {
			return len(targets.Components) > 0 || len(targets.TeardownComponents) > 0 || targets.InstallSandboxID != ""
		}
		return true
	}
	return true
}

func activeInstallWorkflows(db *gorm.DB, installID string) *gorm.DB {
	return db.Model(&app.Workflow{}).
		Where(app.Workflow{OwnerID: installID, OwnerType: "installs"}).
		Where("finished_at IS NULL").
		Where("plan_only = ?", false)
}

func workflowMetadataMap(wf *app.Workflow) map[string]string {
	md := map[string]string{}
	for k, v := range wf.Metadata {
		if v != nil {
			md[k] = *v
		}
	}
	return md
}

func (h *Helpers) InstallReconcileMode(ctx context.Context, installID string) (app.InstallReconcileMode, error) {
	var install app.Install
	err := h.db.WithContext(ctx).Select("id", "org_id", "reconcile_mode").
		Where(app.Install{ID: installID}).
		First(&install).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return app.InstallReconcileModeOff, nil
	}
	if err != nil {
		return app.InstallReconcileModeOff, fmt.Errorf("unable to get install reconcile mode: %w", err)
	}
	mode := install.EffectiveReconcileMode()
	if mode == app.InstallReconcileModeOff {
		return app.InstallReconcileModeOff, nil
	}
	enabled, err := h.featuresClient.OrgHasFeature(ctx, install.OrgID, app.OrgFeatureReconcile)
	if err != nil || !enabled {
		return app.InstallReconcileModeOff, err
	}
	return mode, nil
}

func (h *Helpers) ActiveReconcileWorkflow(ctx context.Context, installID string) (*app.Workflow, error) {
	var wf app.Workflow
	err := activeInstallWorkflows(h.db.WithContext(ctx), installID).
		Where(app.Workflow{Type: app.WorkflowTypeReconcile}).
		Where("status->>'status' NOT IN ?", []string{string(app.StatusSuccess), string(app.StatusCancelled)}).
		Order("created_at DESC").
		First(&wf).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("unable to get active reconcile: %w", err)
	}
	return &wf, nil
}

func (h *Helpers) ActiveDeployWorkflows(ctx context.Context, installID string) ([]app.Workflow, error) {
	var wfs []app.Workflow
	if err := activeInstallWorkflows(h.db.WithContext(ctx), installID).
		Where("status->>'status' NOT IN ?", []string{string(app.StatusSuccess), string(app.StatusCancelled), string(app.StatusError)}).
		Order("created_at ASC").
		Find(&wfs).Error; err != nil {
		return nil, fmt.Errorf("unable to get active deployments: %w", err)
	}
	active := wfs[:0]
	for _, wf := range wfs {
		if DeploysToInstall(wf.Type, workflowMetadataMap(&wf), wf.PlanOnly) {
			active = append(active, wf)
		}
	}
	return active, nil
}

func (h *Helpers) ActiveReconcileBlockingWorkflows(ctx context.Context, installID string) (blocking []app.Workflow, exemptRunbooks []app.Workflow, err error) {
	var wfs []app.Workflow
	if err := activeInstallWorkflows(h.db.WithContext(ctx), installID).
		Where("status->>'status' NOT IN ?", []string{string(app.StatusSuccess), string(app.StatusCancelled), string(app.StatusError)}).
		Order("created_at ASC").
		Find(&wfs).Error; err != nil {
		return nil, nil, fmt.Errorf("unable to get active workflows: %w", err)
	}
	for _, wf := range wfs {
		if wf.Type == app.WorkflowTypeReconcile {
			continue
		}
		md := workflowMetadataMap(&wf)
		if DeploysToInstall(wf.Type, md, wf.PlanOnly) {
			blocking = append(blocking, wf)
		} else if wf.Type == app.WorkflowTypeRunbookRun {
			exemptRunbooks = append(exemptRunbooks, wf)
		}
	}
	return blocking, exemptRunbooks, nil
}

func (h *Helpers) CheckReconcileExclusive(ctx context.Context, installID string, workflowType app.WorkflowType, metadata map[string]string, planOnly bool) error {
	return h.checkReconcileExclusive(ctx, installID, workflowType, metadata, planOnly)
}

func (h *Helpers) checkReconcileExclusive(ctx context.Context, installID string, workflowType app.WorkflowType, metadata map[string]string, planOnly bool) error {
	if !DeploysToInstall(workflowType, metadata, planOnly) {
		return nil
	}
	if workflowType != app.WorkflowTypeReconcile {
		mode, err := h.InstallReconcileMode(ctx, installID)
		if err != nil {
			return err
		}
		if mode != app.InstallReconcileModeOff {
			return stderr.ErrConflict{
				Err:         fmt.Errorf("install %s is in %s reconcile mode", installID, mode),
				Description: "Deployments and runbooks with deploy steps are paused while Reconcile mode is on. Exit Reconcile mode or use the Reconcile page.",
			}
		}
	}
	active, err := h.ActiveReconcileWorkflow(ctx, installID)
	if err != nil || active == nil {
		return err
	}
	enabled, err := h.featuresClient.OrgHasFeature(ctx, active.OrgID, app.OrgFeatureReconcile)
	if err != nil || !enabled {
		return err
	}
	if workflowType == app.WorkflowTypeReconcile && metadata["reconcile_allow_queued"] == "true" {
		return nil
	}
	return stderr.ErrConflict{
		Err:         fmt.Errorf("install %s is being reconciled by workflow %s", installID, active.ID),
		Description: "This install is being reconciled. Deployments can start again when the reconciliation finishes or is cancelled.",
	}
}
