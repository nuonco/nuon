package syncstatus

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
)

type InstallResourceChange struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	InstallResourceSyncStatusChangedOutput
} // @name service.InstallResourceChange

type InstallResourceChanges struct {
	ResourceID   string                  `json:"resource_id"`
	InputsState  string                  `json:"inputs_state"`
	OutputsState string                  `json:"outputs_state"`
	Changes      []InstallResourceChange `json:"changes"`
	Total        int                     `json:"total"`
} // @name service.InstallResourceChanges

func (s *Helpers) ReadChanges(ctx context.Context, install *app.Install, resourceID string, offset, limit int) (*InstallResourceChanges, error) {
	status, err := s.read(ctx, install, false)
	if err != nil {
		return nil, err
	}
	var resource *InstallResourceSyncStatusResource
	for i := range status.Resources {
		if status.Resources[i].ID == resourceID {
			resource = &status.Resources[i]
			break
		}
	}
	if resource == nil {
		return nil, stderr.ErrNotFound{Description: "resource not found on this install"}
	}
	result := &InstallResourceChanges{
		ResourceID:   resourceID,
		InputsState:  resource.InputsState,
		OutputsState: resource.OutputsState,
		Changes:      []InstallResourceChange{},
	}
	for name, input := range resource.ChangedInputs {
		change := InstallResourceSyncStatusChangedOutput{
			Old: input.Old, New: input.New, OldPresent: true, NewPresent: true,
			Masked: input.Old == "********" || input.New == "********",
		}
		if change.Masked {
			change.Old, change.New = nil, nil
		}
		result.Changes = append(result.Changes, InstallResourceChange{Kind: "input", Name: name, InstallResourceSyncStatusChangedOutput: change})
	}
	for name, change := range resource.ChangedOutputs {
		result.Changes = append(result.Changes, InstallResourceChange{Kind: "output", Name: name, InstallResourceSyncStatusChangedOutput: change})
	}
	slices.SortFunc(result.Changes, func(a, b InstallResourceChange) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name))
	})
	result.Total = len(result.Changes)
	offset = min(offset, result.Total)
	result.Changes = result.Changes[offset:min(offset+limit, result.Total)]
	if err := s.loadOutputChangeDeploys(ctx, install, resourceID, result.Changes); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Helpers) loadOutputChangeDeploys(ctx context.Context, install *app.Install, resourceID string, changes []InstallResourceChange) error {
	var names []string
	for i := range changes {
		if changes[i].Kind == "output" && changes[i].SourceDeployID != "" {
			names = append(names, changes[i].Name)
		}
		changes[i].SourceDeployID = ""
	}
	if len(names) == 0 {
		return nil
	}
	var rows []struct {
		Name           string
		SourceDeployID *string
	}
	if err := s.db.WithContext(ctx).Table("install_output_change_deploys_view_v1").
		Select("name", "source_deploy_id").
		Where("install_id = ? AND org_id = ? AND resource_id = ? AND name IN ?", install.ID, install.OrgID, resourceID, names).
		Scan(&rows).Error; err != nil {
		return fmt.Errorf("unable to get output source deploys: %w", err)
	}
	sources := make(map[string]string, len(rows))
	for _, row := range rows {
		if row.SourceDeployID != nil {
			sources[row.Name] = *row.SourceDeployID
		}
	}
	for i := range changes {
		if changes[i].Kind == "output" {
			changes[i].SourceDeployID = sources[changes[i].Name]
		}
	}
	return nil
}
