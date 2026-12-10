package plan

import (
	"go.temporal.io/sdk/workflow"

	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	operationroles "github.com/nuonco/nuon/services/ctl-api/internal/pkg/operation-roles"
)

type CreateSyncSecretsPlanRequest struct {
	InstallID string
	Role      string

	WorkflowID string
}

type CreateSyncSecretsPlanResponse struct {
	Plan          *plantypes.SyncSecretsPlan
	RoleSelection *operationroles.RoleSelection
}

// @temporal-gen-v2 workflow
// @execution-timeout 5m
// @task-timeout 1m
// @task-queue "api"
// @id-template {{.Req.WorkflowID}}
func CreateSyncSecretsPlan(ctx workflow.Context, req *CreateSyncSecretsPlanRequest) (CreateSyncSecretsPlanResponse, error) {
	p := Planner{}
	syncPlan, selection, err := p.createSyncSecretsPlan(ctx, req)
	if err != nil {
		return CreateSyncSecretsPlanResponse{}, err
	}
	return CreateSyncSecretsPlanResponse{Plan: syncPlan, RoleSelection: selection}, nil
}
