package syncstatus

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/views"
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
		if change.Masked {
			change.Old, change.New = nil, nil
		}
		result.Changes = append(result.Changes, InstallResourceChange{Kind: "output", Name: name, InstallResourceSyncStatusChangedOutput: change})
	}
	slices.SortFunc(result.Changes, func(a, b InstallResourceChange) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name))
	})
	result.Total = len(result.Changes)
	offset = min(offset, result.Total)
	result.Changes = result.Changes[offset:min(offset+limit, result.Total)]
	if err := s.loadOutputChangeDeploys(ctx, install, result.Changes); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Helpers) loadOutputChangeDeploys(ctx context.Context, install *app.Install, changes []InstallResourceChange) error {
	groups := make(map[string][]int)
	for i := range changes {
		if changes[i].Kind == "output" && changes[i].SourceDeployID != "" {
			groups[changes[i].SourceDeployID] = append(groups[changes[i].SourceDeployID], i)
			changes[i].SourceDeployID = ""
		}
	}
	for sourceID, indices := range groups {
		var source app.InstallDeploy
		if err := s.db.WithContext(ctx).
			Joins("JOIN install_components ic ON ic.id = install_deploys.install_component_id").
			Where(app.InstallDeploy{ID: sourceID, OrgID: install.OrgID}).
			Where("ic.install_id = ? AND ic.component_id = ?", install.ID, changes[indices[0]].SourceComponentID).
			Take(&source).Error; err != nil {
			if isNotFound(err) {
				continue
			}
			return fmt.Errorf("unable to get output source deploy: %w", err)
		}
		values := make(map[int]state.OutputValue)
		candidates := make(map[int]string)
		cursor := source
		first := true
		for len(indices) > 0 {
			var deploys []app.InstallDeploy
			query := s.db.WithContext(ctx).Unscoped().
				Where(app.InstallDeploy{OrgID: install.OrgID, InstallComponentID: source.InstallComponentID}).
				Where("status IN ?", []app.InstallDeployStatus{app.InstallDeployStatusActive, app.InstallDeployStatusInactive}).
				Order("created_at DESC, id DESC").Limit(25).
				Preload("RunnerJobs", func(db *gorm.DB) *gorm.DB {
					return db.Where(views.TableOrViewName(db, &app.RunnerJob{}, ".deleted_at = 0")).
						Order(views.TableOrViewName(db, &app.RunnerJob{}, ".created_at DESC"))
				})
			if first {
				query = query.Where("(created_at, id) <= (?, ?)", cursor.CreatedAt, cursor.ID)
			} else {
				query = query.Where("(created_at, id) < (?, ?)", cursor.CreatedAt, cursor.ID)
			}
			if err := query.Find(&deploys).Error; err != nil {
				return fmt.Errorf("unable to get output deployment history: %w", err)
			}
			for _, deploy := range deploys {
				if first && deploy.ID != sourceID {
					indices = nil
					break
				}
				known := false
				for _, job := range deploy.RunnerJobs {
					if job.Operation != app.RunnerJobOperationTypeCreateApplyPlan && job.ParsedOutputs != nil {
						known = true
						break
					}
				}
				if !known || deploy.DeletedAt != 0 {
					indices = nil
					break
				}
				remaining := indices[:0]
				for _, i := range indices {
					_, path, _ := strings.Cut(changes[i].Name, ".outputs.")
					var value any = deploy.Outputs
					present := true
					for _, key := range strings.Split(path, ".") {
						object, ok := value.(map[string]any)
						if !ok {
							present = false
							break
						}
						value, present = object[key]
						if !present {
							break
						}
					}
					output := state.OutputValue{Present: present, Value: value}
					if !present {
						output.Value = nil
					}
					if first {
						values[i] = output
					}
					if output.Equal(values[i]) {
						candidates[i] = deploy.ID
						remaining = append(remaining, i)
					} else {
						changes[i].SourceDeployID = candidates[i]
					}
				}
				indices = remaining
				first = false
				if len(indices) == 0 {
					break
				}
			}
			if len(deploys) < 25 {
				for _, i := range indices {
					changes[i].SourceDeployID = candidates[i]
				}
				break
			}
			cursor = deploys[len(deploys)-1]
		}
	}
	return nil
}
