package executeflow

import (
	"go.temporal.io/sdk/workflow"

	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

// unpauseWorkflowHandler clears the pause flag and triggers a resume so the
// flow continues from the next group.
func (s *Signal) unpauseWorkflowHandler(ctx workflow.Context) error {
	defer s.beginUpdate()()

	if s.intent == pauseIntent {
		s.intent = runIntent
	}
	s.pauseCleared = true
	if !s.Resident {
		s.resumeRequested = true
	}
	return statusactivities.AwaitUpdateFlowStatusMetadata(ctx, statusactivities.UpdateFlowStatusMetadataRequest{
		WorkflowID: s.WorkflowID,
		Metadata:   map[string]any{pauseRequestedAtKey: nil},
	})
}
