package roles

import (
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
			[]permissions.OperationID{permissions.InstallExecute, permissions.InstallConfigure, permissions.InstallAdminister, permissions.RunnerControl, permissions.RunnerInspect, permissions.RunnerJobInspect, permissions.LogStreamRead, permissions.InstallRunnerBootstrap, permissions.InstallCollectorManage, permissions.TelemetryTokenCreate, permissions.TerraformStateWrite, permissions.HelmReleaseWrite}, protocol},
		"org reader retains Slack": {OrgReader, []permissions.ResourceKind{permissions.KindOrg}, false,
			[]permissions.OperationID{permissions.OrgInspect, permissions.AppInspect, permissions.InstallInspect, permissions.SlackConnect}, []permissions.OperationID{permissions.ServiceAccountsRead, permissions.InstallExecute}},
		"app reader": {AppReader, []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp}, false,
			[]permissions.OperationID{permissions.AppInspect, permissions.InstallInspect, permissions.LogStreamRead, permissions.OrgInspect, permissions.OrgFeaturesRead}, []permissions.OperationID{permissions.OrgMembersRead, permissions.InstallExecute}},
		"install reader": {InstallReader, []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp, permissions.KindInstall}, false,
			[]permissions.OperationID{permissions.InstallInspect, permissions.LogStreamRead, permissions.RunnerJobInspect, permissions.TelemetrySettingsRead, permissions.OrgInspect, permissions.OrgFeaturesRead}, []permissions.OperationID{permissions.AppInspect, permissions.OrgMembersRead, permissions.InstallExecute, permissions.InstallConfigure, permissions.InstallAdminister}},
		"install editor": {InstallEditor, []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp, permissions.KindInstall}, false,
			[]permissions.OperationID{permissions.InstallInspect, permissions.InstallConfigure, permissions.InstallExecute}, []permissions.OperationID{permissions.InstallAdminister, permissions.AppConfigWrite, permissions.ActionConfigCreate, permissions.RunbookConfigCreate, permissions.ActionAdhocExecute, permissions.NotebookExecute, permissions.InstallRunnerBootstrap}},
		"install admin": {InstallAdmin, []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp, permissions.KindInstall}, false,
			[]permissions.OperationID{permissions.InstallInspect, permissions.InstallConfigure, permissions.InstallExecute, permissions.InstallAdminister}, []permissions.OperationID{permissions.AppConfigWrite, permissions.ActionConfigCreate, permissions.RunbookConfigCreate, permissions.ActionAdhocExecute, permissions.NotebookExecute, permissions.InstallRunnerBootstrap}},
		"runner": {Runner, []permissions.ResourceKind{permissions.KindRunner}, true,
			[]permissions.OperationID{permissions.RunnerQueueRead, permissions.RunnerJobClaim, permissions.RunnerHealthReport, permissions.LogStreamAppend}, []permissions.OperationID{permissions.InstallExecute, permissions.RunnerJobReport}},
		"runner install": {RunnerInstall, []permissions.ResourceKind{permissions.KindInstall}, true,
			[]permissions.OperationID{permissions.TerraformStateWrite, permissions.HelmReleaseWrite, permissions.TelemetryTokenCreate}, []permissions.OperationID{permissions.InstallExecute, permissions.RunnerJobClaim}},
		"job": {RunnerJob, []permissions.ResourceKind{permissions.KindRunnerJob}, true,
			[]permissions.OperationID{permissions.RunnerJobInspect, permissions.RunnerJobReport}, []permissions.OperationID{permissions.RunnerJobClaim}},
		"job runner": {JobRunner, []permissions.ResourceKind{permissions.KindRunner}, true,
			[]permissions.OperationID{permissions.RunnerInspect, permissions.RunnerSandboxConfigRead}, []permissions.OperationID{permissions.RunnerQueueRead, permissions.RunnerJobClaim}},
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
				ID: permissions.InstallInspect, Title: "Inspect", Description: "Inspect install",
				Scopes: []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp, permissions.KindInstall}, Targets: []permissions.ResourceKind{permissions.KindInstall},
			}}, []permissions.BundleDefinition{{ID: permissions.InstallRead, Title: "Read", Description: "Read install", Scopes: tc.scopes, Members: []permissions.PermissionRef{permissions.InstallInspect.Ref()}}})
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
		"unknown role":     {"missing", permissions.BindingScope{Kind: permissions.KindOrg, ID: "org_one"}},
		"admin at install": {OrgAdmin, permissions.BindingScope{Kind: permissions.KindInstall, ID: "install_one"}},
		"reader at stream": {InstallReader, permissions.BindingScope{Kind: permissions.KindLogStream, ID: "stream_one"}},
		"runner at org":    {Runner, permissions.BindingScope{Kind: permissions.KindOrg, ID: "org_one"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Compile(catalog, tc.key, "org_one", tc.scope)
			require.Error(t, err)
		})
	}
}
