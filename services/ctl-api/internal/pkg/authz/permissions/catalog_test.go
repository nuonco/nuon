package permissions

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalogScopeContract(t *testing.T) {
	for name, tc := range map[string]struct {
		outerScopes []ResourceKind
		innerScopes []ResourceKind
		members     []PermissionRef
		wantError   string
	}{
		"narrow nested bundle":               {[]ResourceKind{KindInstall}, []ResourceKind{KindInstall}, []PermissionRef{InstallInspect.Ref(), LogStreamRead.Ref()}, ""},
		"parent bypasses nested restriction": {[]ResourceKind{KindOrg}, []ResourceKind{KindInstall}, []PermissionRef{InstallInspect.Ref(), LogStreamRead.Ref()}, "cannot include"},
		"incompatible mixed operations":      {[]ResourceKind{KindLogStream}, []ResourceKind{KindLogStream}, []PermissionRef{InstallInspect.Ref(), LogStreamRead.Ref()}, "cannot include"},
		"missing member":                     {[]ResourceKind{KindInstall}, []ResourceKind{KindInstall}, []PermissionRef{"missing.operation"}, "unknown permission"},
		"cycle":                              {[]ResourceKind{KindInstall}, []ResourceKind{KindInstall}, []PermissionRef{"test:outer"}, "cycle"},
		"empty bundle":                       {[]ResourceKind{KindInstall}, []ResourceKind{KindInstall}, nil, "requires scopes and members"},
	} {
		t.Run(name, func(t *testing.T) {
			operations := []OperationDefinition{
				{ID: InstallInspect, Title: "Inspect", Description: "Inspect install", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall}, Targets: []ResourceKind{KindInstall}},
				{ID: LogStreamRead, Title: "Logs", Description: "Read logs", Scopes: []ResourceKind{KindOrg, KindApp, KindInstall, KindLogStream}, Targets: []ResourceKind{KindLogStream}},
			}
			bundles := []BundleDefinition{
				{ID: "test:outer", Title: "Outer", Description: "Nested bundle", Scopes: tc.outerScopes, Members: []PermissionRef{"test:inner"}},
				{ID: "test:inner", Title: "Inner", Description: "Narrow bundle", Scopes: tc.innerScopes, Members: tc.members},
			}
			catalog, err := NewCatalog(operations, bundles)
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			grant, err := catalog.Compile("org_one", BindingScope{KindInstall, "install_one"}, "test:outer")
			require.NoError(t, err)
			assert.Equal(t, []OperationID{InstallInspect, LogStreamRead}, grant.Operations())
			_, err = catalog.Compile("org_one", BindingScope{KindOrg, "org_one"}, "test:outer")
			require.ErrorContains(t, err, "unsupported permission")
			operations[0].Scopes[0] = KindLogStream
			bundles[1].Members[0] = "missing.operation"
			assert.Equal(t, []OperationID{InstallInspect, LogStreamRead}, grant.Operations())
			_, err = catalog.Compile("org_one", BindingScope{KindInstall, "install_two"}, "test:outer")
			require.NoError(t, err)
		})
	}
}

func TestCatalogBindingValidation(t *testing.T) {
	catalog, err := DefaultCatalog()
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		org   string
		scope BindingScope
		refs  []PermissionRef
	}{
		"wildcard tenant":                  {"*", BindingScope{KindInstall, "*"}, []PermissionRef{InstallRead.Ref()}},
		"foreign org":                      {"org_one", BindingScope{KindOrg, "org_two"}, []PermissionRef{OrgRead.Ref()}},
		"partial wildcard":                 {"org_one", BindingScope{KindInstall, "install_*"}, []PermissionRef{InstallRead.Ref()}},
		"empty id":                         {"org_one", BindingScope{KindInstall, ""}, []PermissionRef{InstallRead.Ref()}},
		"unknown kind":                     {"org_one", BindingScope{"unknown", "one"}, []PermissionRef{InstallRead.Ref()}},
		"empty references":                 {"org_one", BindingScope{KindInstall, "one"}, nil},
		"unknown reference":                {"org_one", BindingScope{KindInstall, "one"}, []PermissionRef{"missing:bundle"}},
		"legacy bundle is not native":      {"org_one", BindingScope{KindInstall, "one"}, []PermissionRef{"install.read"}},
		"mixed install and logs at stream": {"org_one", BindingScope{KindLogStream, "one"}, []PermissionRef{InstallInspect.Ref(), LogStreamRead.Ref()}},
		"runner read at job":               {"org_one", BindingScope{KindRunnerJob, "job_one"}, []PermissionRef{RunnerInspect.Ref()}},
		"runner templates at job":          {"org_one", BindingScope{KindRunnerJob, "job_one"}, []PermissionRef{RunnerSandboxConfigRead.Ref()}},
		"app automation at install":        {"org_one", BindingScope{KindInstall, "install_one"}, []PermissionRef{AppAutomationManage.Ref()}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := catalog.Compile(tc.org, tc.scope, tc.refs...)
			require.Error(t, err)
		})
	}
	for name, tc := range map[string]struct {
		id     OperationID
		scopes []ResourceKind
	}{
		"bundle namespace":      {"install:read", []ResourceKind{KindInstall}},
		"undotted operation":    {"read", []ResourceKind{KindInstall}},
		"empty segment":         {"install..read", []ResourceKind{KindInstall}},
		"unimplemented matcher": {InstallInspect, []ResourceKind{KindLogStream}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NewCatalog([]OperationDefinition{{ID: tc.id, Title: "Inspect", Description: "Inspect install", Scopes: tc.scopes, Targets: []ResourceKind{KindInstall}}}, nil)
			require.Error(t, err)
		})
	}
}

