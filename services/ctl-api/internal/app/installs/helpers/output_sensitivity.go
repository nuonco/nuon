package helpers

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

func (h *Helpers) HydrateOutputSensitivity(ctx context.Context, st *state.State) error {
	if blobstore.GetBlobService(ctx) == nil {
		ctx = blobstore.WithBlobService(ctx, h.blobSvc)
	}
	st.OutputSensitivity = make(map[string]bool)
	data, err := st.AsMap()
	if err != nil {
		return err
	}
	type sourceOutput struct {
		path, name string
		value      any
	}
	sources := make(map[string][]sourceOutput)
	collect := func(prefix string, producer any) {
		obj, _ := producer.(map[string]any)
		outputs, _ := obj["outputs"].(map[string]any)
		jobs, _ := obj["output_sources"].(map[string]any)
		for name, value := range outputs {
			if jobID, _ := jobs[name].(string); jobID != "" {
				sources[jobID] = append(sources[jobID], sourceOutput{path: prefix + ".outputs." + name, name: name, value: value})
			}
		}
	}
	components, _ := data["components"].(map[string]any)
	for name, component := range components {
		collect("components."+name, component)
	}
	collect("sandbox", data["sandbox"])
	if len(sources) == 0 {
		return nil
	}
	jobIDs := make([]string, 0, len(sources))
	for jobID := range sources {
		jobIDs = append(jobIDs, jobID)
	}
	var jobs []app.RunnerJob
	if err := h.db.WithContext(ctx).Select("id", "owner_id", "type").
		Where("id IN ?", jobIDs).Find(&jobs).Error; err != nil {
		return fmt.Errorf("unable to get output source jobs: %w", err)
	}
	ownerSources := make(map[string][]sourceOutput)
	for _, job := range jobs {
		if job.Type == app.RunnerJobTypeOCISync {
			for _, source := range sources[job.ID] {
				st.OutputSensitivity[source.path] = false
			}
			continue
		}
		ownerSources[job.OwnerID] = append(ownerSources[job.OwnerID], sources[job.ID]...)
	}
	if len(ownerSources) == 0 {
		return nil
	}
	ownerIDs := make([]string, 0, len(ownerSources))
	for ownerID := range ownerSources {
		ownerIDs = append(ownerIDs, ownerID)
	}
	var latest []struct{ ID, OwnerID string }
	if err := h.db.WithContext(ctx).Table("terraform_workspace_states t").
		Select("DISTINCT ON (j.owner_id) t.id, j.owner_id").
		Joins("JOIN runner_jobs j ON j.id = t.runner_job_id").
		Where("j.owner_id IN ?", ownerIDs).
		Order("j.owner_id, t.created_at DESC, t.id DESC").Scan(&latest).Error; err != nil {
		return fmt.Errorf("unable to get output sensitivity: %w", err)
	}
	if len(latest) == 0 {
		return nil
	}
	stateOwners := make(map[string]string, len(latest))
	stateIDs := make([]string, 0, len(latest))
	for _, row := range latest {
		stateOwners[row.ID] = row.OwnerID
		stateIDs = append(stateIDs, row.ID)
	}
	var rows []app.TerraformWorkspaceState
	if err := h.db.WithContext(ctx).Scopes(scopes.WithDisableViews).
		Select("id", "contents", "contents_blob").Where("id IN ?", stateIDs).Find(&rows).Error; err != nil {
		return fmt.Errorf("unable to get output sensitivity: %w", err)
	}
	for _, row := range rows {
		var document struct {
			Outputs map[string]struct {
				Value     any  `json:"value"`
				Sensitive bool `json:"sensitive"`
			} `json:"outputs"`
		}
		contents, _ := row.GetContents(ctx, h.cfg.BlobReadEnabled)
		if err := json.Unmarshal(contents, &document); err != nil {
			continue
		}
		for _, source := range ownerSources[stateOwners[row.ID]] {
			output, ok := document.Outputs[source.name]
			if ok && reflect.DeepEqual(output.Value, source.value) {
				st.OutputSensitivity[source.path] = output.Sensitive
			}
		}
	}
	return nil
}
