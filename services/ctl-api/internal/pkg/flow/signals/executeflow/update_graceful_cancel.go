package executeflow

import (
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/signals/executeworkflowstepgroup"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

const cancelAfterGroupRequestedAtKey = executeworkflowstepgroup.CancelAfterGroupRequestedAtKey

type GracefulCancelResponse struct {
	WorkflowID string `json:"workflow_id"`
	Draining   bool   `json:"draining"`
}

func (s *Signal) gracefulCancelHandler(ctx workflow.Context) (*GracefulCancelResponse, error) {
	defer s.beginUpdate()()

	resp := &GracefulCancelResponse{WorkflowID: s.WorkflowID}
	if s.intent == cancelIntent {
		return resp, nil
	}

	decision, err := s.readResidentSchedule(ctx)
	if err != nil {
		return nil, err
	}
	if s.intent == cancelIntent || decision.State == residentScheduleComplete {
		return resp, nil
	}
	if len(s.activeComponentGroups) == 0 && s.groupsDispatching == 0 && (decision.State != residentScheduleRunnable || s.activeGroupQueueSignalID == "") {
		if err := s.cancelWorkflow(ctx); err != nil {
			return nil, err
		}
		return resp, nil
	}

	s.intent = drainIntent
	resp.Draining = true
	if err := statusactivities.AwaitUpdateFlowStatusMetadata(ctx, statusactivities.UpdateFlowStatusMetadataRequest{
		WorkflowID: s.WorkflowID,
		Metadata:   map[string]any{cancelAfterGroupRequestedAtKey: workflow.Now(ctx).Unix()},
	}); err != nil {
		return nil, err
	}
	return resp, nil
}
