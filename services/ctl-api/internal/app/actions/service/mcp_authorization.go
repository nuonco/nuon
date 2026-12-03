package service

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	installlookup "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
)

func installMCPTool[In any](s *service, server *mcp.Server, tool *mcp.Tool, operation permissions.OperationID,
	ref func(*In) *string, handler mcp.ToolHandlerFor[In, any]) {
	require.MCPTool(server, tool, require.MCPResolve(require.RequirementDescription{Kind: "point", Operations: []permissions.OperationID{operation}}, func(ctx context.Context, in In, authority *authz.Authority) (*authz.AccessContext, error) {
		orgID, err := require.Org(ctx)
		if err != nil {
			return nil, err
		}
		install, err := installlookup.ByRef(ctx, s.db, orgID, *ref(&in))
		if err != nil {
			return nil, err
		}
		target, err := installlookup.Target(ctx, s.db, install)
		if err != nil {
			return nil, err
		}
		return authority.Require(authz.Requirement{Operation: operation, Target: target})
	}), func(ctx context.Context, request *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		access, err := require.MCPAccess(ctx)
		if err != nil {
			return nil, nil, err
		}
		target, err := access.Target(operation)
		if err != nil {
			return nil, nil, err
		}
		*ref(&in) = target.ID
		return handler(ctx, request, in)
	})
}
