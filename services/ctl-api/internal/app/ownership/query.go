package ownership

import (
	"context"
	"strings"

	"gorm.io/gorm"
)

// Owner projects one owner's org/app/install membership, including soft-deleted
// ancestors. Every join is tenant-qualified; missing rows produce no ancestry.
// The owner table is aliased as e so callers can additionally require a live owner.
func Owner(ctx context.Context, db *gorm.DB, orgID, ownerType string) *gorm.DB {
	base := db.WithContext(ctx).Where("e.org_id = ?", orgID)
	switch ownerType {
	case "org", "orgs":
		return db.WithContext(ctx).Table("orgs e").
			Select("e.id, e.id AS org_id, NULL::text AS app_id, NULL::text AS install_id").
			Where("e.id = ?", orgID)
	case "app", "apps":
		return base.Table("apps e").Select("e.id, e.org_id, e.id AS app_id, NULL::text AS install_id")
	case "install", "installs":
		return appOwner(base.Table("installs e"), "e.app_id").
			Select("e.id, e.org_id, a.id AS app_id, e.id AS install_id")
	case "component", "components":
		return appOwner(base.Table("components e"), "e.app_id")
	case "component_builds":
		return appOwner(base.Table("component_builds e").
			Joins("JOIN component_config_connections cc ON cc.id = e.component_config_connection_id AND cc.org_id = e.org_id").
			Joins("JOIN components c ON c.id = cc.component_id AND c.org_id = cc.org_id"), "c.app_id")
	case "app_sandbox_builds", "app_branches":
		return appOwner(base.Table(ownerType+" e"), "e.app_id")
	case "app_branch_configs", "app_branch_runs":
		return appOwner(base.Table(ownerType+" e").
			Joins("JOIN app_branches b ON b.id = e.app_branch_id AND b.org_id = e.org_id"), "b.app_id")
	case "install_components", "install_sandboxes", "install_sandbox_runs", "install_action_workflows", "install_action_workflow_runs", "notebooks":
		return installOwner(base.Table(ownerType+" e"), "e.install_id")
	case "install_deploys":
		return installOwner(base.Table("install_deploys e").
			Joins("JOIN install_components c ON c.id = e.install_component_id AND c.org_id = e.org_id"), "c.install_id")
	case "install_workflows":
		return workflowOwners(base.Table("install_workflows e"))
	case "install_workflow_steps":
		return base.Table("install_workflow_steps e").
			Select("e.id, e.org_id, w.app_id, w.install_id").
			Joins("JOIN (?) w ON w.id = e.install_workflow_id AND w.org_id = e.org_id", Owner(ctx, db, orgID, "install_workflows"))
	case "runners", "runner_operations":
		// Management streams store a runner ID under runner_operations.
		return runnerOwners(base.Table("runners e"))
	case "runner_processes":
		return base.Table("runner_processes e").
			Select("e.id, e.org_id, r.app_id, r.install_id").
			Joins("JOIN (?) r ON r.id = e.runner_id AND r.org_id = e.org_id", Owner(ctx, db, orgID, "runners"))
	default:
		return db.WithContext(ctx).Raw("SELECT NULL::text AS id, NULL::text AS org_id, NULL::text AS app_id, NULL::text AS install_id WHERE FALSE")
	}
}

func appOwner(query *gorm.DB, appID string) *gorm.DB {
	return query.Select("e.id, e.org_id, a.id AS app_id, NULL::text AS install_id").
		Joins("JOIN apps a ON a.id = " + appID + " AND a.org_id = e.org_id")
}

func installOwner(query *gorm.DB, installID string) *gorm.DB {
	return appOwner(query.Joins("JOIN installs i ON i.id = "+installID+" AND i.org_id = e.org_id"), "i.app_id").
		Select("e.id, e.org_id, a.id AS app_id, i.id AS install_id")
}

func workflowOwners(query *gorm.DB) *gorm.DB {
	return query.Select("e.id, e.org_id, a.id AS app_id, i.id AS install_id").
		Joins("LEFT JOIN installs i ON e.owner_type IN ('install', 'installs') AND i.id = e.owner_id AND i.org_id = e.org_id").
		Joins("LEFT JOIN app_branches b ON e.owner_type = 'app_branches' AND b.id = e.owner_id AND b.org_id = e.org_id").
		Joins("LEFT JOIN app_branch_configs c ON e.owner_type = 'app_branch_configs' AND c.id = e.owner_id AND c.org_id = e.org_id").
		Joins("LEFT JOIN app_branches cb ON cb.id = c.app_branch_id AND cb.org_id = c.org_id").
		Joins(`JOIN apps a ON a.org_id = e.org_id AND a.id = CASE e.owner_type
			WHEN 'install' THEN i.app_id WHEN 'installs' THEN i.app_id
			WHEN 'app' THEN e.owner_id WHEN 'apps' THEN e.owner_id
			WHEN 'app_branches' THEN b.app_id WHEN 'app_branch_configs' THEN cb.app_id END`)
}

func runnerOwners(query *gorm.DB) *gorm.DB {
	return query.Select("e.id, e.org_id, a.id AS app_id, i.id AS install_id").
		Joins("JOIN runner_groups g ON g.id = e.runner_group_id AND g.org_id = e.org_id").
		Joins("LEFT JOIN installs i ON g.type = 'install' AND g.owner_type = 'installs' AND i.id = g.owner_id AND i.org_id = g.org_id").
		Joins("LEFT JOIN apps a ON a.id = i.app_id AND a.org_id = i.org_id").
		Joins("LEFT JOIN orgs o ON g.type = 'org' AND g.owner_type = 'orgs' AND o.id = g.owner_id AND o.id = g.org_id").
		Where("a.id IS NOT NULL OR o.id IS NOT NULL")
}

// ownerAncestry is a lateral subquery over the outer row "owned". Only the branch
// for its owner type runs, as primary-key lookups. The aggregate returns exactly
// one row, NULL when the owner is unresolved, so Postgres can drop the join when
// a query does not read app_id or install_id.
func ownerAncestry(ctx context.Context, db *gorm.DB, orgID string, types []string) *gorm.DB {
	parts := make([]string, 0, len(types))
	args := make([]any, 0, 2*len(types))
	for _, typ := range types {
		parts = append(parts, "SELECT ancestry.app_id, ancestry.install_id FROM (?) ancestry WHERE owned.owner_type = ? AND ancestry.id = owned.owner_id")
		args = append(args, Owner(ctx, db, orgID, typ), typ)
	}
	return db.WithContext(ctx).Raw("SELECT max(app_id) AS app_id, max(install_id) AS install_id FROM ("+
		strings.Join(parts, " UNION ALL ")+") candidates", args...)
}
