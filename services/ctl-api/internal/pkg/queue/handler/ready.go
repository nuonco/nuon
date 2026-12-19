package handler

import (
	"time"

	"github.com/pkg/errors"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
)

const (
	ReadyHandlerName string = "ready"
	ReadyHandlerType        = handlerTypeUpdate
)

type ReadyRequest struct{}

type ReadyResponse struct {
	RunID          string        `json:"run_id"`
	ExecuteTimeout time.Duration `json:"execute_timeout"`
}

func (h *handler) readyHandler(ctx workflow.Context, req *ReadyRequest) (*ReadyResponse, error) {
	if err := workflow.Await(ctx, func() bool {
		return h.ready
	}); err != nil {
		return nil, errors.Wrap(err, "unable to await for ready")
	}

	return &ReadyResponse{
		RunID:          workflow.GetInfo(ctx).WorkflowExecution.RunID,
		ExecuteTimeout: signal.DeriveTimeout(h.sig),
	}, nil
}
