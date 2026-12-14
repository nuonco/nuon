package executeflow

import (
	"go.temporal.io/sdk/workflow"

	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

const pauseRequestedAtKey = "pause_requested_at"

// pauseWorkflowHandler sets the pause flag so the flow pauses after
// the current group completes.
func (s *Signal) pauseWorkflowHandler(ctx workflow.Context) error {
	defer s.beginUpdate()()

	s.intent = max(s.intent, pauseIntent)
	s.pauseCleared = false
	return statusactivities.AwaitUpdateFlowStatusMetadata(ctx, statusactivities.UpdateFlowStatusMetadataRequest{
		WorkflowID: s.WorkflowID,
		Metadata:   map[string]any{pauseRequestedAtKey: workflow.Now(ctx).Unix()},
	})
}
