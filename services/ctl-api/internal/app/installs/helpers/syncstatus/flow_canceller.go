package syncstatus

import (
	"context"

	flowclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/client"
)

type flowCanceller struct {
	client *flowclient.Client
}

func NewFlowCanceller(client *flowclient.Client) WorkflowCanceller {
	if client == nil {
		return nil
	}
	return flowCanceller{client: client}
}

func (f flowCanceller) GracefulCancelWorkflow(ctx context.Context, workflowID string) error {
	_, err := f.client.GracefulCancelWorkflow(ctx, &flowclient.GracefulCancelWorkflowRequest{
		InstallWorkflowID: workflowID,
	})
	return err
}

func (f flowCanceller) CancelWorkflow(ctx context.Context, workflowID string) error {
	_, err := f.client.CancelWorkflow(ctx, &flowclient.CancelWorkflowRequest{
		InstallWorkflowID: workflowID,
	})
	return err
}
