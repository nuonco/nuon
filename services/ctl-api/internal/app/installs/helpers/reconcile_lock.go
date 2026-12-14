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
		md := map[string]string{}
		for k, v := range wf.Metadata {
			if v != nil {
				md[k] = *v
			}
		}
		if DeploysToInstall(wf.Type, md, wf.PlanOnly) {
			active = append(active, wf)
		}
	}
	return active, nil
}

func (h *Helpers) checkReconcileExclusive(ctx context.Context, installID string, workflowType app.WorkflowType, metadata map[string]string, planOnly bool) error {
	if !DeploysToInstall(workflowType, metadata, planOnly) {
		return nil
	}
	active, err := h.ActiveReconcileWorkflow(ctx, installID)
	if err != nil || active == nil {
		return err
	}
	enabled, err := h.featuresClient.OrgHasFeature(ctx, active.OrgID, app.OrgFeatureReconcile)
	if err != nil || !enabled {
		return err
	}
	return stderr.ErrConflict{
		Err:         fmt.Errorf("install %s is being reconciled by workflow %s", installID, active.ID),
		Description: "This install is being reconciled. Deployments can start again when the reconciliation finishes or is cancelled.",
	}
}
