package helpers

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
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
	var rows []app.TerraformWorkspaceState
	if err := h.db.WithContext(ctx).Select("DISTINCT ON (runner_job_id) *").
		Where("runner_job_id IN ?", jobIDs).
		Order("runner_job_id, created_at DESC, id DESC").Find(&rows).Error; err != nil {
		return fmt.Errorf("unable to get output sensitivity: %w", err)
	}
	for _, row := range rows {
		var document struct {
			Outputs map[string]struct {
				Value     any   `json:"value"`
				Sensitive *bool `json:"sensitive"`
			} `json:"outputs"`
		}
		contents, _ := row.GetContents(ctx, h.cfg.BlobReadEnabled)
		if err := json.Unmarshal(contents, &document); err != nil {
			continue
		}
		for _, source := range sources[*row.RunnerJobID] {
			output, ok := document.Outputs[source.name]
			if ok && output.Sensitive != nil && reflect.DeepEqual(output.Value, source.value) {
				st.OutputSensitivity[source.path] = *output.Sensitive
			}
		}
	}
	return nil
}
