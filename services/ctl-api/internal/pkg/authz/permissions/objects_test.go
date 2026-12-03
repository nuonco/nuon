package permissions

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestObject(t *testing.T) {
	assert.Equal(t, "org_one:app/app_one", Object("org_one", KindApp, "app_one"))
	assert.Equal(t, "org_one:install/install_one", Object("org_one", KindInstall, "install_one"))
	assert.Equal(t, "org_one:stack/install_one", Object("org_one", KindStack, "install_one"))

	// StackObject must keep the exact key shape already written to role rows.
	assert.Equal(t, "org_one:stack/install_one", StackObject("org_one", "install_one"))
}

// Only one ":" so CanPerform's parent fallback resolves to the org, not a kind.
func TestObjectParentIsTheOrg(t *testing.T) {
	const org = "org_one"
	obj := Object(org, KindStack, "install_one")

	set := Set(NewSet())
	require.NoError(t, set.Add(map[string]*string{org: PermissionAll.ToStrPtr()}))

	assert.NoError(t, set.CanPerform(obj, PermissionRead))
}

func TestBindingScopeMatching(t *testing.T) {
	catalog, err := DefaultCatalog()
	require.NoError(t, err)
	install := func(org, app, id string) Target {
		return Target{ResolvedTarget: ResolvedTarget{Scope: Scope{KindInstall, org, id}, AppID: app, InstallID: id}}
	}
	stream := Target{ResolvedTarget: ResolvedTarget{Scope: Scope{KindLogStream, "org_one", "stream_one"}, AppID: "app_one", InstallID: "install_one"}}
	for name, tc := range map[string]struct {
		scope     BindingScope
		operation OperationID
		target    Target
		want      MatchReason
	}{
		"exact install":                            {BindingScope{KindInstall, "install_one"}, InstallInspect, install("org_one", "app_one", "install_one"), ReasonMatched},
		"sibling install":                          {BindingScope{KindInstall, "install_one"}, InstallInspect, install("org_one", "app_one", "install_two"), ReasonNoGrant},
		"app descendant":                           {BindingScope{KindApp, "app_one"}, InstallInspect, install("org_one", "app_one", "install_two"), ReasonMatched},
		"sibling app":                              {BindingScope{KindApp, "app_one"}, InstallInspect, install("org_one", "app_two", "install_two"), ReasonNoGrant},
		"org descendant":                           {BindingScope{KindOrg, "org_one"}, InstallInspect, install("org_one", "app_two", "install_two"), ReasonMatched},
		"foreign tenant same ids":                  {BindingScope{KindOrg, "*"}, InstallInspect, install("org_two", "app_one", "install_one"), ReasonNoGrant},
		"install wildcard future resource":         {BindingScope{KindInstall, "*"}, InstallInspect, install("org_one", "app_two", "install_future"), ReasonMatched},
		"shared install scope reads logs":          {BindingScope{KindInstall, "install_one"}, LogStreamRead, stream, ReasonMatched},
		"sibling logs":                             {BindingScope{KindInstall, "install_two"}, LogStreamRead, stream, ReasonNoGrant},
		"no upward permission":                     {BindingScope{KindInstall, "install_one"}, AppInspect, Target{ResolvedTarget: ResolvedTarget{Scope: Scope{KindApp, "org_one", "app_one"}, AppID: "app_one"}}, ReasonNoGrant},
		"scoped binding inspects its org":          {BindingScope{KindInstall, "install_one"}, OrgInspect, Target{ResolvedTarget: ResolvedTarget{Scope: Scope{KindOrg, "org_one", "org_one"}}}, ReasonMatched},
		"scoped binding reads org features":        {BindingScope{KindApp, "app_one"}, OrgFeaturesRead, Target{ResolvedTarget: ResolvedTarget{Scope: Scope{KindOrg, "org_one", "org_one"}}}, ReasonMatched},
		"scoped binding not another org":           {BindingScope{KindInstall, "*"}, OrgInspect, Target{ResolvedTarget: ResolvedTarget{Scope: Scope{KindOrg, "org_two", "org_two"}}}, ReasonNoGrant},
		"scoped binding no other org reads":        {BindingScope{KindInstall, "install_one"}, OrgMembersRead, Target{ResolvedTarget: ResolvedTarget{Scope: Scope{KindOrg, "org_one", "org_one"}}}, ReasonNoGrant},
		"missing ancestry does not match wildcard": {BindingScope{KindInstall, "*"}, LogStreamRead, Target{ResolvedTarget: ResolvedTarget{Scope: Scope{KindLogStream, "org_one", "stream_one"}}}, ReasonNoGrant},
		"invalid ancestry":                         {BindingScope{KindInstall, "*"}, InstallInspect, Target{ResolvedTarget: ResolvedTarget{Scope: Scope{KindInstall, "org_one", "install_one"}, InstallID: "install_one"}}, ReasonInvalidTarget},
		"wildcard target":                          {BindingScope{KindInstall, "*"}, InstallInspect, install("org_one", "app_one", "*"), ReasonInvalidTarget},
		"bundle is not an operation":               {BindingScope{KindInstall, "install_one"}, OperationID(InstallRead), install("org_one", "app_one", "install_one"), ReasonInvalidPermission},
	} {
		t.Run(name, func(t *testing.T) {
			grant, err := catalog.Compile("org_one", tc.scope, InstallRead.Ref())
			require.NoError(t, err)
			got := catalog.Match(Check{Operation: tc.operation, Target: tc.target, Grants: []*CompiledGrant{grant}})
			assert.Equal(t, PermissionMatch{Matched: tc.want == ReasonMatched, Reason: tc.want}, got)
		})
	}
	automation, err := catalog.Compile("org_one", BindingScope{KindApp, "app_one"}, AppAutomationManage.Ref())
	require.NoError(t, err)
	for _, tc := range []struct {
		target Target
		want   bool
	}{{install("org_one", "app_one", "install_future"), true}, {install("org_one", "app_two", "install_two"), false}} {
		assert.Equal(t, tc.want, catalog.Match(Check{Operation: AppAutomationManage, Target: tc.target, Grants: []*CompiledGrant{automation}}).Matched)
	}
}

