package authz

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx/keys"
)

func TestNativeAuthority(t *testing.T) {
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	grant, err := catalog.Compile("org_one", permissions.BindingScope{Kind: permissions.KindApp, ID: "app_one"}, permissions.AppInspect.Ref())
	require.NoError(t, err)
	authority := &Authority{identity: Identity{AccountID: "account_one", CredentialID: "token_one", OrgID: "org_one"},
		catalog: catalog, grants: []*permissions.CompiledGrant{grant}}
	target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
		Scope: permissions.Scope{Kind: permissions.KindApp, OrgID: "org_one", ID: "app_one"}, AppID: "app_one",
	}}
	sibling := target
	sibling.ID, sibling.AppID = "app_two", "app_two"
	foreign := target
	foreign.OrgID = "org_two"
	for name, tc := range map[string]struct {
		authority    *Authority
		requirements []Requirement
		allowed      bool
	}{
		"selected app":            {authority, []Requirement{{permissions.AppInspect, target}}, true},
		"sibling app":             {authority, []Requirement{{permissions.AppInspect, sibling}}, false},
		"foreign org":             {authority, []Requirement{{permissions.AppInspect, foreign}}, false},
		"wrong operation":         {authority, []Requirement{{permissions.AppDelete, target}}, false},
		"unknown operation":       {authority, []Requirement{{"app.unknown", target}}, false},
		"unresolved target":       {authority, []Requirement{{permissions.AppInspect, permissions.Target{}}}, false},
		"all targets required":    {authority, []Requirement{{permissions.AppInspect, target}, {permissions.AppInspect, sibling}}, false},
		"empty target set":        {authority, nil, false},
		"missing authority":       {nil, []Requirement{{permissions.AppInspect, target}}, false},
		"empty native grants":     {&Authority{identity: authority.identity, catalog: catalog}, []Requirement{{permissions.AppInspect, target}}, false},
		"uninitialized authority": {&Authority{}, []Requirement{{permissions.AppInspect, target}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			access, err := tc.authority.Require(tc.requirements...)
			if !tc.allowed {
				require.ErrorIs(t, err, ErrDenied)
				require.Nil(t, access)
				return
			}
			require.NoError(t, err)
			require.Equal(t, authority.identity, access.Identity())
			require.Equal(t, tc.requirements, access.Requirements())
		})
	}
}

func TestOrgDenialSuggestions(t *testing.T) {
	const org = "org_one"
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	authority := &Authority{identity: Identity{OrgID: org}, catalog: catalog}
	target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindOrg, OrgID: org, ID: org}}}
	definition := func(key roles.Key, refs ...permissions.PermissionRef) *app.RoleDefinition {
		return &app.RoleDefinition{OrgID: org, Managed: true, SystemKey: &key, Scopes: []permissions.ResourceKind{permissions.KindOrg}, Permissions: refs}
	}
	stored := RoleCatalog{Definitions: map[string]*app.RoleDefinition{
		"reader": definition(roles.OrgReader, permissions.OrgMembersRead.Ref()),
		"editor": definition(roles.OrgEditor, permissions.OrgUpdate.Ref(), permissions.OrgStatsRead.Ref()),
		"admin":  definition(roles.OrgAdmin, permissions.OrgMembersRead.Ref(), permissions.OrgUpdate.Ref(), permissions.OrgDelete.Ref()),
	}}
	_, all := authority.Require(Requirement{permissions.OrgMembersRead, target}, Requirement{permissions.OrgUpdate, target})
	anyOf := authority.RequireAnyOrgOperation(org, permissions.OrgMembersRead, permissions.OrgUpdate)
	for name, tc := range map[string]struct {
		denial error
		want   []string
	}{
		"retain incomparable alternatives and omit strict supersets": {anyOf, []string{"org_editor", "org_reader"}},
		"one role must cover the entire conjunction":                 {all, []string{"org_admin"}},
	} {
		t.Run(name, func(t *testing.T) {
			response, ok := stderr.AuthorizationResponse(t.Context(), stored.ExplainDenial(org, tc.denial))
			require.True(t, ok)
			require.NotNil(t, response.Authorization)
			var keys []string
			for _, suggestion := range response.Authorization.SuggestedBindings {
				keys = append(keys, suggestion.RoleKey)
			}
			require.Equal(t, tc.want, keys)
		})
	}
}

