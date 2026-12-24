package roles

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

func TestBuiltinRoleContracts(t *testing.T) {
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	protocol := []permissions.OperationID{
		permissions.RunnerQueueRead, permissions.RunnerJobClaim, permissions.RunnerJobPlanRead, permissions.RunnerHealthReport,
		permissions.RunnerComponentHealthReport, permissions.RunnerProcessReport, permissions.RunnerTelemetryWrite,
		permissions.RunnerTelemetryTokenCreate, permissions.RunnerJobReport, permissions.ActionRunReport,
		permissions.StackReport, permissions.StackVersionReport, permissions.LogStreamAppend,
	}
	for name, tc := range map[string]struct {
		key      Key
		scopes   []permissions.ResourceKind
		workload bool
		contains []permissions.OperationID
		excludes []permissions.OperationID
	}{
		"admin manages execution": {OrgAdmin, []permissions.ResourceKind{permissions.KindOrg}, false,
			[]permissions.OperationID{permissions.InstallExecute, permissions.InstallConfigure, permissions.InstallAdminister, permissions.RunnerControl, permissions.RunnerRead, permissions.RunnerJobReadOp, permissions.LogStreamRead, permissions.InstallRunnerBootstrap, permissions.InstallCollectorManage, permissions.TelemetryTokenCreate, permissions.TerraformStateWrite, permissions.HelmReleaseWrite}, protocol},
		"org reader retains Slack": {OrgReader, []permissions.ResourceKind{permissions.KindOrg}, false,
			[]permissions.OperationID{permissions.OrgReadOp, permissions.AppReadOp, permissions.InstallReadOp, permissions.SlackConnectionStart}, []permissions.OperationID{permissions.ServiceAccountRead, permissions.InstallExecute}},
		"app reader": {AppReader, []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp}, false,
			[]permissions.OperationID{permissions.AppReadOp, permissions.InstallReadOp, permissions.LogStreamRead, permissions.OrgReadOp, permissions.OrgFeaturesRead}, []permissions.OperationID{permissions.MemberRead, permissions.InstallExecute}},
		"install reader": {InstallReader, []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp, permissions.KindInstall}, false,
			[]permissions.OperationID{permissions.InstallReadOp, permissions.LogStreamRead, permissions.RunnerJobReadOp, permissions.TelemetrySettingsRead, permissions.OrgReadOp, permissions.OrgFeaturesRead, permissions.StackConfigRead, permissions.RunnerComponentHealthRead, permissions.RunnerSandboxConfigRead, permissions.HelmReleaseRead}, []permissions.OperationID{permissions.AppReadOp, permissions.AppConfigRead, permissions.ActionRead, permissions.RunbookRead, permissions.ExecutionConfigRead, permissions.MemberRead, permissions.InstallExecute, permissions.InstallConfigure, permissions.InstallAdminister, permissions.HelmReleaseWrite, permissions.HelmReleaseDelete, permissions.TerraformStateWrite, permissions.TelemetryTokenCreate}},
		"org editor": {OrgEditor, []permissions.ResourceKind{permissions.KindOrg}, false,
			[]permissions.OperationID{permissions.OrgReadOp, permissions.AppCreate, permissions.AppAutomationManage, permissions.AppConfigWrite, permissions.InstallCreate, permissions.InstallExecute, permissions.RunnerControl, permissions.ActionCreate, permissions.TriggerRead, permissions.TriggerCreate, permissions.TriggerDelete, permissions.TriggerCredentialManage, permissions.TriggerUpdate, permissions.TriggerReplay, permissions.TriggerRetry, permissions.SlackSubscriptionManage},
			[]permissions.OperationID{permissions.AppDelete, permissions.InstallAdminister, permissions.ActionAdhocExecute, permissions.NotebookExecute, permissions.InstallRunnerBootstrap, permissions.InstallCollectorManage, permissions.RunnerSettingsUpdate, permissions.RunnerTokenPrune, permissions.TerraformStateWrite, permissions.HelmReleaseWrite, permissions.ActionRunLogsDelete, permissions.OrgUpdate, permissions.OrgDelete, permissions.MemberJoin, permissions.InviteCreate, permissions.ServiceAccountCreate, permissions.ServiceAccountRead, permissions.TokenCreate, permissions.TrustPolicyCreate, permissions.TelemetryTokenCreate, permissions.CloudConnectionCreate, permissions.VCSConnectionCreate, permissions.VCSWebhookSubscribe}},
		"app editor": {AppEditor, []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp}, false,
			[]permissions.OperationID{permissions.AppReadOp, permissions.AppConfigWrite, permissions.AppAutomationManage, permissions.AppBranchWrite, permissions.AppBundleCreate, permissions.ActionConfigWrite, permissions.RunbookConfigWrite, permissions.InstallCreate, permissions.MarketplaceSignup, permissions.InstallConfigure, permissions.InstallExecute, permissions.RunnerControl},
			[]permissions.OperationID{permissions.InstallAdminister, permissions.AppDelete, permissions.AppCreate, permissions.MemberRead, permissions.ActionAdhocExecute, permissions.NotebookExecute, permissions.InstallRunnerBootstrap, permissions.RunnerSettingsUpdate, permissions.TerraformStateWrite, permissions.ActionRunLogsDelete, permissions.TriggerRead, permissions.TriggerCreate, permissions.TriggerDelete, permissions.TriggerCredentialManage, permissions.TriggerUpdate, permissions.TriggerReplay, permissions.TriggerRetry}},
		"marketplace signup": {MarketplaceSignup, []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp}, false,
			[]permissions.OperationID{permissions.MarketplaceSignup},
			[]permissions.OperationID{permissions.OrgReadOp, permissions.AppReadOp, permissions.AppConfigRead, permissions.AppConfigWrite, permissions.InstallCreate, permissions.InstallReadOp, permissions.InstallConfigure, permissions.InstallExecute, permissions.MemberRead}},
		"app admin": {AppAdmin, []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp}, false,
			[]permissions.OperationID{permissions.AppAutomationManage, permissions.InstallCreate, permissions.InstallExecute, permissions.InstallAdminister, permissions.RunnerControl},
			[]permissions.OperationID{permissions.AppDelete, permissions.AppCreate, permissions.MemberJoin, permissions.TokenCreate, permissions.ActionAdhocExecute, permissions.NotebookExecute, permissions.InstallRunnerBootstrap, permissions.InstallCollectorManage, permissions.RunnerSettingsUpdate, permissions.TerraformStateWrite, permissions.HelmReleaseWrite}},
		"install editor": {InstallEditor, []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp, permissions.KindInstall}, false,
			[]permissions.OperationID{permissions.InstallReadOp, permissions.InstallConfigure, permissions.InstallExecute, permissions.RunnerControl}, []permissions.OperationID{permissions.InstallAdminister, permissions.AppReadOp, permissions.AppConfigRead, permissions.ActionRead, permissions.RunbookRead, permissions.ExecutionConfigRead, permissions.AppConfigWrite, permissions.ActionConfigWrite, permissions.RunbookConfigWrite, permissions.ActionAdhocExecute, permissions.NotebookExecute, permissions.InstallRunnerBootstrap}},
		"install admin": {InstallAdmin, []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp, permissions.KindInstall}, false,
			[]permissions.OperationID{permissions.InstallReadOp, permissions.InstallConfigure, permissions.InstallExecute, permissions.InstallAdminister, permissions.RunnerControl}, []permissions.OperationID{permissions.RunnerSettingsUpdate, permissions.AppReadOp, permissions.AppConfigRead, permissions.ActionRead, permissions.RunbookRead, permissions.ExecutionConfigRead, permissions.AppConfigWrite, permissions.ActionConfigWrite, permissions.RunbookConfigWrite, permissions.ActionAdhocExecute, permissions.NotebookExecute, permissions.InstallRunnerBootstrap}},
		"runner": {Runner, []permissions.ResourceKind{permissions.KindRunner}, true,
			[]permissions.OperationID{permissions.RunnerQueueRead, permissions.RunnerJobClaim, permissions.RunnerHealthReport, permissions.LogStreamAppend}, []permissions.OperationID{permissions.InstallExecute, permissions.RunnerJobReport}},
		"runner install": {RunnerInstall, []permissions.ResourceKind{permissions.KindInstall}, true,
			[]permissions.OperationID{permissions.TerraformStateWrite, permissions.HelmReleaseWrite, permissions.TelemetryTokenCreate}, []permissions.OperationID{permissions.InstallExecute, permissions.RunnerJobClaim}},
		"job": {RunnerJob, []permissions.ResourceKind{permissions.KindRunnerJob}, true,
			[]permissions.OperationID{permissions.RunnerJobReadOp, permissions.RunnerJobReport}, []permissions.OperationID{permissions.RunnerRead, permissions.RunnerSandboxConfigRead, permissions.RunnerJobClaim, permissions.RunnerControl, permissions.RunnerQueueRead, permissions.RunnerHealthReport, permissions.RunnerSettingsUpdate}},
		"job runner": {JobRunner, []permissions.ResourceKind{permissions.KindRunner}, true,
			[]permissions.OperationID{permissions.RunnerRead, permissions.RunnerSandboxConfigRead}, []permissions.OperationID{permissions.RunnerJobReadOp, permissions.RunnerJobReport, permissions.RunnerJobClaim, permissions.RunnerControl, permissions.RunnerQueueRead, permissions.RunnerHealthReport, permissions.RunnerSettingsUpdate}},
		"job install": {JobInstall, []permissions.ResourceKind{permissions.KindInstall}, true,
			[]permissions.OperationID{permissions.ExecutionConfigRead, permissions.ActionRunReport, permissions.TerraformStateWrite}, []permissions.OperationID{permissions.ActionAdhocExecute, permissions.InstallExecute}},
		"stack": {Stack, []permissions.ResourceKind{permissions.KindInstall}, true,
			[]permissions.OperationID{permissions.StackConfigRead, permissions.StackReport}, []permissions.OperationID{permissions.StackVersionReport, permissions.InstallExecute}},
		"collector": {TelemetryCollector, []permissions.ResourceKind{permissions.KindInstall}, true,
			[]permissions.OperationID{permissions.TelemetrySettingsRead, permissions.TelemetryTokenCreate}, []permissions.OperationID{permissions.RunnerJobClaim}},
		"phone home": {PhoneHome, []permissions.ResourceKind{permissions.KindPhoneHome}, true,
			[]permissions.OperationID{permissions.StackVersionReport}, []permissions.OperationID{permissions.StackReport}},
		"log writer": {LogStream, []permissions.ResourceKind{permissions.KindLogStream}, true,
			[]permissions.OperationID{permissions.LogStreamAppend}, []permissions.OperationID{permissions.LogStreamRead}},
	} {
		t.Run(name, func(t *testing.T) {
			role, err := Lookup(tc.key)
			require.NoError(t, err)
			for _, ref := range role.Permissions {
				assert.Contains(t, string(ref), ":", "standard roles reference bundles")
			}
			assert.Equal(t, tc.scopes, role.Scopes)
			assert.Equal(t, tc.workload, role.WorkloadOnly)
			for _, kind := range tc.scopes {
				grant, err := Compile(catalog, tc.key, "org_one", permissions.BindingScope{Kind: kind, ID: "org_one"})
				require.NoError(t, err)
				for _, op := range tc.contains {
					assert.Contains(t, grant.Operations(), op)
				}
				for _, op := range tc.excludes {
					assert.NotContains(t, grant.Operations(), op)
				}
				if !tc.workload {
					for _, op := range protocol {
						assert.NotContains(t, grant.Operations(), op)
					}
				}
				_, err = Compile(catalog, tc.key, "org_one", permissions.BindingScope{Kind: kind, ID: "*"})
				if tc.workload {
					require.Error(t, err)
				} else {
					require.NoError(t, err)
				}
			}
			role.Permissions[0], role.Scopes[0] = "missing.operation", "unknown"
			fresh, err := Lookup(tc.key)
			require.NoError(t, err)
			assert.Equal(t, tc.scopes, fresh.Scopes)
			assert.NotContains(t, fresh.Permissions, permissions.PermissionRef("missing.operation"))
		})
	}
}

