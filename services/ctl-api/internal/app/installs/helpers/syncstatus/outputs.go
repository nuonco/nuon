package syncstatus

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nuonco/nuon/pkg/config/refs"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
)

// applyOutputDrift compares the outputs each resource consumed when it was
// last applied (recorded in install_output_snapshots) against the producer's
// current outputs. Summary reads compare against install_producer_outputs_view_v1,
// which computes the same job merge as the live views in SQL, so no state
// hydration is needed. Detail reads hydrate the full outputs state so changed
// values carry sensitivity for masking.
func (s *Helpers) applyOutputDrift(ctx context.Context, st *installResourceSyncStatusState, status *InstallResourceSyncStatus, summary bool) error {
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
	producerOutputs := map[string]map[string]state.OutputValue{}
	if summary {
		var producers []struct {
			ProducerPath string          `gorm:"column:producer_path"`
			Outputs      json.RawMessage `gorm:"column:outputs;type:jsonb"`
		}
		if err := s.db.WithContext(ctx).Table("install_producer_outputs_view_v1 p").
			Select("p.producer_path, p.outputs").
			Where("p.install_id = ? AND p.org_id = ?", st.install.ID, st.install.OrgID).
			Scan(&producers).Error; err != nil {
			return fmt.Errorf("unable to get producer outputs: %w", err)
		}
		for _, producer := range producers {
			outputs := map[string]any{}
			if producer.Outputs != nil {
				if err := json.Unmarshal(producer.Outputs, &outputs); err != nil {
					return fmt.Errorf("unable to decode producer outputs: %w", err)
				}
			}
			values := make(map[string]state.OutputValue, len(outputs))
			for key, value := range outputs {
				values[key] = state.OutputValue{Present: true, Value: value}
			}
			producerOutputs[producer.ProducerPath] = values
		}
	}
	var current *state.State
	if !summary {
		var err error
		if current, err = s.installs.GetInstallOutputsState(ctx, st.install.ID); err != nil {
			return err
		}
	}
	for i := range status.Resources {
		resource := &status.Resources[i]
		ownerID := resource.AppliedDeployID
		switch resource.Kind {
		case InstallResourceSyncStatusResourceKindComponent:
			if st.appliedDeploys[resource.ID] == nil {
				continue
			}
		case InstallResourceSyncStatusResourceKindSandbox:
			if st.appliedSandbox == nil {
				continue
			}
			ownerID = st.appliedSandbox.ID
		default:
			continue
		}
		live := recorded[ownerID]
		resource.OutputsState = "unknown"
		if live == nil {
			continue
		}
		resource.OutputsState = "in-sync"
		if !summary {
			resource.ChangedOutputs = make(map[string]InstallResourceSyncStatusChangedOutput)
		}
		var desired map[string]state.OutputValue
		if !summary {
			var err error
			if desired, err = installhelpers.OutputValues(snapshotRefs(live), current); err != nil {
				return fmt.Errorf("unable to compare consumed outputs: %w", err)
			}
		}
		for name, old := range live {
			var newValue state.OutputValue
			if summary {
				prefix, key, ok := strings.Cut(name, ".outputs.")
				if !ok {
					continue
				}
				newValue = producerOutputs[prefix][key]
			} else {
				newValue = desired[name]
			}
			if old.Equal(newValue) {
				continue
			}
			resource.OutputsState = "changed"
			if summary {
				break
			}
			change := changedOutput(old, newValue)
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
	return nil
}

func snapshotRefs(values map[string]state.OutputValue) []refs.Ref {
	parsed := make([]refs.Ref, 0, len(values))
	for key := range values {
		prefix, rest, ok := strings.Cut(key, ".outputs.")
		if !ok {
			continue
		}
		switch {
		case strings.HasPrefix(prefix, "components."):
			producer, _ := strings.CutPrefix(prefix, "components.")
			parsed = append(parsed, refs.Ref{Type: refs.RefTypeComponents, Name: producer, Value: rest})
		case prefix == "sandbox":
			parsed = append(parsed, refs.Ref{Type: refs.RefTypeSandbox, Name: rest})
		case prefix == "install_stack":
			parsed = append(parsed, refs.Ref{Type: refs.RefTypeInstallStack, Name: rest})
		}
	}
	return parsed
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
