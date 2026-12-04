package service

import (
	"context"
	"slices"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	installlookup "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
)

// Install tools read the installed procedure; catalog tools require separate
// app-definition access. Both pass their checked identities to the consumer.
func (s *service) mcpRunbookAccess(ctx context.Context, installRef, appID, runbookRef string, execute bool, authority *authz.Authority) (*authz.AccessContext, error) {
	orgID, err := require.Org(ctx)
	if err != nil {
		return nil, err
	}
	if installRef != "" {
		install, err := installlookup.ByRef(ctx, s.db, orgID, installRef)
		if err != nil {
			return nil, err
		}
		target, err := installlookup.Target(ctx, s.db, install)
		if err != nil {
			return nil, err
		}
		operation := permissions.InstallRunbookInspect
		if execute {
			operation = permissions.InstallExecute
		}
		return authority.Require(authz.Requirement{Operation: operation, Target: target})
	}
	var runbook app.Runbook
	if runbookRef != "" {
		var candidates []app.Runbook
		if err := s.db.WithContext(ctx).Where(&app.Runbook{OrgID: orgID}, "OrgID").
			Where(s.db.Where(&app.Runbook{ID: runbookRef}, "ID").Or(&app.Runbook{Name: runbookRef}, "Name")).
			Order("id").Find(&candidates).Error; err != nil {
			return nil, err
		}
		if i := slices.IndexFunc(candidates, func(r app.Runbook) bool { return r.ID == runbookRef }); i >= 0 {
			candidates = candidates[i : i+1]
		}
		runbook, err = require.VisibleMatch(authority, permissions.RunbookInspect, candidates, func(r app.Runbook) permissions.Target {
			return permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
				Scope: permissions.Scope{Kind: permissions.KindOperation, OrgID: r.OrgID, ID: r.ID}, AppID: r.AppID,
			}}
		})
		if err != nil {
			return nil, err
		}
		appID = runbook.AppID
	}
	var parent app.App
	if err := s.db.WithContext(ctx).Where(&app.App{ID: appID, OrgID: orgID}, "ID", "OrgID").Take(&parent).Error; err != nil {
		return nil, err
	}
	target := applookup.Target(&parent)
	if runbook.ID != "" {
		target.Scope.Kind, target.Scope.ID = permissions.KindOperation, runbook.ID
	}
	return authority.Require(authz.Requirement{Operation: permissions.RunbookInspect, Target: target})
}

func (s *service) mcpListAccess(ctx context.Context, in mcpListRunbooksInput, authority *authz.Authority) (*authz.AccessContext, error) {
	return s.mcpRunbookAccess(ctx, in.Install, in.AppID, "", false, authority)
}

func (s *service) mcpGetAccess(ctx context.Context, in mcpGetRunbookInput, authority *authz.Authority) (*authz.AccessContext, error) {
	ref := in.Runbook
	if ref == "" {
		ref = in.RunbookID
	}
	return s.mcpRunbookAccess(ctx, in.Install, "", ref, false, authority)
}

func (s *service) mcpRunAccess(ctx context.Context, in mcpRunRunbookInput, authority *authz.Authority) (*authz.AccessContext, error) {
	return s.mcpRunbookAccess(ctx, in.Install, "", "", true, authority)
}
