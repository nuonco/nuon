package client

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/signals/executeflow"
)

type GracefulCancelWorkflowRequest struct {
	InstallWorkflowID string
}

func (c *Client) GracefulCancelWorkflow(ctx context.Context, req *GracefulCancelWorkflowRequest) (*executeflow.GracefulCancelResponse, error) {
	qs, err := c.findQueueSignalByOwner(ctx, req.InstallWorkflowID, "install_workflows", executeflow.SignalType)
	if err != nil {
		return nil, fmt.Errorf("unable to find execute-flow queue signal: %w", err)
	}

	var resp executeflow.GracefulCancelResponse
	if err := c.updateWithStartUntilCompleted(ctx, qs, "graceful-cancel", &resp); err != nil {
		return nil, fmt.Errorf("unable to send graceful-cancel update: %w", err)
	}

	return &resp, nil
}
