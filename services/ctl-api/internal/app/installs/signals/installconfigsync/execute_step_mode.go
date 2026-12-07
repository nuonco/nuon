package installconfigsync

import (
	"fmt"

	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
)

func (s *Signal) executeStepMode(ctx workflow.Context) error {
	install, err := activities.AwaitGetByInstallID(ctx, s.InstallID)
	if err != nil {
		return s.failStep(ctx, "unable to get install", err)
	}

	fetched, err := activities.AwaitFetchInstallConfigAtCommit(ctx, &activities.FetchInstallConfigAtCommitInput{
		VCSType:     s.VCSType,
		VCSConfigID: s.VCSConfigID,
		Repo:        s.Repo,
		CommitSHA:   s.CommitSHA,
		InstallsDir: s.InstallsDir,
		InstallName: install.Name,
		AppID:       install.AppID,
	})
	if err != nil {
		return s.failStep(ctx, "unable to fetch install config", err)
	}

	if fetched == nil || !fetched.Found {
		s.updateStepStatus(ctx, app.StatusSuccess, "no install config found", nil)
		return nil
	}

	if fetched.BranchID == "" {
		s.updateStepStatus(ctx, app.StatusSuccess, "skipped: no app_branch", nil)
		return nil
	}

	if fetched.BranchID != s.AppBranchFilterID {
		err := fmt.Errorf("install config is on app branch %s, expected %s", fetched.BranchID, s.AppBranchFilterID)
		return s.failStep(ctx, "would move install to another app branch", err)
	}

	if s.DryRun {
		s.updateStepStatus(ctx, app.StatusSuccess, "plan only", nil)
		return nil
	}

	syncRecord, err := activities.AwaitCreateInstallConfigSync(ctx, &activities.CreateInstallConfigSyncInput{
		InstallID:              s.InstallID,
		AppInstallConfigSyncID: s.AppInstallConfigSyncID,
		AppBranchID:            s.AppBranchFilterID,
		AppBranchConfigID:      s.AppBranchConfigID,
		AppBranchRunID:         s.AppBranchRunID,
		TriggeredBy:            s.TriggeredBy,
	})
	if err != nil {
		return s.failStep(ctx, "unable to create install config sync record", err)
	}

	result, err := activities.AwaitSyncInstallConfig(ctx, &activities.SyncInstallConfigInput{
		AppID:                 install.AppID,
		InstallConfig:         fetched.Install,
		FilePath:              fetched.FilePath,
		InstallConfigSyncID:   syncRecord.ID,
		SkipStackWorkflow:     true,
		RejectAppBranchChange: true,
	})
	if err != nil {
		_ = activities.AwaitUpdateInstallConfigSyncStatus(ctx, &activities.UpdateInstallConfigSyncStatusInput{
			InstallConfigSyncID: syncRecord.ID,
			Status:              string(app.StatusError),
			StatusDescription:   err.Error(),
		})
		return s.failStep(ctx, "unable to sync install config", err)
	}

	desc := "install config unchanged"
	if result.Changed {
		desc = "install config synced"
	}
	_ = activities.AwaitUpdateInstallConfigSyncStatus(ctx, &activities.UpdateInstallConfigSyncStatusInput{
		InstallConfigSyncID: syncRecord.ID,
		Status:              string(app.StatusSuccess),
		StatusDescription:   desc,
	})
	s.updateStepStatus(ctx, app.StatusSuccess, desc, nil)

	return nil
}

func (s *Signal) failStep(ctx workflow.Context, desc string, err error) error {
	s.updateStepStatus(ctx, app.StatusError, desc, nil)
	return fmt.Errorf("%s: %w", desc, err)
}
