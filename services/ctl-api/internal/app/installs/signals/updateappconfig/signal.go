package updateappconfig

import (
	"fmt"

	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/appconfigupdated"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/queuenames"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	sharedactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/activities"
)

const SignalType signal.SignalType = "update-app-config"

type Signal struct {
	InstallID      string            `json:"install_id"`
	NewAppConfigID string            `json:"new_app_config_id"`
	DryRun         bool              `json:"dry_run"`
	Metadata       map[string]string `json:"metadata,omitempty"`
	TriggeredBy    string            `json:"triggered_by,omitempty"`

	AppBranchRunID            string `json:"app_branch_run_id,omitempty"`
	InstallAppConfigVersionID string `json:"install_app_config_version_id,omitempty"`
	InstallGroupID            string `json:"install_group_id,omitempty"`
}

var (
	_ signal.Signal                     = (*Signal)(nil)
	_ signal.SignalWithLifecycleContext = (*Signal)(nil)
)

func (s *Signal) Type() signal.SignalType { return SignalType }

func (s *Signal) LifecycleContext() signal.SignalLifecycleContext {
	if s.DryRun {
		return signal.SignalLifecycleContext{}
	}

	metadata := map[string]any{}
	if s.Metadata != nil {
		for k, v := range s.Metadata {
			metadata[k] = v
		}
	}

	return signal.SignalLifecycleContext{
		InstallID: &s.InstallID,
		Operation: "update-app-config",
		Metadata:  metadata,
	}
}

func (s *Signal) Validate(ctx workflow.Context) error {
	if s.InstallID == "" {
		return fmt.Errorf("install_id is required")
	}
	if s.NewAppConfigID == "" {
		return fmt.Errorf("new_app_config_id is required")
	}
	return nil
}

func (s *Signal) Execute(ctx workflow.Context) error {
	install, err := activities.AwaitGetByInstallID(ctx, s.InstallID)
	if err != nil {
		return fmt.Errorf("unable to get install: %w", err)
	}

	diffResult, err := activities.AwaitComputeInstallConfigDiff(ctx, &activities.ComputeInstallConfigDiffInput{
		OldAppConfigID: install.AppConfigID,
		NewAppConfigID: s.NewAppConfigID,
	})
	if err != nil {
		return fmt.Errorf("unable to compute config diff: %w", err)
	}

	if s.DryRun {
		return nil
	}

	if err := activities.AwaitUpdateInstallAppConfigID(ctx, &activities.UpdateInstallAppConfigIDInput{
		InstallID:      s.InstallID,
		NewAppConfigID: s.NewAppConfigID,
		VersionID:      s.InstallAppConfigVersionID,
		Changes:        diffResult.Diff.ResourceChanges(install.AppConfigID),
	}); err != nil {
		return fmt.Errorf("unable to update install app_config_id: %w", err)
	}

	if err := activities.AwaitReconcileInstallComponents(ctx, &activities.ReconcileInstallComponentsInput{
		InstallID: s.InstallID,
	}); err != nil {
		return fmt.Errorf("unable to reconcile install components: %w", err)
	}

	if err := activities.AwaitReconcileInstallActions(ctx, &activities.ReconcileInstallActionsInput{
		InstallID: s.InstallID,
	}); err != nil {
		return fmt.Errorf("unable to reconcile install actions: %w", err)
	}

	if err := activities.AwaitReconcileInstallRunbooks(ctx, &activities.ReconcileInstallRunbooksInput{
		InstallID: s.InstallID,
	}); err != nil {
		return fmt.Errorf("unable to reconcile install runbooks: %w", err)
	}

	if err := activities.AwaitMigrateInstallRoles(ctx, &activities.MigrateInstallRolesInput{
		InstallID: s.InstallID,
	}); err != nil {
		return fmt.Errorf("unable to migrate install roles: %w", err)
	}

	if err := activities.AwaitMigrateInstallRunnerConfig(ctx, &activities.MigrateInstallRunnerConfigInput{
		InstallID: s.InstallID,
	}); err != nil {
		return fmt.Errorf("unable to migrate install runner config: %w", err)
	}

	metadata := s.Metadata
	if metadata == nil {
		metadata = map[string]string{}
	}
	if s.TriggeredBy != "" {
		metadata["triggered_by"] = s.TriggeredBy
	}

	versionID := s.InstallAppConfigVersionID
	if s.AppBranchRunID == "" {
		version, err := activities.AwaitCreateInstallAppConfigVersion(ctx, &activities.CreateInstallAppConfigVersionInput{
			InstallID:      s.InstallID,
			OldAppConfigID: install.AppConfigID,
			NewAppConfigID: s.NewAppConfigID,
			Diff:           diffResult.Diff,
			Metadata:       metadata,
			InstallGroupID: s.InstallGroupID,
		})
		if err != nil {
			return fmt.Errorf("unable to create install app config version: %w", err)
		}
		versionID = version.ID
	}

	if _, err := sharedactivities.AwaitEnqueueSignalToOwner(ctx, &sharedactivities.EnqueueSignalToOwnerRequest{
		OwnerID:   s.InstallID,
		OwnerType: "installs",
		QueueName: queuenames.InstallSignalsQueueName,
		Signal: &appconfigupdated.Signal{
			InstallID:      s.InstallID,
			OldAppConfigID: install.AppConfigID,
		},
	}); err != nil {
		return fmt.Errorf("unable to enqueue appconfig-updated signal: %w", err)
	}

	if err := activities.AwaitNotifyReconcileTargetChanged(ctx, activities.NotifyReconcileTargetChangedRequest{
		VersionID: versionID,
		InstallID: s.InstallID,
		DriftKind: "template-change",
		FromStage: 1,
	}); err != nil {
		workflow.GetLogger(ctx).Warn("unable to notify reconcile of app config update",
			"install_id", s.InstallID, "error", err)
	}

	return nil
}
