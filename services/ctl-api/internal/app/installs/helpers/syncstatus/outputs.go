package syncstatus

import (
	"context"
	"fmt"
	"strings"

	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
)

func (s *Helpers) applyOutputDrift(ctx context.Context, st *installResourceSyncStatusState, status *InstallResourceSyncStatus) error {
	ownerIDs := make([]string, 0, len(st.appliedDeploys)+1)
	for _, deploy := range st.appliedDeploys {
		ownerIDs = append(ownerIDs, deploy.ID)
	}
	if st.appliedSandbox != nil {
		ownerIDs = append(ownerIDs, st.appliedSandbox.ID)
	}
	if len(ownerIDs) == 0 {
		return nil
	}
	current, err := s.installs.GetInstallOutputsState(ctx, st.install.ID)
	if err != nil {
		return err
	}
	var rows []app.InstallOutputSnapshot
	if err := s.db.WithContext(ctx).Table("install_output_snapshots s").
		Select("DISTINCT ON (s.owner_id) s.*").
		Joins("JOIN runner_jobs j ON j.id = s.runner_job_id").
		Where("s.install_id = ? AND s.org_id = ? AND s.owner_id IN ?", st.install.ID, st.install.OrgID, ownerIDs).
		Where("j.status = ?", app.RunnerJobStatusFinished).
		Order(fmt.Sprintf("s.owner_id, j.operation = '%s' DESC, j.created_at DESC, j.id DESC", app.RunnerJobOperationTypeApplyPlan)).
		Find(&rows).Error; err != nil {
		return fmt.Errorf("unable to get consumed outputs: %w", err)
	}
	recorded := make(map[string]map[string]state.OutputValue, len(rows))
	for _, row := range rows {
		recorded[row.OwnerID] = row.Values
	}
	for i := range status.Resources {
		resource := &status.Resources[i]
		var desired map[string]state.OutputValue
		var err error
		ownerID := resource.AppliedDeployID
		switch resource.Kind {
		case InstallResourceSyncStatusResourceKindComponent:
			target := st.targets[resource.ComponentID]
			if target == nil || target.Build == nil || st.appliedDeploys[resource.ID] == nil {
				continue
			}
			cfg := &target.Build.ComponentConfigConnection
			current.Inputs = st.desiredInputs(cfg.AppConfigID)
			desired, err = installhelpers.ComponentOutputValues(cfg, current)
		case InstallResourceSyncStatusResourceKindSandbox:
			if st.appliedSandbox == nil || st.expectedSandbox == nil {
				continue
			}
			ownerID = st.appliedSandbox.ID
			desired, err = installhelpers.OutputValues(st.expectedSandbox.Refs, current)
		default:
			continue
		}
		if err != nil {
			return fmt.Errorf("unable to compare consumed outputs: %w", err)
		}
		live := recorded[ownerID]
		resource.OutputsState = "unknown"
		if live == nil {
			continue
		}
		resource.OutputsState = "in-sync"
		resource.ChangedOutputs = make(map[string]InstallResourceSyncStatusChangedOutput)
		for name, value := range desired {
			if old, ok := live[name]; !ok || !old.Equal(value) {
				change := changedOutput(old, value)
				prefix, _, _ := strings.Cut(name, ".outputs.")
				if producerName, ok := strings.CutPrefix(prefix, "components."); ok {
					if producer, ok := current.Components[producerName].(map[string]any); ok {
						change.SourceComponentID, _ = producer["component_id"].(string)
						change.SourceDeployID, _ = producer["deploy_id"].(string)
					}
				}
				resource.ChangedOutputs[name] = change
			}
		}
		if len(resource.ChangedOutputs) > 0 {
			resource.applyOutputState("changed")
		}
	}
	return nil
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

func changedOutput(old, current state.OutputValue) InstallResourceSyncStatusChangedOutput {
	change := InstallResourceSyncStatusChangedOutput{
		Old: old.Value, New: current.Value, OldPresent: old.Present, NewPresent: current.Present,
	}
	change.Masked = (old.Present && (old.Sensitive == nil || *old.Sensitive)) ||
		(current.Present && current.Sensitive == nil) ||
		(current.Sensitive != nil && *current.Sensitive)
	if change.Masked {
		change.Old, change.New = nil, nil
	}
	return change
}