func TestInstallRoleReadScopes(t *testing.T) {
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	for _, key := range []Key{InstallReader, InstallEditor, InstallAdmin} {
		t.Run(string(key), func(t *testing.T) {
			grant, err := Compile(catalog, key, "org_one", permissions.BindingScope{Kind: permissions.KindInstall, ID: "install_one"})
			require.NoError(t, err)
			for name, tc := range map[string]struct {
				operation permissions.OperationID
				kind      permissions.ResourceKind
			}{
				"stack configuration": {permissions.StackConfigRead, permissions.KindInstall},
				"component health":    {permissions.RunnerComponentHealthRead, permissions.KindRunner},
				"sandbox templates":   {permissions.RunnerSandboxConfigRead, permissions.KindRunner},
				"Helm releases":       {permissions.HelmReleaseRead, permissions.KindOperation},
			} {
				t.Run(name, func(t *testing.T) {
					for name, scope := range map[string]struct {
						orgID     string
						installID string
						allowed   bool
					}{
						"own install":            {"org_one", "install_one", true},
						"sibling in same app":    {"org_one", "install_two", false},
						"foreign org":            {"org_two", "install_one", false},
						"app without an install": {"org_one", "", false},
					} {
						if tc.kind == permissions.KindInstall && scope.installID == "" {
							continue
						}
						t.Run(name, func(t *testing.T) {
							id := "resource_one"
							if tc.kind == permissions.KindInstall {
								id = scope.installID
							}
							target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
								Scope: permissions.Scope{Kind: tc.kind, OrgID: scope.orgID, ID: id},
								AppID: "app_one", InstallID: scope.installID,
							}}
							require.NoError(t, target.ValidateShape())
							match := catalog.Match(permissions.Check{Operation: tc.operation, Target: target, Grants: []*permissions.CompiledGrant{grant}})
							assert.Equal(t, scope.allowed, match.Matched, match.Reason)
						})
					}
				})
			}
		})
	}
}

