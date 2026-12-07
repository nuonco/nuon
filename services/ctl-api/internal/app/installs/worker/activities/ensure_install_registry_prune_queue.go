package activities

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
)

type EnsureInstallRegistryPruneQueueRequest struct {
	InstallID string `validate:"required"`
}

// @temporal-gen-v2 activity
// @max-retries 3
func (a *Activities) EnsureInstallRegistryPruneQueue(ctx context.Context, req *EnsureInstallRegistryPruneQueueRequest) (*app.Queue, error) {
	return a.helpers.EnsureInstallRegistryPruneQueue(ctx, req.InstallID)
}

type GetInstallRegistryPruneQueueRequest struct {
	InstallID string `validate:"required"`
}

type GetInstallRegistryPruneQueueResponse struct {
	Queue *app.Queue `json:"queue,omitempty"`
}

// @temporal-gen-v2 activity
// @max-retries 3
func (a *Activities) GetInstallRegistryPruneQueue(ctx context.Context, req *GetInstallRegistryPruneQueueRequest) (*GetInstallRegistryPruneQueueResponse, error) {
	var queues []app.Queue
	if err := a.db.WithContext(ctx).
		Where(app.Queue{OwnerID: req.InstallID, Name: helpers.InstallRegistryPruneQueueName}).
		Limit(1).
		Find(&queues).Error; err != nil {
		return nil, fmt.Errorf("unable to get registry prune queue: %w", err)
	}
	if len(queues) == 0 {
		return &GetInstallRegistryPruneQueueResponse{}, nil
	}
	return &GetInstallRegistryPruneQueueResponse{Queue: &queues[0]}, nil
}