func TestCatalogSnapshot(t *testing.T) {
	catalog, err := DefaultCatalog()
	require.NoError(t, err)
	operations, bundles := catalog.Operations(), catalog.Bundles()
	slices.Reverse(operations)
	slices.Reverse(bundles)
	for i := range bundles {
		slices.Reverse(bundles[i].Members)
	}
	reordered, err := NewCatalog(operations, bundles)
	require.NoError(t, err)
	assert.Equal(t, catalog.Revision(), reordered.Revision())
	for i := range 16 {
		t.Run(string(rune('a'+i)), func(t *testing.T) {
			t.Parallel()
			shared, err := DefaultCatalog()
			require.NoError(t, err)
			assert.Same(t, catalog, shared)
			ops, refs := shared.Operations(), shared.Bundles()
			ops[0].Scopes[0], ops[0].Targets[0] = "bad", "bad"
			refs[0].Scopes[0], refs[0].Members[0] = "bad", "bad"
			assert.Equal(t, reordered.Operations(), shared.Operations())
			assert.Equal(t, reordered.Bundles(), shared.Bundles())
			grant, err := shared.Compile("org_one", BindingScope{KindInstall, "install_one"}, InstallInspect.Ref())
			require.NoError(t, err)
			grant.Operations()[0] = InstallExecute
			scopes, err := shared.QueryScopes(InstallInspect, KindInstall, "org_one", []*CompiledGrant{grant})
			require.NoError(t, err)
			scopes[0].ID = "install_two"
			scopes, err = shared.QueryScopes(InstallInspect, KindInstall, "org_one", []*CompiledGrant{grant})
			require.NoError(t, err)
			assert.Equal(t, []BindingScope{{KindInstall, "install_one"}}, scopes)
			assert.Equal(t, []OperationID{InstallInspect}, grant.Operations())
		})
	}
}

func TestCatalogRejectsInvalidAuthority(t *testing.T) {
	catalog, err := DefaultCatalog()
	require.NoError(t, err)
	grant, err := catalog.Compile("org_one", BindingScope{KindInstall, "install_one"}, InstallInspect.Ref())
	require.NoError(t, err)
	operations := catalog.Operations()
	operations[0].Description += " revised"
	other, err := NewCatalog(operations, catalog.Bundles())
	require.NoError(t, err)
	stale, err := other.Compile("org_one", BindingScope{KindInstall, "install_one"}, InstallInspect.Ref())
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		grants []*CompiledGrant
		want   MatchReason
	}{
		"empty grants":                        {nil, ReasonNoGrant},
		"nil alongside valid grant":           {[]*CompiledGrant{grant, nil}, ReasonInvalidGrant},
		"uncompiled alongside valid grant":    {[]*CompiledGrant{grant, {}}, ReasonInvalidGrant},
		"other catalog alongside valid grant": {[]*CompiledGrant{grant, stale}, ReasonInvalidGrant},
	} {
		t.Run(name, func(t *testing.T) {
			target := Target{ResolvedTarget: ResolvedTarget{Scope: Scope{KindInstall, "org_one", "install_one"}, AppID: "app_one", InstallID: "install_one"}}
			assert.Equal(t, tc.want, catalog.Match(Check{Operation: InstallInspect, Target: target, Grants: tc.grants}).Reason)
		})
	}
}