func TestRoleRejectsNarrowerBundleBeforeExpansion(t *testing.T) {
	for name, tc := range map[string]struct {
		scopes []permissions.ResourceKind
		valid  bool
	}{
		"compatible bundle":               {[]permissions.ResourceKind{permissions.KindOrg, permissions.KindApp, permissions.KindInstall}, true},
		"narrow bundle with broad leaves": {[]permissions.ResourceKind{permissions.KindInstall}, false},
	} {
		t.Run(name, func(t *testing.T) {
			catalog, err := permissions.NewCatalog([]permissions.OperationDefinition{{
				ID: permissions.InstallReadOp, Title: "Inspect", Description: "Inspect install",
				Scopes: []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp, permissions.KindInstall}, Targets: []permissions.ResourceKind{permissions.KindInstall},
			}}, []permissions.BundleDefinition{{ID: permissions.InstallRead, Title: "Read", Description: "Read install", Scopes: tc.scopes, Members: []permissions.PermissionRef{permissions.InstallReadOp.Ref()}}})
			require.NoError(t, err)
			_, err = Compile(catalog, InstallReader, "org_one", permissions.BindingScope{Kind: permissions.KindOrg, ID: "org_one"})
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "unsupported permission")
			}
		})
	}
}

func TestRoleRejectsUnsupportedBindings(t *testing.T) {
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		key   Key
		scope permissions.BindingScope
	}{
		"unknown role":          {"missing", permissions.BindingScope{Kind: permissions.KindOrg, ID: "org_one"}},
		"admin at install":      {OrgAdmin, permissions.BindingScope{Kind: permissions.KindInstall, ID: "install_one"}},
		"org editor at app":     {OrgEditor, permissions.BindingScope{Kind: permissions.KindApp, ID: "app_one"}},
		"app editor at install": {AppEditor, permissions.BindingScope{Kind: permissions.KindInstall, ID: "install_one"}},
		"app admin at install":  {AppAdmin, permissions.BindingScope{Kind: permissions.KindInstall, ID: "install_one"}},
		"reader at stream":      {InstallReader, permissions.BindingScope{Kind: permissions.KindLogStream, ID: "stream_one"}},
		"runner at org":         {Runner, permissions.BindingScope{Kind: permissions.KindOrg, ID: "org_one"}},
		"job at runner":         {RunnerJob, permissions.BindingScope{Kind: permissions.KindRunner, ID: "runner_one"}},
		"job runner at job":     {JobRunner, permissions.BindingScope{Kind: permissions.KindRunnerJob, ID: "job_one"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Compile(catalog, tc.key, "org_one", tc.scope)
			require.Error(t, err)
		})
	}
}

