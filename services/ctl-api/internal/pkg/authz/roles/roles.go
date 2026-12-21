package roles

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

type Key string

const (
	OrgAdmin           Key = "org_admin"
	OrgEditor          Key = "org_editor"
	OrgReader          Key = "org_reader"
	AppReader          Key = "app_reader"
	AppEditor          Key = "app_editor"
	AppAdmin           Key = "app_admin"
	MarketplaceSignup  Key = "marketplace_signup"
	InstallReader      Key = "install_reader"
	InstallEditor      Key = "install_editor"
	InstallAdmin       Key = "install_admin"
	Runner             Key = "runner"
	RunnerInstall      Key = "runner_install"
	RunnerJob          Key = "runner_job"
	JobRunner          Key = "job_runner"
	JobInstall         Key = "job_install"
	Stack              Key = "stack"
	TelemetryCollector Key = "telemetry_collector"
	PhoneHome          Key = "phone_home"
	LogStream          Key = "log_stream"
)

type Role struct {
	Key          Key
	Title        string
	Description  string
	Permissions  []permissions.PermissionRef
	Scopes       []permissions.ResourceKind
	WorkloadOnly bool
}

// builtins supplies the templates used to seed each org's standard role definitions.
// Existing definitions keep their stored references and scope contract;
// bundle references still expand through the current code-owned catalog.
var builtins = map[Key]Role{
	OrgAdmin: {
		Key: OrgAdmin, Title: "Org Admin", Description: "Manage the org and its resources without workload execution protocol authority.",
		Permissions: []permissions.PermissionRef{permissions.OrgRead.Ref(), permissions.OrgWrite.Ref(), permissions.OrgAccessRead.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindOrg},
	},
	OrgReader: {
		Key: OrgReader, Title: "Org Reader", Description: "Read the org and its resources, with the existing Slack connection capability.",
		Permissions: []permissions.PermissionRef{permissions.OrgRead.Ref(), permissions.OrgReaderCompatibility.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindOrg},
	},
	OrgEditor: {
		Key: OrgEditor, Title: "Org Editor", Description: "Create and operate apps and installs across the org, including runner control and the full trigger lifecycle with ingress credentials. Cannot delete apps, delete or forget install records, use break-glass operations, administer cloud/VCS/image repositories or Nuon credentials, change org settings or manage access.",
		Permissions: []permissions.PermissionRef{permissions.OrgEdit.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindOrg},
	},
	AppEditor: {
		Key: AppEditor, Title: "App Editor", Description: "Manage the scoped apps' configuration, branches, builds and automation, and create and operate their installs, including future apps and installs within the scope. Cannot create or delete apps, delete or forget installs, or manage access.",
		Permissions: []permissions.PermissionRef{permissions.AppEditor.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp},
	},
	AppAdmin: {
		Key: AppAdmin, Title: "App Admin", Description: "Manage the scoped apps and their installs, including deleting or forgetting installs. Cannot create or delete apps or manage access.",
		Permissions: []permissions.PermissionRef{permissions.AppAdmin.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp},
	},
	MarketplaceSignup: {
		Key: MarketplaceSignup, Title: "Marketplace Signup", Description: "Enroll and launch AWS Marketplace buyers' installs for the scoped apps. Cannot read or change apps or installs.",
		Permissions: []permissions.PermissionRef{permissions.AppMarketplaceSignup.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp},
	},
	AppReader: {
		Key: AppReader, Title: "App Reader", Description: "Read apps and their supported owned resources.",
		Permissions: []permissions.PermissionRef{permissions.AppRead.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp},
	},
	InstallReader: {
		Key: InstallReader, Title: "Install Reader", Description: "Read installs and their owned resources, including stack input values, Helm releases and runner health/configuration.",
		Permissions: []permissions.PermissionRef{permissions.InstallRead.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp, permissions.KindInstall},
	},
	InstallEditor: {
		Key: InstallEditor, Title: "Install Editor", Description: "Configure installs, execute configured operations, control workflows and runners, including operational teardown.",
		Permissions: []permissions.PermissionRef{permissions.InstallEditor.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp, permissions.KindInstall},
	},
	InstallAdmin: {
		Key: InstallAdmin, Title: "Install Admin", Description: "Edit installs and administer their control-plane records, including deletion and forgetting resources.",
		Permissions: []permissions.PermissionRef{permissions.InstallAdmin.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindOrg, permissions.KindApp, permissions.KindInstall},
	},
	Runner: {
		Key: Runner, Title: "Runner", Description: "Operate one runner and claim its assigned jobs; append its process and job logs.",
		Permissions: []permissions.PermissionRef{permissions.RunnerProtocol.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindRunner}, WorkloadOnly: true,
	},
	RunnerInstall: {
		Key: RunnerInstall, Title: "Runner install", Description: "Access the owning install's state backends and issue its telemetry credentials.",
		Permissions: []permissions.PermissionRef{permissions.RunnerInstallProtocol.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindInstall}, WorkloadOnly: true,
	},
	RunnerJob: {
		Key: RunnerJob, Title: "Runner job", Description: "Inspect and report execution of one job.",
		Permissions: []permissions.PermissionRef{permissions.RunnerJobProtocol.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindRunnerJob}, WorkloadOnly: true,
	},
	JobRunner: {
		Key: JobRunner, Title: "Job runner", Description: "Read one runner's settings and simulation templates for job execution.",
		Permissions: []permissions.PermissionRef{permissions.JobRunnerProtocol.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindRunner}, WorkloadOnly: true,
	},
	JobInstall: {
		Key: JobInstall, Title: "Job install", Description: "Read execution configuration and report action and state changes for the job's install.",
		Permissions: []permissions.PermissionRef{permissions.JobInstallProtocol.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindInstall}, WorkloadOnly: true,
	},
	Stack: {
		Key: Stack, Title: "Stack", Description: "Read and report the owning install's stack configuration and state.",
		Permissions: []permissions.PermissionRef{permissions.StackProtocol.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindInstall}, WorkloadOnly: true,
	},
	TelemetryCollector: {
		Key: TelemetryCollector, Title: "Telemetry collector", Description: "Read telemetry settings and issue the owning install's relay credentials.",
		Permissions: []permissions.PermissionRef{permissions.CollectorProtocol.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindInstall}, WorkloadOnly: true,
	},
	PhoneHome: {
		Key: PhoneHome, Title: "Phone home", Description: "Report the owned stack version's events.",
		Permissions: []permissions.PermissionRef{permissions.PhoneHomeProtocol.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindPhoneHome}, WorkloadOnly: true,
	},
	LogStream: {
		Key: LogStream, Title: "Log stream", Description: "Append records to one log stream.",
		Permissions: []permissions.PermissionRef{permissions.LogWriterProtocol.Ref()},
		Scopes:      []permissions.ResourceKind{permissions.KindLogStream}, WorkloadOnly: true,
	},
}

