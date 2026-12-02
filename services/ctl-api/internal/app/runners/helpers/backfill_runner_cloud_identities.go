package helpers

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins"
)

type RunnerCloudIdentityBackfill struct {
	Installs    int      `json:"installs"`
	Bound       int      `json:"bound"`
	Skipped     []string `json:"skipped"`
	WithoutRole []string `json:"without_role"`
}

func (h *Helpers) BackfillOrgRunnerCloudIdentities(ctx context.Context, orgID string) (*RunnerCloudIdentityBackfill, error) {
	var installs []app.Install
	if err := h.db.WithContext(ctx).
		Preload("AWSAccount").
		Preload("InstallStack.InstallStackOutputs").
		Where(app.Install{OrgID: orgID}).
		Find(&installs).Error; err != nil {
		return nil, fmt.Errorf("unable to get installs: %w", err)
	}

	res := &RunnerCloudIdentityBackfill{Skipped: []string{}, WithoutRole: []string{}}
	installOwnerType := plugins.TableName(h.db, app.Install{})
	for i := range installs {
		install := &installs[i]
		if install.AWSAccount == nil {
			continue
		}
		res.Installs++

		var runners []app.Runner
		if err := h.db.WithContext(ctx).
			Joins("JOIN runner_groups ON runner_groups.id = runners.runner_group_id AND runner_groups.deleted_at = 0").
			Where("runner_groups.owner_id = ? AND runner_groups.owner_type = ?", install.ID, installOwnerType).
			Find(&runners).Error; err != nil {
			return res, fmt.Errorf("unable to get runners for install %s: %w", install.ID, err)
		}

		for _, runner := range runners {
			identity, err := h.EnsureInstallRunnerCloudIdentity(ctx, install, runner.ID)
			if err != nil {
				return res, fmt.Errorf("unable to ensure runner cloud identity for install %s: %w", install.ID, err)
			}
			if identity == nil {
				res.Skipped = append(res.Skipped, install.ID)
				continue
			}
			res.Bound++

			if install.InstallStack == nil || install.InstallStack.InstallStackOutputs.AWSStackOutputs == nil {
				res.WithoutRole = append(res.WithoutRole, install.ID)
				continue
			}
			update, err := h.SetRunnerCloudIdentityRole(ctx, runner.ID, install.InstallStack.InstallStackOutputs.AWSStackOutputs.RunnerIAMRoleARN)
			if err != nil {
				return res, fmt.Errorf("unable to set runner role for install %s: %w", install.ID, err)
			}
			if !update.Accepted {
				res.WithoutRole = append(res.WithoutRole, install.ID)
			}
		}
	}

	return res, nil
}
