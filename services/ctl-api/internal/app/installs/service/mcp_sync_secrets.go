package service

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	apiPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
)

type mcpSyncSecretsInput struct {
	Install  string `json:"install" jsonschema:"install name or ID"`
	PlanOnly bool   `json:"plan_only,omitempty" jsonschema:"if true, only plan the secret sync; do not apply"`
	Role     string `json:"role,omitempty" jsonschema:"optional IAM role name from list_available_roles with operation_type=sync_secrets and principal_type=sandbox; omit to use the configured default"`
}

func (s *service) mcpSyncSecrets(ctx context.Context, _ *mcp.CallToolRequest, in mcpSyncSecretsInput) (*mcp.CallToolResult, any, error) {
	orgID, err := require.Org(ctx)
	if err != nil {
		return nil, nil, err
	}
	if in.Install == "" {
		return nil, nil, fmt.Errorf("install is required")
	}

	started, err := s.startInstallWorkflow(ctx, orgID, in.Install, app.WorkflowTypeSyncSecrets, in.PlanOnly, in.Role, nil)
	if err != nil {
		return nil, nil, err
	}
	return apiPkg.MCPJSONResult(started)
}