func TestBindingUnionKeepsOperationScopePairs(t *testing.T) {
	catalog, err := DefaultCatalog()
	require.NoError(t, err)
	read, err := catalog.Compile("org_one", BindingScope{KindInstall, "install_one"}, InstallInspect.Ref())
	require.NoError(t, err)
	deploy, err := catalog.Compile("org_one", BindingScope{KindInstall, "install_two"}, InstallExecute.Ref())
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		operation OperationID
		id        string
		allowed   bool
	}{
		"read A":          {InstallInspect, "install_one", true},
		"deploy B":        {InstallExecute, "install_two", true},
		"cannot deploy A": {InstallExecute, "install_one", false},
		"cannot read B":   {InstallInspect, "install_two", false},
	} {
		t.Run(name, func(t *testing.T) {
			for _, grants := range [][]*CompiledGrant{{read, deploy}, {deploy, read}} {
				target := Target{ResolvedTarget: ResolvedTarget{Scope: Scope{KindInstall, "org_one", tc.id}, AppID: "app_one", InstallID: tc.id}}
				assert.Equal(t, tc.allowed, catalog.Match(Check{Operation: tc.operation, Target: target, Grants: grants}).Matched)
				scopes, err := catalog.QueryScopes(tc.operation, KindInstall, "org_one", grants)
				require.NoError(t, err)
				expectedID := "install_one"
				if tc.operation == InstallExecute {
					expectedID = "install_two"
				}
				assert.Equal(t, []BindingScope{{KindInstall, expectedID}}, scopes)
			}
		})
	}
	readB, err := catalog.Compile("org_one", BindingScope{KindInstall, "install_two"}, InstallInspect.Ref())
	require.NoError(t, err)
	scopes, err := catalog.QueryScopes(InstallInspect, KindInstall, "org_one", []*CompiledGrant{read, readB})
	require.NoError(t, err)
	assert.Equal(t, []BindingScope{{KindInstall, "install_one"}, {KindInstall, "install_two"}}, scopes)
}

func TestRelatedWorkloadTargets(t *testing.T) {
	catalog, err := DefaultCatalog()
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		scope     BindingScope
		operation OperationID
		kind      ResourceKind
		job       Scope
		runner    Scope
		want      MatchReason
	}{
		"job reads linked stream":            {BindingScope{KindRunnerJob, "job_one"}, LogStreamRead, KindLogStream, Scope{KindRunnerJob, "org_one", "job_one"}, Scope{}, ReasonMatched},
		"job cannot read sibling stream":     {BindingScope{KindRunnerJob, "job_two"}, LogStreamRead, KindLogStream, Scope{KindRunnerJob, "org_one", "job_one"}, Scope{}, ReasonNoGrant},
		"runner claims assigned job":         {BindingScope{KindRunner, "runner_one"}, RunnerJobClaim, KindRunnerJob, Scope{}, Scope{KindRunner, "org_one", "runner_one"}, ReasonMatched},
		"runner cannot claim reassigned job": {BindingScope{KindRunner, "runner_two"}, RunnerJobClaim, KindRunnerJob, Scope{}, Scope{KindRunner, "org_one", "runner_one"}, ReasonNoGrant},
		"runner appends owned stream":        {BindingScope{KindRunner, "runner_one"}, LogStreamAppend, KindLogStream, Scope{}, Scope{KindRunner, "org_one", "runner_one"}, ReasonMatched},
		"missing relationship":               {BindingScope{KindRunner, "runner_one"}, LogStreamAppend, KindLogStream, Scope{}, Scope{}, ReasonNoGrant},
		"foreign relationship":               {BindingScope{KindRunner, "runner_one"}, RunnerJobClaim, KindRunnerJob, Scope{}, Scope{KindRunner, "org_two", "runner_one"}, ReasonInvalidTarget},
		"wildcard relationship":              {BindingScope{KindRunnerJob, "*"}, LogStreamRead, KindLogStream, Scope{KindRunnerJob, "org_one", "*"}, Scope{}, ReasonInvalidTarget},
	} {
		t.Run(name, func(t *testing.T) {
			grant, err := catalog.Compile("org_one", tc.scope, tc.operation.Ref())
			require.NoError(t, err)
			target := Target{ResolvedTarget: ResolvedTarget{Scope: Scope{tc.kind, "org_one", "target_one"}}}
			if tc.job.ID != "" {
				target.RelatedJobs = []Scope{tc.job}
			}
			if tc.runner.ID != "" {
				target.RelatedRunners = []Scope{tc.runner}
			}
			assert.Equal(t, tc.want, catalog.Match(Check{Operation: tc.operation, Target: target, Grants: []*CompiledGrant{grant}}).Reason)
		})
	}
}
