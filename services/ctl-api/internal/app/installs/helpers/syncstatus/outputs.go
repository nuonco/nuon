package syncstatus

import (
	"context"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"
)

func (s *Helpers) applyOutputDrift(ctx context.Context, st *installResourceSyncStatusState, status *InstallResourceSyncStatus, summary bool) error {
	if summary {
		for i := range status.Resources {
			resource := &status.Resources[i]
			if !resource.consumesOutputs(st) {
				continue
			}
			outputState := "unknown"
			if row := st.sync[resource.ID]; row != nil && row.OutputsDrift != nil {
				outputState = "in-sync"
				if *row.OutputsDrift {
					outputState = "changed"
				}
			}
			resource.applyOutputState(outputState)
		}
		return nil
	}
	var rows []struct {
		ResourceID     string          `gorm:"column:resource_id"`
		OutputsState   string          `gorm:"column:outputs_state"`
		ChangedOutputs json.RawMessage `gorm:"column:changed_outputs;type:jsonb"`
	}
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL jit = off").Error; err != nil {
			return err
		}
		return tx.Table("install_output_drifts_view_v1").
			Select("resource_id", "outputs_state", "changed_outputs").
			Where("install_id = ? AND org_id = ?", st.install.ID, st.install.OrgID).
			Scan(&rows).Error
	}); err != nil {
		return fmt.Errorf("unable to get output drift: %w", err)
	}
	byResource := make(map[string]int, len(rows))
	for i := range rows {
		byResource[rows[i].ResourceID] = i
	}
	for i := range status.Resources {
		resource := &status.Resources[i]
		if !resource.consumesOutputs(st) {
			continue
		}
		j, ok := byResource[resource.ID]
		if !ok {
			resource.applyOutputState("unknown")
			continue
		}
		resource.ChangedOutputs = map[string]InstallResourceSyncStatusChangedOutput{}
		if rows[j].ChangedOutputs != nil {
			if err := json.Unmarshal(rows[j].ChangedOutputs, &resource.ChangedOutputs); err != nil {
				return fmt.Errorf("unable to decode changed outputs: %w", err)
			}
		}
		resource.applyOutputState(rows[j].OutputsState)
	}
	return nil
}

func (resource *InstallResourceSyncStatusResource) consumesOutputs(st *installResourceSyncStatusState) bool {
	switch resource.Kind {
	case InstallResourceSyncStatusResourceKindComponent:
		return st.appliedDeploys[resource.ID] != nil
	case InstallResourceSyncStatusResourceKindSandbox:
		return st.appliedSandbox != nil
	}
	return false
}

func (resource *InstallResourceSyncStatusResource) applyOutputState(outputState string) {
	resource.OutputsState = outputState
	if outputState != "changed" {
		return
	}
	if resource.Category == InstallResourceSyncStatusCategoryInSync {
		resource.Category = InstallResourceSyncStatusCategoryChangesNotApplied
		resource.Reason = "Upstream outputs changed since this resource was last applied."
	} else if resource.Category == InstallResourceSyncStatusCategoryChangesNotApplied && resource.Reason != "" {
		resource.Reason += " Upstream outputs have also changed since this resource was last applied."
	}
}