func Lookup(key Key) (Role, error) {
	role, ok := builtins[key]
	if !ok {
		return Role{}, fmt.Errorf("unknown built-in role %q", key)
	}
	role.Permissions = slices.Clone(role.Permissions)
	role.Scopes = slices.Clone(role.Scopes)
	return role, nil
}

func ParseSelfSignupKey(raw string) (Key, error) {
	key := Key(strings.ToLower(strings.TrimSpace(raw)))
	if key != OrgReader && key != OrgEditor {
		return "", fmt.Errorf("role %q is not allowed for self-signup", key)
	}
	return key, nil
}

func Definitions() []Role {
	result := make([]Role, 0, len(builtins))
	for key := range builtins {
		role, _ := Lookup(key)
		result = append(result, role)
	}
	slices.SortFunc(result, func(a, b Role) int { return cmp.Compare(a.Key, b.Key) })
	return result
}

func Compile(catalog *permissions.Catalog, key Key, orgID string, scope permissions.BindingScope) (*permissions.CompiledGrant, error) {
	role, err := Lookup(key)
	if err != nil {
		return nil, err
	}
	return role.Compile(catalog, orgID, scope)
}

// Validate ensures that the entire role can be assigned at each advertised scope.
func (role Role) Validate(catalog *permissions.Catalog) error {
	if len(role.Scopes) == 0 || len(role.Permissions) == 0 {
		return fmt.Errorf("role requires supported scopes and permissions")
	}
	for _, kind := range role.Scopes {
		if err := catalog.ValidateReferences(kind, role.Permissions...); err != nil {
			return fmt.Errorf("invalid role %q: %w", role.Key, err)
		}
	}
	return nil
}

func (role Role) Compile(catalog *permissions.Catalog, orgID string, scope permissions.BindingScope) (*permissions.CompiledGrant, error) {
	if err := role.Validate(catalog); err != nil {
		return nil, err
	}
	if !slices.Contains(role.Scopes, scope.Kind) {
		return nil, fmt.Errorf("role %s cannot be bound at %s scope", role.Key, scope.Kind)
	}
	if role.WorkloadOnly && scope.ID == "*" {
		return nil, fmt.Errorf("workload role %s requires one explicit resource", role.Key)
	}
	return catalog.Compile(orgID, scope, role.Permissions...)
}
