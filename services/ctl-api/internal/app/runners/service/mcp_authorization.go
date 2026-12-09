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

func ownerLogMCPTool[In any](s *service, server *mcp.Server, tool *mcp.Tool, ownerType string,
	ownerID func(In) string, handler mcp.ToolHandlerFor[In, any]) {
	require.MCPTool(server, tool, require.MCPResolve(require.RequirementDescription{Kind: "point", Operations: []permissions.OperationID{permissions.LogStreamRead}}, func(ctx context.Context, in In, authority *authz.Authority) (*authz.AccessContext, error) {
		orgID, err := require.Org(ctx)
		if err != nil {
			return nil, err
		}
		id, err := s.resolveOwnerLogStream(ctx, orgID, ownerType, ownerID(in))
		if err != nil {
			return nil, err
		}
		target, err := s.logStreamTarget(ctx, orgID, id)
		if err != nil {
			return nil, err
		}
		return authority.Require(authz.Requirement{Operation: permissions.LogStreamRead, Target: target})
	}), handler)
}

func checkedLogStream(ctx context.Context) (permissions.Target, error) {
	access, err := require.MCPAccess(ctx)
	if err != nil {
		return permissions.Target{}, err
	}
	return access.Target(permissions.LogStreamRead)
}

// Step metadata is workflow-owned even before a log stream exists. Once linked,
// the checked stream ID is consumed directly rather than resolving the link again.
func (s *service) stepLogsAccess(ctx context.Context, in mcpGetWorkflowStepLogsInput, authority *authz.Authority) (*authz.AccessContext, error) {
	orgID, err := require.Org(ctx)
	if err != nil {
		return nil, err
	}
	var step app.WorkflowStep
	if err := s.db.WithContext(ctx).Where(&app.WorkflowStep{ID: in.StepID, OrgID: orgID}, "ID", "OrgID").Take(&step).Error; err != nil {
		return nil, err
	}
	workflow, err := installlookup.WorkflowTarget(ctx, s.db, orgID, step.InstallWorkflowID)
	if err != nil {
		return nil, err
	}
	requirements := []authz.Requirement{{Operation: permissions.WorkflowInspect, Target: workflow}}
	if step.StepTargetID != "" && stepTargetHasLogs(step.StepTargetType) {
		id, err := s.resolveStepLogStream(ctx, orgID, step.StepTargetType, step.StepTargetID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		if err == nil {
			target, err := s.logStreamTarget(ctx, orgID, id)
			if err != nil {
				return nil, err
			}
			requirements = append(requirements, authz.Requirement{Operation: permissions.LogStreamRead, Target: target})
		}
	}
	return authority.Require(requirements...)
}
