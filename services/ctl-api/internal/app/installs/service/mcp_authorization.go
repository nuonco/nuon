package service

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installlookup "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
)

// installMCPTool resolves aliases once and passes the authorized ID to the
// handler, matching the canonical install_id supplied to HTTP handlers.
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

func (s *service) mcpInstallsAccess(ctx context.Context, _ mcpListInstallsInput, authority *authz.Authority) (*authz.AccessContext, error) {
	orgID, err := require.Org(ctx)
	if err != nil {
		return nil, err
	}
	resources, err := installlookup.Resources(ctx, s.db, orgID)
	if err != nil {
		return nil, err
	}
	return authority.RequireCollection(permissions.InstallInspect, resources)
}

func (s *service) mcpDeployAccess(ctx context.Context, in mcpGetDeployInput, authority *authz.Authority) (*authz.AccessContext, error) {
	orgID, err := require.Org(ctx)
	if err != nil {
		return nil, err
	}
	var deploy app.InstallDeploy
	if err := s.db.WithContext(ctx).Where(app.InstallDeploy{ID: in.DeployID, OrgID: orgID}).Take(&deploy).Error; err != nil {
		return nil, err
	}
	var component app.InstallComponent
	if err := s.db.WithContext(ctx).Where(&app.InstallComponent{ID: deploy.InstallComponentID, OrgID: orgID}, "ID", "OrgID").Take(&component).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	target, err := installlookup.HistoryTarget(ctx, s.db, orgID, component.InstallID, deploy.ID)
	if err != nil {
		return nil, err
	}
	return authority.Require(authz.Requirement{Operation: permissions.InstallHistoryRead, Target: target})
}
