package service

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	apiPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
)

func (s *service) RegisterMCPTools(server *mcp.Server) {
	require.MCPTool(server, apiPkg.MCPReadTool(
		"list_components",
		"List components",
		"List components in the org. Optionally filter by app_id. Returns component name, ID, type, and app association."+apiPkg.MCPListToolHint,
	), require.MCPResolve(require.RequirementDescription{Kind: "collection", Operations: []permissions.OperationID{permissions.ComponentInspect}}, func(ctx context.Context, in mcpListComponentsInput, authority *authz.Authority) (*authz.AccessContext, error) {
		orgID, err := require.Org(ctx)
		if err != nil {
			return nil, err
		}
		resources, err := s.resources(ctx, orgID, false)
		if err != nil {
			return nil, err
		}
		return authority.RequireCollection(permissions.ComponentInspect, resources)
	}), s.mcpListComponents)

	require.MCPTool(server, apiPkg.MCPReadTool(
		"get_component",
		"Get component",
		"Get a component by name or ID. Returns full component details including configs, dependencies, and app info. Accepts either the component name or ID.",
	), require.MCPResolve(require.RequirementDescription{Kind: "point", Operations: []permissions.OperationID{permissions.ComponentInspect}}, func(ctx context.Context, in mcpGetComponentInput, authority *authz.Authority) (*authz.AccessContext, error) {
		orgID, err := require.Org(ctx)
		if err != nil {
			return nil, err
		}
		c, err := s.resolveComponent(ctx, authority, orgID, "", in.Component)
		if err != nil {
			return nil, err
		}
		return authority.Require(authz.Requirement{Operation: permissions.ComponentInspect, Target: componentTarget(c)})
	}), s.mcpGetComponent)

	require.MCPTool(server, apiPkg.MCPReadTool(
		"list_builds",
		"List builds",
		"List the 20 most recent builds for a component. Returns build ID, status, git ref, and timestamp.",
	), require.MCPResolve(require.RequirementDescription{Kind: "collection", Operations: []permissions.OperationID{permissions.ComponentBuildInspect},
		Conditional: []require.ConditionalOperation{{Operation: permissions.ComponentInspect, When: "the caller can read none of the component's builds"}}}, func(ctx context.Context, in mcpListBuildsInput, authority *authz.Authority) (*authz.AccessContext, error) {
		orgID, err := require.Org(ctx)
		if err != nil {
			return nil, err
		}
		resources, err := s.resources(ctx, orgID, true)
		if err != nil {
			return nil, err
		}
		access, err := authority.RequireCollection(permissions.ComponentBuildInspect, resources)
		if err != nil {
			return nil, err
		}
		// As on the HTTP build lists, the caller must see the component or one of its builds.
		var c app.Component
		if err := s.db.WithContext(ctx).Where(app.Component{ID: in.ComponentID, OrgID: orgID}).
			Joins("JOIN apps ON apps.id = components.app_id AND apps.org_id = components.org_id AND apps.deleted_at = 0").Take(&c).Error; err != nil {
			return nil, err
		}
		requirement := authz.Requirement{Operation: permissions.ComponentInspect, Target: componentTarget(&c)}
		if !authority.Check(requirement.Operation, requirement.Target).Matched {
			probe, err := authority.Select(permissions.ComponentBuildInspect, resources)
			if err != nil {
				return nil, err
			}
			target, err := s.visibleBuild(ctx, orgID, c.ID, probe)
			if err != nil {
				return nil, err
			}
			requirement = authz.Requirement{Operation: permissions.ComponentBuildInspect, Target: target}
		}
		return access.Require(requirement)
	}), s.mcpListBuilds)

	require.MCPTool(server, apiPkg.MCPReadTool(
		"get_build",
		"Get build",
		"Get build details by ID including status, git ref, source image ref, and log stream ID for log fetching.",
	), require.MCPResolve(require.RequirementDescription{Kind: "point", Operations: []permissions.OperationID{permissions.ComponentBuildInspect}}, func(ctx context.Context, in mcpGetBuildInput, authority *authz.Authority) (*authz.AccessContext, error) {
		orgID, err := require.Org(ctx)
		if err != nil {
			return nil, err
		}
		target, err := s.buildTarget(ctx, orgID, in.BuildID)
		if err != nil {
			return nil, err
		}
		return authority.Require(authz.Requirement{Operation: permissions.ComponentBuildInspect, Target: target})
	}), s.mcpGetBuild)
}