func TestOrgAdminCoversEditors(t *testing.T) {
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	org := permissions.BindingScope{Kind: permissions.KindOrg, ID: "org_one"}
	admin, err := Compile(catalog, OrgAdmin, "org_one", org)
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		key   Key
		scope permissions.BindingScope
	}{
		"org editor":       {OrgEditor, org},
		"app admin":        {AppAdmin, permissions.BindingScope{Kind: permissions.KindApp, ID: "app_one"}},
		"app admin at org": {AppAdmin, org},
	} {
		t.Run(name, func(t *testing.T) {
			editor, err := Compile(catalog, tc.key, "org_one", tc.scope)
			require.NoError(t, err)
			assert.Subset(t, admin.Operations(), editor.Operations())
		})
	}
}

func TestInstallCreatorsCanSignUpMarketplaceBuyers(t *testing.T) {
	catalog, err := permissions.DefaultCatalog()
	require.NoError(t, err)
	for _, role := range Definitions() {
		operations, err := catalog.Expand(role.Permissions...)
		require.NoError(t, err)
		if !slices.Contains(operations, permissions.InstallCreate) {
			continue
		}
		require.Contains(t, operations, permissions.MarketplaceSignup, role.Key)
	}
}

func TestSelfSignupRoleAllowlist(t *testing.T) {
	var allowed []Key
	for _, role := range Definitions() {
		if key, err := ParseSelfSignupKey(string(role.Key)); err == nil {
			require.Equal(t, role.Key, key)
			allowed = append(allowed, key)
		}
	}
	require.ElementsMatch(t, []Key{OrgReader, OrgEditor}, allowed)
	_, err := ParseSelfSignupKey("unknown")
	require.Error(t, err)
}
