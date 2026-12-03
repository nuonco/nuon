package lookup

import (
	"context"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func Workflow(ctx context.Context, db *gorm.DB, orgID, workflowID string) (*app.Workflow, error) {
	if workflow, ok := cctx.ResolvedWorkflowFromContext(ctx, orgID, workflowID); ok {
		return workflow, nil
	}

	var workflow app.Workflow
	if err := db.WithContext(ctx).
		Where(&app.Workflow{ID: workflowID, OrgID: orgID}, "ID", "OrgID").
		First(&workflow).Error; err != nil {
		return nil, err
	}
	return &workflow, nil
}

// WorkflowResources projects live owner ancestry for workflow visibility.
// Ownerless historical rows remain org-scoped so org operators can inspect or
// cancel them; resuming execution additionally requires a verified live owner.
func WorkflowResources(ctx context.Context, db *gorm.DB, orgID string) (*authz.Resources, error) {
	return authz.NewResources(workflowAncestry(ctx, db, orgID), permissions.KindWorkflow, orgID)
}

func WorkflowTarget(ctx context.Context, db *gorm.DB, orgID, workflowID string) (permissions.Target, error) {
	var row struct {
		ID        string
		OrgID     string
		AppID     string
		InstallID string
	}
	err := workflowAncestry(ctx, db, orgID).Where("w.id = ?", workflowID).Take(&row).Error
	return permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
		Scope: permissions.Scope{Kind: permissions.KindWorkflow, OrgID: row.OrgID, ID: row.ID},
		AppID: row.AppID, InstallID: row.InstallID,
	}}, err
}

func workflowAncestry(ctx context.Context, db *gorm.DB, orgID string) *gorm.DB {
	return db.WithContext(ctx).Table("install_workflows AS w").
		Select(`w.id, w.org_id, a.id AS app_id,
			CASE WHEN a.id IS NOT NULL THEN i.id END AS install_id,
			NULL::text AS runner_job_id, NULL::text AS runner_id`).
		Joins("LEFT JOIN installs i ON w.owner_type = 'installs' AND i.id = w.owner_id AND i.org_id = w.org_id AND i.deleted_at = 0").
		Joins("LEFT JOIN app_branches b ON w.owner_type = 'app_branches' AND b.id = w.owner_id AND b.org_id = w.org_id AND b.deleted_at = 0").
		Joins("LEFT JOIN app_branch_configs c ON w.owner_type = 'app_branch_configs' AND c.id = w.owner_id AND c.org_id = w.org_id AND c.deleted_at = 0").
		Joins("LEFT JOIN app_branches cb ON cb.id = c.app_branch_id AND cb.org_id = w.org_id AND cb.deleted_at = 0").
		Joins(`LEFT JOIN apps a ON a.org_id = w.org_id AND a.deleted_at = 0 AND a.id = CASE w.owner_type
			WHEN 'installs' THEN i.app_id WHEN 'apps' THEN w.owner_id
			WHEN 'app_branches' THEN b.app_id WHEN 'app_branch_configs' THEN cb.app_id END`).
		Where("w.org_id = ? AND w.deleted_at = 0", orgID)
}
