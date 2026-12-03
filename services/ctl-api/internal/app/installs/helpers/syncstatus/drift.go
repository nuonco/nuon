package syncstatus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
)

var errResourceNotFound = stderr.ErrNotFound{Err: errors.New("resource not found"), Description: "resource not found on this install"}

type InstallResourceChange struct {
	Name string `json:"name"`
	InstallResourceSyncStatusChangedOutput
} // @name service.InstallResourceChange

type InstallResourceDrift struct {
	ResourceID string                  `json:"resource_id"`
	State      string                  `json:"state"`
	Changes    []InstallResourceChange `json:"changes"`
	Total      int                     `json:"total"`
} // @name service.InstallResourceDrift

func (s *Helpers) ReadInputsDrift(ctx context.Context, install *app.Install, resourceID string, offset, limit int) (*InstallResourceDrift, error) {
	status, err := s.read(ctx, install, false, false)
	if err != nil {
		return nil, err
	}
	idx := slices.IndexFunc(status.Resources, func(r InstallResourceSyncStatusResource) bool { return r.ID == resourceID })
	if idx < 0 {
		return nil, errResourceNotFound
	}
	resource := status.Resources[idx]
	changes := make([]InstallResourceChange, 0, len(resource.ChangedInputs))
	for name, input := range resource.ChangedInputs {
		change := InstallResourceSyncStatusChangedOutput{
			Old: input.Old, New: input.New, OldPresent: true, NewPresent: true,
			Masked: input.Old == "********" || input.New == "********",
		}
		if change.Masked {
			change.Old, change.New = nil, nil
		}
		changes = append(changes, InstallResourceChange{Name: name, InstallResourceSyncStatusChangedOutput: change})
	}
	return page(resourceID, resource.InputsState, changes, offset, limit), nil
}

func (s *Helpers) ReadOutputsDrift(ctx context.Context, install *app.Install, resourceID string, offset, limit int) (*InstallResourceDrift, error) {
	var rows []struct {
		OutputsState   string
		ChangedOutputs json.RawMessage `gorm:"type:jsonb"`
		ComponentType  app.ComponentType
	}
	if err := s.db.WithContext(ctx).Table("install_output_drifts_view_v1 d").
		Select("d.outputs_state", "d.changed_outputs", "c.type AS component_type").
		Joins("LEFT JOIN install_components ic ON ic.id = d.resource_id").
		Joins("LEFT JOIN components c ON c.id = ic.component_id").
		Where("d.install_id = ? AND d.org_id = ? AND d.resource_id = ?", install.ID, install.OrgID, resourceID).
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("unable to get output drift: %w", err)
	}
	if len(rows) == 0 || rows[0].ComponentType.IsImage() {
		if err := s.db.WithContext(ctx).Select("resource_id").
			Where(app.DriftedObject{OrgID: install.OrgID, InstallID: install.ID, ResourceID: resourceID}).
			Take(&app.DriftedObject{}).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, errResourceNotFound
			}
			return nil, fmt.Errorf("unable to get resource: %w", err)
		}
		return page(resourceID, "", nil, offset, limit), nil
	}
	byName := map[string]InstallResourceSyncStatusChangedOutput{}
	if rows[0].ChangedOutputs != nil {
		if err := json.Unmarshal(rows[0].ChangedOutputs, &byName); err != nil {
			return nil, fmt.Errorf("unable to decode changed outputs: %w", err)
		}
	}
	changes := make([]InstallResourceChange, 0, len(byName))
	for name, change := range byName {
		changes = append(changes, InstallResourceChange{Name: name, InstallResourceSyncStatusChangedOutput: change})
	}
	result := page(resourceID, rows[0].OutputsState, changes, offset, limit)
	if err := s.loadOutputChangeDeploys(ctx, install, resourceID, result.Changes); err != nil {
		return nil, err
	}
	return result, nil
}

func page(resourceID, state string, changes []InstallResourceChange, offset, limit int) *InstallResourceDrift {
	slices.SortFunc(changes, func(a, b InstallResourceChange) int { return strings.Compare(a.Name, b.Name) })
	total := len(changes)
	offset = min(offset, total)
	changes = changes[offset:min(offset+limit, total)]
	if changes == nil {
		changes = []InstallResourceChange{}
	}
	return &InstallResourceDrift{ResourceID: resourceID, State: state, Changes: changes, Total: total}
}

func (s *Helpers) loadOutputChangeDeploys(ctx context.Context, install *app.Install, resourceID string, changes []InstallResourceChange) error {
	var names []string
	for i := range changes {
		if changes[i].SourceDeployID != "" {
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
	for _, row := range rows {
		i := slices.IndexFunc(changes, func(c InstallResourceChange) bool { return c.Name == row.Name })
		if i >= 0 && row.SourceDeployID != nil {
			changes[i].SourceDeployID = *row.SourceDeployID
		}
	}
	return nil
}
