package syncstatus

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/pkg/config/refs"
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
	var jobs []app.RunnerJob
	if err := s.db.WithContext(ctx).
		Select("DISTINCT ON (owner_id) *").
		Where(app.RunnerJob{OrgID: st.install.OrgID, Status: app.RunnerJobStatusFinished}).
		Where("owner_id IN ? AND operation IN ?", ownerIDs, []app.RunnerJobOperationType{app.RunnerJobOperationTypeApplyPlan, app.RunnerJobOperationTypeCreateApplyPlan}).
		Order(fmt.Sprintf("owner_id, operation = '%s' DESC, created_at DESC, id DESC", app.RunnerJobOperationTypeApplyPlan)).Find(&jobs).Error; err != nil {
		return fmt.Errorf("unable to get published outputs: %w", err)
	}
	jobIDs := make([]string, 0, len(jobs))
	for _, job := range jobs {
		jobIDs = append(jobIDs, job.ID)
	}
	current, err := s.installs.GetInstallOutputsState(ctx, st.install.ID)
	if err != nil {
		return err
	}
	var rows []app.InstallOutputSnapshot
	if err := s.db.WithContext(ctx).
		Where(app.InstallOutputSnapshot{InstallID: st.install.ID, OrgID: st.install.OrgID}).
		Where("runner_job_id IN ?", jobIDs).Find(&rows).Error; err != nil {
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
				resource.ChangedOutputs[name] = changedOutput(old, value)
			}
		}
		for name, old := range live {
			if _, ok := desired[name]; !ok {
				removed, err := installhelpers.OutputValues(refs.ParseFieldRefs("nuon."+name), current)
				if err != nil {
					return fmt.Errorf("unable to classify removed output: %w", err)
				}
				value := removed[name]
				value.Present, value.Value = false, nil
				resource.ChangedOutputs[name] = changedOutput(old, value)
			}
		}
		if len(resource.ChangedOutputs) > 0 {
			resource.OutputsState = "changed"
			if resource.Category == InstallResourceSyncStatusCategoryInSync {
				resource.Category = InstallResourceSyncStatusCategoryChangesNotApplied
				resource.Reason = "Upstream outputs changed since this resource was last applied."
			}
		}
	}
	return nil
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
