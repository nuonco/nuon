package helpers

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins"
)

type RunnerCloudIdentityBackfillOptions struct {
	InstallID string
	Reconcile bool
}

type RunnerCloudIdentityBackfillEntry struct {
	InstallID string `json:"install_id"`
	RunnerID  string `json:"runner_id,omitempty"`
	Reason    string `json:"reason"`
}

type RunnerCloudIdentityBackfill struct {
	Installs    int                                `json:"installs"`
	Runners     int                                `json:"runners"`
	Bound       int                                `json:"bound"`
	WithRole    int                                `json:"with_role"`
	Reconciled  int                                `json:"reconciled"`
	Skipped     []RunnerCloudIdentityBackfillEntry `json:"skipped"`
	WithoutRole []RunnerCloudIdentityBackfillEntry `json:"without_role"`
	Stale       []RunnerCloudIdentityBackfillEntry `json:"stale"`
	Failed      []RunnerCloudIdentityBackfillEntry `json:"failed"`
}

func (h *Helpers) BackfillOrgRunnerCloudIdentities(ctx context.Context, orgID string, opts RunnerCloudIdentityBackfillOptions) (*RunnerCloudIdentityBackfill, error) {
	var installs []app.Install
	if err := h.db.WithContext(ctx).
		Preload("AWSAccount").
		Preload("AzureAccount").
		Preload("GCPAccount").
		Preload("InstallStack.InstallStackOutputs").
		Where(app.Install{OrgID: orgID, ID: opts.InstallID}).
		Find(&installs).Error; err != nil {
		return nil, fmt.Errorf("unable to get installs: %w", err)
	}
	if opts.InstallID != "" && len(installs) == 0 {
		return nil, fmt.Errorf("install %s not found in org %s", opts.InstallID, orgID)
	}

	res := &RunnerCloudIdentityBackfill{
		Skipped:     []RunnerCloudIdentityBackfillEntry{},
		WithoutRole: []RunnerCloudIdentityBackfillEntry{},
		Stale:       []RunnerCloudIdentityBackfillEntry{},
		Failed:      []RunnerCloudIdentityBackfillEntry{},
	}
	for i := range installs {
		install := &installs[i]
		if install.AWSAccount == nil && (install.AzureAccount != nil || install.GCPAccount != nil) {
			if opts.InstallID != "" {
				res.Skipped = append(res.Skipped, RunnerCloudIdentityBackfillEntry{InstallID: install.ID, Reason: "install is not an aws install"})
			}
			continue
		}
		res.Installs++

		if reason := runnerCloudIdentitySkipReason(install); reason != "" {
			res.Skipped = append(res.Skipped, RunnerCloudIdentityBackfillEntry{InstallID: install.ID, Reason: reason})
			continue
		}

		runners, err := h.getInstallRunners(ctx, install.ID)
		if err != nil {
			res.Failed = append(res.Failed, RunnerCloudIdentityBackfillEntry{InstallID: install.ID, Reason: err.Error()})
			continue
		}
		if len(runners) == 0 {
			res.Skipped = append(res.Skipped, RunnerCloudIdentityBackfillEntry{InstallID: install.ID, Reason: "install has no runners"})
			continue
		}

		for _, runner := range runners {
			res.Runners++
			if err := h.backfillRunnerCloudIdentity(ctx, install, runner.ID, opts, res); err != nil {
				res.Failed = append(res.Failed, RunnerCloudIdentityBackfillEntry{InstallID: install.ID, RunnerID: runner.ID, Reason: err.Error()})
			}
		}
	}

	return res, nil
}

func runnerCloudIdentitySkipReason(install *app.Install) string {
	switch {
	case install.AWSAccount == nil:
		return "install has no aws account"
	case install.CloudPlatformMetadata.TargetAccountID == "":
		return "install has no target account"
	case install.AWSAccount.Region == "":
		return "install aws account has no region"
	}
	return ""
}

func (h *Helpers) getInstallRunners(ctx context.Context, installID string) ([]app.Runner, error) {
	var runners []app.Runner
	if err := h.db.WithContext(ctx).
		Joins("JOIN runner_groups ON runner_groups.id = runners.runner_group_id AND runner_groups.deleted_at = 0").
		Where("runner_groups.owner_id = ? AND runner_groups.owner_type = ?", installID, plugins.TableName(h.db, app.Install{})).
		Find(&runners).Error; err != nil {
		return nil, fmt.Errorf("unable to get runners: %w", err)
	}
	return runners, nil
}

func (h *Helpers) backfillRunnerCloudIdentity(ctx context.Context, install *app.Install, runnerID string, opts RunnerCloudIdentityBackfillOptions, res *RunnerCloudIdentityBackfill) error {
	entry := RunnerCloudIdentityBackfillEntry{InstallID: install.ID, RunnerID: runnerID}

	identity, err := h.EnsureInstallRunnerCloudIdentity(ctx, install, runnerID)
	if err != nil {
		return err
	}
	if identity == nil {
		entry.Reason = "no runner cloud identity was created"
		res.Skipped = append(res.Skipped, entry)
		return nil
	}

	accountID, region := install.CloudPlatformMetadata.TargetAccountID, install.AWSAccount.Region
	if identity.AccountID != accountID || identity.Region != region {
		if !opts.Reconcile {
			res.Bound++
			entry.Reason = fmt.Sprintf("bound to account %s region %s, install is account %s region %s",
				identity.AccountID, identity.Region, accountID, region)
			res.Stale = append(res.Stale, entry)
			return nil
		}
		if err := h.rebindRunnerCloudIdentity(ctx, identity, accountID, region); err != nil {
			return err
		}
		res.Reconciled++
	}
	res.Bound++

	if install.InstallStack == nil || install.InstallStack.InstallStackOutputs.AWSStackOutputs == nil {
		entry.Reason = "install stack has no aws outputs"
		res.WithoutRole = append(res.WithoutRole, entry)
		return nil
	}
	update, err := h.SetRunnerCloudIdentityRole(ctx, runnerID, install.InstallStack.InstallStackOutputs.AWSStackOutputs.RunnerIAMRoleARN)
	if err != nil {
		return fmt.Errorf("bound without a runner role: %w", err)
	}
	if !update.Accepted {
		entry.Reason = update.Reason
		res.WithoutRole = append(res.WithoutRole, entry)
		return nil
	}
	res.WithRole++

	return nil
}

func (h *Helpers) rebindRunnerCloudIdentity(ctx context.Context, identity *app.RunnerCloudIdentity, accountID, region string) error {
	ctx = cctx.SetOrgIDContext(ctx, identity.OrgID)

	fields := []string{"AccountID", "Region"}
	rebound := app.RunnerCloudIdentity{AccountID: accountID, Region: region}
	if identity.AccountID != accountID {
		fields = append(fields, "RunnerRoleARN")
	}
	if err := h.db.WithContext(ctx).
		Model(&app.RunnerCloudIdentity{}).
		Where(app.RunnerCloudIdentity{ID: identity.ID}).
		Select(fields).
		Updates(rebound).Error; err != nil {
		return fmt.Errorf("unable to rebind runner cloud identity: %w", err)
	}

	return nil
}