func TestCheckedTargetSnapshots(t *testing.T) {
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	grant, err := catalog.Compile("org_one", permissions.BindingScope{Kind: permissions.KindOrg, ID: "org_one"}, permissions.LogStreamRead.Ref(), permissions.LogStreamAppend.Ref())
	require.NoError(t, err)
	authority := &Authority{identity: Identity{AccountID: "account_one", CredentialID: "token_one", OrgID: "org_one"},
		catalog: catalog, grants: []*permissions.CompiledGrant{grant}}
	target := permissions.Target{
		ResolvedTarget: permissions.ResolvedTarget{
			Scope: permissions.Scope{Kind: permissions.KindLogStream, OrgID: "org_one", ID: "stream_one"}, AppID: "app_one", InstallID: "install_one",
		},
		RelatedJobs: []permissions.Scope{
			{Kind: permissions.KindRunnerJob, OrgID: "org_one", ID: "job_two"},
			{Kind: permissions.KindRunnerJob, OrgID: "org_one", ID: "job_one"},
		},
		RelatedRunners: []permissions.Scope{
			{Kind: permissions.KindRunner, OrgID: "org_one", ID: "runner_two"},
			{Kind: permissions.KindRunner, OrgID: "org_one", ID: "runner_one"},
		},
	}
	access, err := authority.Require(Requirement{permissions.LogStreamRead, target})
	require.NoError(t, err)
	expected := access.Requirements()
	target.RelatedJobs[0].ID, target.RelatedRunners[0].ID = "changed_job", "changed_runner"
	copy := access.Requirements()
	copy[0].Target.RelatedJobs[0].ID, copy[0].Target.RelatedRunners[0].ID = "changed_job", "changed_runner"
	checked, err := access.Target(permissions.LogStreamRead)
	require.NoError(t, err)
	require.Equal(t, "app_one", checked.AppID)
	require.Equal(t, "install_one", checked.InstallID)
	require.Equal(t, []permissions.Scope{
		{Kind: permissions.KindRunnerJob, OrgID: "org_one", ID: "job_one"},
		{Kind: permissions.KindRunnerJob, OrgID: "org_one", ID: "job_two"},
	}, checked.RelatedJobs)
	require.Equal(t, []permissions.Scope{
		{Kind: permissions.KindRunner, OrgID: "org_one", ID: "runner_one"},
		{Kind: permissions.KindRunner, OrgID: "org_one", ID: "runner_two"},
	}, checked.RelatedRunners)
	checked.RelatedRunners[0].ID = "changed_again"
	require.Equal(t, expected, access.Requirements())
	for name, mutate := range map[string]func(*permissions.Target){
		"app changes":     func(t *permissions.Target) { t.AppID = "app_two" },
		"install changes": func(t *permissions.Target) { t.InstallID = "install_two" },
		"jobs change":     func(t *permissions.Target) { t.RelatedJobs[0].ID = "job_three" },
		"runners change":  func(t *permissions.Target) { t.RelatedRunners[0].ID = "runner_three" },
	} {
		t.Run(name, func(t *testing.T) {
			changed, err := access.Target(permissions.LogStreamRead)
			require.NoError(t, err)
			mutate(&changed)
			result, err := access.Require(Requirement{permissions.LogStreamAppend, changed})
			require.ErrorIs(t, err, ErrDenied)
			require.Nil(t, result)
			require.Equal(t, expected, access.Requirements())
		})
	}
	duplicate, err := access.Target(permissions.LogStreamRead)
	require.NoError(t, err)
	duplicate.RelatedJobs[0], duplicate.RelatedJobs[1] = duplicate.RelatedJobs[1], duplicate.RelatedJobs[0]
	duplicate.RelatedRunners = append(duplicate.RelatedRunners, duplicate.RelatedRunners[0])
	again, err := access.Require(Requirement{permissions.LogStreamRead, duplicate})
	require.NoError(t, err)
	require.Equal(t, expected, again.Requirements())
	other := duplicate
	other.ID = "stream_two"
	combined, err := access.Require(Requirement{permissions.LogStreamRead, other})
	require.NoError(t, err)
	require.Len(t, combined.Requirements(), 2)
	_, err = combined.Target(permissions.LogStreamRead)
	require.ErrorContains(t, err, "multiple checked targets")
	_, err = combined.Target(permissions.LogStreamAppend)
	require.ErrorContains(t, err, "no checked target")
}

func TestRequestAuthorityIdentity(t *testing.T) {
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	identity := Identity{AccountID: "account_one", CredentialID: "token_one", OrgID: "org_one"}
	authority := &Authority{identity: identity, catalog: catalog}
	for name, tc := range map[string]struct {
		accountID, credentialID, orgID string
		attach, allowed                bool
	}{
		"same identity":     {"account_one", "token_one", "org_one", true, true},
		"different account": {"account_two", "token_one", "org_one", true, false},
		"different token":   {"account_one", "token_two", "org_one", true, false},
		"missing token":     {"account_one", "", "org_one", true, false},
		"different org":     {"account_one", "token_one", "org_two", true, false},
		"missing native":    {"account_one", "token_one", "org_one", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			legacy := &permissions.AccountPermissions{Sources: map[string]permissions.PermissionSource{
				"org_one": {Permission: permissions.PermissionAll},
			}}
			ctx := cctx.SetAccountContext(context.Background(), &app.Account{ID: tc.accountID, Authority: legacy})
			ctx = cctx.SetOrgIDContext(ctx, tc.orgID)
			ctx = context.WithValue(ctx, keys.TokenIDCtxKey, tc.credentialID)
			if tc.attach {
				ctx = WithAuthority(ctx, authority)
			}
			got, err := RequestAuthority(ctx)
			if tc.allowed {
				require.NoError(t, err)
				require.Same(t, authority, got)
			} else {
				require.ErrorIs(t, err, ErrDenied)
				require.Nil(t, got)
			}
		})
	}
}
