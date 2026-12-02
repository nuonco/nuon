package activities

import (
	"context"
)

type CreateActionWorkflowRunTokenRequest struct {
	RunnerID string `validate:"required"`
}

type CreateActionWorkflowRunTokenResponse struct {
	APIURL string `json:"api_url"`
}

// @temporal-gen-v2 activity
// @by-field RunnerID
func (a *Activities) CreateActionWorkflowRunToken(ctx context.Context, req *CreateActionWorkflowRunTokenRequest) (*CreateActionWorkflowRunTokenResponse, error) {
	return &CreateActionWorkflowRunTokenResponse{
		APIURL: a.cfg.PublicAPIURL,
	}, nil
}
