package service

import (
	"context"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installlookup "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
)

func workflowMCPResolver[In any](s *service, mode workflowAccess, refs func(In) (workflowID, stepID, approvalID string)) require.MCPRule[In] {
	return require.MCPResolve(workflowDescription(mode), func(ctx context.Context, in In, authority *authz.Authority) (*authz.AccessContext, error) {
		orgID, err := require.Org(ctx)
		if err != nil {
			return nil, err
		}
		workflowID, stepID, approvalID := refs(in)
		if approvalID != "" {
			target, err := s.resolveWorkflowApproval(ctx, orgID, approvalID)
			if err != nil {
				return nil, err
			}
			workflowID = target.workflow.ID
		} else if stepID != "" {
			var step app.WorkflowStep
			query := s.db.WithContext(ctx).Where(app.WorkflowStep{ID: stepID, OrgID: orgID})
			if workflowID != "" {
				query = query.Where(app.WorkflowStep{InstallWorkflowID: workflowID})
			}
			if err := query.Take(&step).Error; err != nil {
				return nil, err
			}
			workflowID = step.InstallWorkflowID
		}
		workflow, err := s.resolveWorkflow(ctx, orgID, workflowID)
		if err != nil {
			return nil, err
		}
		requirements, err := s.workflowRequirements(ctx, workflow, mode)
		if err != nil {
			return nil, err
		}
		return authority.Require(requirements...)
	})
}

func workflowMCPCollection[In any](s *service) require.MCPRule[In] {
	return require.MCPResolve(require.RequirementDescription{Kind: "collection", Operations: []permissions.OperationID{permissions.WorkflowInspect}}, func(ctx context.Context, _ In, authority *authz.Authority) (*authz.AccessContext, error) {
		orgID, err := require.Org(ctx)
		if err != nil {
			return nil, err
		}
		resources, err := installlookup.WorkflowResources(ctx, s.db, orgID)
		if err != nil {
			return nil, err
		}
		return authority.RequireCollection(permissions.WorkflowInspect, resources)
	})
}
