package activities

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
)

type GetReconcileResourcesRequest struct {
	InstallID   string `validate:"required"`
	AppConfigID string
	InputsID    string
}

type ReconcileResourceState struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	ComponentID    string `json:"component_id,omitempty"`
	NeedsReconcile bool   `json:"needs_reconcile"`
}

// @temporal-gen-v2 activity
func (a *Activities) GetReconcileResources(ctx context.Context, req GetReconcileResourcesRequest) (map[string]*ReconcileResourceState, error) {
	var install app.Install
	if err := a.db.WithContext(ctx).Where(app.Install{ID: req.InstallID}).First(&install).Error; err != nil {
		return nil, fmt.Errorf("unable to get install: %w", err)
	}
	helper := syncstatus.New(a.db, a.helpers, a.blobSvc, a.l)
	var status *syncstatus.InstallResourceSyncStatus
	var err error
	if req.AppConfigID == "" {
		status, err = helper.Read(ctx, &install)
	} else {
		status, err = helper.EvaluateReconcile(ctx, &install, req.AppConfigID, req.InputsID)
	}
	if err != nil {
		return nil, err
	}
	out := make(map[string]*ReconcileResourceState, len(status.Resources))
	for i := range status.Resources {
		res := &status.Resources[i]
		out[res.ID] = &ReconcileResourceState{
			ID:             res.ID,
			Kind:           string(res.Kind),
			ComponentID:    res.ComponentID,
			NeedsReconcile: syncstatus.NeedsReconcile(res),
		}
	}
	return out, nil
}
