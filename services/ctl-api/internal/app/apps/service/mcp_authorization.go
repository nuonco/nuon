package service

import (
	"context"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
)

func appMCPResolver[In any](s *service, operation permissions.OperationID, ref func(In) string) require.MCPRule[In] {
	return require.MCPResolve(require.RequirementDescription{Kind: "point", Operations: []permissions.OperationID{operation}}, func(ctx context.Context, in In, authority *authz.Authority) (*authz.AccessContext, error) {
		orgID, err := require.Org(ctx)
		if err != nil {
			return nil, err
		}
		a, err := applookup.ByRef(ctx, s.db, orgID, ref(in))
		if err != nil {
			return nil, err
		}
		return authority.Require(authz.Requirement{Operation: operation, Target: applookup.Target(a)})
	})
}

func (s *service) checkedMCPApp(ctx context.Context, operation permissions.OperationID) (*app.App, error) {
	access, err := require.MCPAccess(ctx)
	if err != nil {
		return nil, err
	}
	target, err := access.Target(operation)
	if err != nil {
		return nil, err
	}
	var a app.App
	err = s.db.WithContext(ctx).Where(app.App{ID: target.ID, OrgID: target.OrgID}).Take(&a).Error
	return &a, err
}

func (s *service) mcpAppsAccess(ctx context.Context, _ mcpListAppsInput, authority *authz.Authority) (*authz.AccessContext, error) {
	orgID, err := require.Org(ctx)
	if err != nil {
		return nil, err
	}
	resources, err := applookup.Resources(ctx, s.db, orgID)
	if err != nil {
		return nil, err
	}
	return authority.RequireCollection(permissions.AppInspect, resources)
}
