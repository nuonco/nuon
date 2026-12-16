package syncstatus

import (
	"context"
	"maps"
	"slices"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func InstallTrackingRuns(db *gorm.DB, orgID, branchID string) *gorm.DB {
	return db.Model(&app.AppBranchRun{}).
		Where(app.AppBranchRun{OrgID: orgID, AppBranchID: branchID}).
		Where("app_branch_runs.no_config_changes = ?", false).
		Where("app_branch_runs.plan_only = ?", false).
		Where("app_branch_runs.run_type IS DISTINCT FROM ?", app.AppBranchRunTypeGitPreview).
		Where("NOT EXISTS (SELECT 1 FROM app_branch_run_previews p WHERE p.app_branch_run_id = app_branch_runs.id AND p.deleted_at = 0)")
}

func (s *Helpers) populatePendingRuns(ctx context.Context, install *app.Install, out *InstallReconcile) error {
	if !install.AppBranchID.Valid || install.AppConfigID == "" {
		return nil
	}
	var resources []*InstallResourceSyncStatusResource
	consider := func(r *InstallResourceSyncStatusResource) {
		if r == nil || r.inferredConfig || r.Category != InstallResourceSyncStatusCategoryChangesNotApplied ||
			r.AppliedConfigID == "" || r.AppliedConfigID == install.AppConfigID || !slices.Contains(r.DriftCauses, "template-change") {
			return
		}
		if r.Stack != nil && r.Stack.AppliedVersionSource == InstallResourceSyncStatusStackVersionSourceInferred {
			return
		}
		resources = append(resources, r)
	}
	consider(out.Stack)
	for i := range out.Resources {
		consider(&out.Resources[i].InstallResourceSyncStatusResource)
	}
	if len(resources) == 0 {
		return nil
	}

	var updates []app.InstallAppConfigVersion
	err := s.db.WithContext(ctx).
		Select("new_app_config_id", "app_branch_run_id", "resource_changes").
		Where(app.InstallAppConfigVersion{OrgID: install.OrgID, InstallID: install.ID}).
		Where("resource_changes IS NOT NULL").
		Order("(resource_changes->>'advanced_at')::bigint DESC").Limit(500).Find(&updates).Error
	if err != nil {
		return err
	}
	ids := make(map[string]bool)
	pending := make(map[*InstallResourceSyncStatusResource][]string)
	for _, r := range resources {
		list := pendingRunIDs(r, install.AppConfigID, updates)
		if len(list) == 0 {
			continue
		}
		pending[r] = list
		for _, id := range list {
			ids[id] = true
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var runs []app.AppBranchRun
	err = InstallTrackingRuns(s.db.WithContext(ctx), install.OrgID, install.AppBranchID.String).
		Select("id", "created_at", "app_branch_id", "app_config_id", "workflow_id", "status", "metadata",
			"event_type", "head_sha", "base_branch", "pr_number", "vcs_connection_commit_id").
		Where(app.AppBranchRun{Status: "success"}).Where("id IN ?", slices.Collect(maps.Keys(ids))).
		Preload("VCSConnectionCommit").Find(&runs).Error
	if err != nil {
		return err
	}
	commits := make(map[string]*InstallOverviewCommit, len(runs))
	for i := range runs {
		commits[runs[i].ID] = CommitFromRun(&runs[i])
	}
	for r, list := range pending {
		var matched []*InstallOverviewCommit
		for _, id := range list {
			if commits[id] == nil {
				break
			}
			matched = append(matched, commits[id])
		}
		if n := len(matched); n == len(list) {
			r.NewerBranchRuns = &n
			r.PendingBranchRuns = matched[:min(n, 50)]
		}
	}
	return nil
}

func pendingRunIDs(r *InstallResourceSyncStatusResource, target string, updates []app.InstallAppConfigVersion) []string {
	var ids []string
	seen := make(map[string]bool)
	for _, update := range updates {
		changes := update.ResourceChanges
		if changes == nil || update.NewAppConfigID != target || update.AppBranchRunID == nil {
			return nil
		}
		changed := r.ComponentID != "" && slices.Contains(changes.Components, r.ComponentID)
		switch r.Kind {
		case InstallResourceSyncStatusResourceKindStack:
			changed = changes.Stack
		case InstallResourceSyncStatusResourceKindSandbox:
			changed = changes.Sandbox
		}
		if changed && !seen[*update.AppBranchRunID] {
			seen[*update.AppBranchRunID] = true
			ids = append(ids, *update.AppBranchRunID)
		}
		target = changes.PreviousConfigID
		if target == r.AppliedConfigID {
			return ids
		}
	}
	return nil
}
