package service

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	apiPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

type mcpGetAppInput struct {
	App string `json:"app" jsonschema:"app name or ID"`
}

func (s *service) mcpGetApp(ctx context.Context, _ *mcp.CallToolRequest, in mcpGetAppInput) (*mcp.CallToolResult, any, error) {
	a, err := s.checkedMCPApp(ctx, permissions.AppInspect)
	if err != nil {
		return nil, nil, err
	}

	result, err := s.findApp(ctx, a.OrgID, a.ID)
	if err != nil {
		return nil, nil, err
	}

	return apiPkg.MCPJSONResult(mcpAppWithDerivedStatus(result))
}
