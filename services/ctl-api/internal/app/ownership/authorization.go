package ownership

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins"
)

func recordOwnerTypes(model any) ([]string, string) {
	columns := "owned.id, owned.org_id, o.app_id, o.install_id"
	switch model.(type) {
	case *app.HelmChart:
		return []string{"install_components"}, columns
	case *app.PolicyReport:
		return []string{"install_deploys", "install_sandbox_runs", "component_builds"}, columns
	case *app.Queue:
		return []string{"apps", "components", "app_branches", "installs", "notebooks", "runners", "runner_processes"}, columns
	case *app.RunnerJob:
		return []string{"component_builds", "app_sandbox_builds", "install_deploys", "install_sandbox_runs",
			"install_action_workflow_runs", "install_workflow_steps", "runners"}, columns + ", owned.runner_id"
	case *app.LogStream:
		return []string{"component_builds", "app_sandbox_builds", "app_branch_runs", "install_deploys",
			"install_sandbox_runs", "install_action_workflow_runs", "install_workflow_steps",
			"runner_operations", "runners", "runner_processes"}, columns + ", owned.owner_id, owned.owner_type"
	case *app.TerraformWorkspace:
		return []string{"org", "orgs", "app", "apps", "install", "installs", "component", "components",
			"component_builds", "app_sandbox_builds", "app_branches", "app_branch_configs", "app_branch_runs",
			"install_components", "install_deploys", "install_sandboxes", "install_sandbox_runs",
			"install_action_workflows", "install_action_workflow_runs", "notebooks", "install_workflows",
			"install_workflow_steps", "runners", "runner_operations", "runner_processes"}, columns
	default:
		panic("unsupported authorization resource")
	}
}

// Records projects live resources with tenant-verified ancestry, including
// soft-deleted owners. Each family composes the ownership paths its producers use;
// unresolved owners retain org membership only. Point and list checks share this query.
func Records(ctx context.Context, db *gorm.DB, orgID string, model any) *gorm.DB {
	types, columns := recordOwnerTypes(model)
	return db.WithContext(ctx).Table(plugins.TableName(db, model)+" AS owned").
		Select(columns).
		Joins("LEFT JOIN LATERAL (?) o ON true", ownerAncestry(ctx, db, orgID, types)).
		Where("owned.org_id = ? AND owned.deleted_at = 0", orgID)
}

func OwnerTarget(ctx context.Context, db *gorm.DB, model any, kind permissions.ResourceKind, orgID, id, ownerType, ownerID string) (permissions.Target, error) {
	types, _ := recordOwnerTypes(model)
	target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
		Scope: permissions.Scope{Kind: kind, OrgID: orgID, ID: id},
	}}
	if ownerID == "" || !slices.Contains(types, ownerType) {
		return target, nil
	}
	var row struct {
		AppID     sql.NullString
		InstallID sql.NullString
	}
	err := db.WithContext(ctx).
		Table("(?) AS ancestry", Owner(ctx, db, orgID, ownerType)).
		Select("ancestry.app_id, ancestry.install_id").
		Where("ancestry.id = ?", ownerID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return target, nil
	}
	if err != nil {
		return permissions.Target{}, err
	}
	target.AppID = row.AppID.String
	target.InstallID = row.InstallID.String
	return target, nil
}

// Target reads the same ancestry projection used by collection selection.
func Target(query *gorm.DB, kind permissions.ResourceKind, id string) (permissions.Target, error) {
	var row struct {
		ID, OrgID, AppID, InstallID string
	}
	err := query.Session(&gorm.Session{NewDB: true}).Table("(?) AS targets", query).
		Where("targets.id = ?", id).Take(&row).Error
	if err != nil {
		return permissions.Target{}, err
	}
	return permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
		Scope: permissions.Scope{Kind: kind, OrgID: row.OrgID, ID: row.ID},
		AppID: row.AppID, InstallID: row.InstallID,
	}}, nil
}

// ExecutionConfigTarget lets an install workload read its app's execution
// configuration. The install relationship comes from the authenticated runner,
// and must agree with the configuration's persisted app owner.
func ExecutionConfigTarget(ctx context.Context, db *gorm.DB, orgID, appID, id string, runner *app.Runner) (permissions.Target, error) {
	var parent app.App
	if err := db.WithContext(ctx).Select("id").Where(app.App{ID: appID, OrgID: orgID}, "ID", "OrgID").Take(&parent).Error; err != nil {
		return permissions.Target{}, err
	}
	target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
		Scope: permissions.Scope{Kind: permissions.KindOperation, OrgID: orgID, ID: id}, AppID: parent.ID,
	}}
	if runner != nil && runner.RunnerGroup.Type == app.RunnerGroupTypeInstall {
		var install app.Install
		if err := db.WithContext(ctx).Select("id").Where(app.Install{
			ID: runner.RunnerGroup.OwnerID, OrgID: orgID, AppID: parent.ID,
		}, "ID", "OrgID", "AppID").Take(&install).Error; err != nil {
			return permissions.Target{}, err
		}
		target.InstallID = install.ID
	}
	return target, nil
}
