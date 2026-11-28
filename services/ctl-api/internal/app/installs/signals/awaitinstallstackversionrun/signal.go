package awaitinstallstackversionrun

import (
	"fmt"
	"time"

	"github.com/pkg/errors"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installgrouprelease"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/callback"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

const SignalType signal.SignalType = "await-install-stack-version-run"

const deleteManagedAWSStackPoliciesVersion = "await-install-stack-version-run-delete-managed-aws-stack-policies-v1"

const (
	managedStackDeletionPollInterval    = 30 * time.Second
	maxManagedStackDeletionPollAttempts = 240
)

type Signal struct {
	InstallStackID     string
	WorkflowStepID     string
	CreateManagedStack bool
	DeleteManagedStack bool

	versionID string
}

const maxTimeout = 180 * 24 * time.Hour // 180 days

var _ signal.Signal = &Signal{}
var _ signal.SignalWithStepContext = (*Signal)(nil)
var _ signal.SignalWithAutoRetry = (*Signal)(nil)
var _ signal.SignalWithCancel = (*Signal)(nil)
var _ signal.SignalWithTimeout = (*Signal)(nil)
var _ signal.SignalWithSkippable = (*Signal)(nil)

func (s *Signal) AutoRetry() bool { return true }
func (s *Signal) Skippable() bool { return false }

func (s *Signal) Timeout() time.Duration { return maxTimeout }

func (s *Signal) Cancel(ctx workflow.Context) error {
	cancelCtx, cancel := workflow.NewDisconnectedContext(ctx)
	defer cancel()
	if s.versionID != "" {
		statusactivities.AwaitPkgStatusUpdateInstallStackVersionStatus(cancelCtx, statusactivities.UpdateStatusRequest{
			ID:     s.versionID,
			Status: app.NewCompositeTemporalStatus(cancelCtx, app.StatusCancelled),
		})
		if err := activities.AwaitClearInstallStackVersionCallback(cancelCtx, activities.ClearInstallStackVersionCallbackRequest{
			VersionID: s.versionID,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Signal) Type() signal.SignalType {
	return SignalType
}

func (s *Signal) SetStepContext(stepID, flowID string) {
	s.WorkflowStepID = stepID
}

func (s *Signal) Validate(ctx workflow.Context) error {
	if s.InstallStackID == "" {
		return fmt.Errorf("install stack id is required")
	}

	_, err := activities.AwaitGetInstallForStackByStackID(ctx, s.InstallStackID)
	if err != nil {
		return fmt.Errorf("unable to get install for stack: %w", err)
	}

	return nil
}

func shouldCreateManagedAWSCloudFormationStack(createManagedStack bool, install *app.Install, appCfg *app.AppConfig) bool {
	return createManagedStack &&
		!install.SandboxMode.Bool &&
		appCfg.RunnerConfig.Type == app.AppRunnerTypeAWS &&
		install.CloudConnectionID != nil
}

func (s *Signal) Execute(ctx workflow.Context) error {
	l := workflow.GetLogger(ctx)

	install, err := activities.AwaitGetInstallForStackByStackID(ctx, s.InstallStackID)
	if err != nil {
		return errors.Wrap(err, "unable to get install")
	}

	version, err := activities.AwaitGetInstallStackVersionByInstallID(ctx, install.ID)
	if err != nil {
		return errors.Wrap(err, "unable to get install version")
	}
	s.versionID = version.ID
	if isDuplicateOfActive(version) {
		l.Info("stack version matches the active version, nothing to apply", "version_id", version.ID)
		return nil
	}

	appCfg, err := activities.AwaitGetAppConfigByID(ctx, install.AppConfigID)
	if err != nil {
		return errors.Wrap(err, "unable to get app config")
	}
	if s.DeleteManagedStack && install.CloudConnectionID != nil && appCfg.RunnerConfig.Type == app.AppRunnerTypeAWS {
		err = activities.AwaitDeleteManagedAWSCloudFormationStack(ctx, &activities.DeleteManagedAWSCloudFormationStackRequest{InstallID: install.ID, StackVersionID: version.ID, ConnectionID: *install.CloudConnectionID})
		if err != nil {
			return errors.Wrap(err, "unable to delete managed install stack")
		}
		if err := s.pollForManagedStackDeletion(ctx, install.ID, version.ID, *install.CloudConnectionID, version.StackName); err != nil {
			return errors.Wrap(err, "unable to confirm managed install stack deletion")
		}
		if workflow.GetVersion(ctx, deleteManagedAWSStackPoliciesVersion, workflow.DefaultVersion, 1) != workflow.DefaultVersion &&
			(version.VendorTemplate || len(version.AWSStackPolicies) > 0) {
			if err := activities.AwaitDeleteManagedAWSStackPolicies(ctx, &activities.DeleteManagedAWSStackPoliciesRequest{
				InstallID:      install.ID,
				StackVersionID: version.ID,
				ConnectionID:   *install.CloudConnectionID,
			}); err != nil {
				return errors.Wrap(err, "unable to delete managed install stack policies")
			}
		}
		return nil
	}

	if s.WorkflowStepID != "" {
		if err := activities.AwaitUpdateInstallWorkflowStepTarget(ctx, activities.UpdateInstallWorkflowStepTargetRequest{
			StepID:         s.WorkflowStepID,
			StepTargetID:   version.ID,
			StepTargetType: "install_stack_versions",
		}); err != nil {
			return errors.Wrap(err, "unable to update stack version")
		}
	}

	cb := callback.New(ctx, version.ID)
	if err := activities.AwaitUpdateInstallStackVersionCallback(ctx, activities.UpdateInstallStackVersionCallbackRequest{
		VersionID:   version.ID,
		CallbackRef: cb,
	}); err != nil {
		return errors.Wrap(err, "unable to store callback ref")
	}

	if shouldCreateManagedAWSCloudFormationStack(s.CreateManagedStack, install, appCfg) {
		if err := activities.AwaitCreateManagedAWSCloudFormationStack(ctx, &activities.CreateManagedAWSCloudFormationStackRequest{
			InstallID:      install.ID,
			StackVersionID: version.ID,
			ConnectionID:   *install.CloudConnectionID,
		}); err != nil {
			return errors.Wrap(err, "unable to create managed cloudformation stack")
		}
		statusactivities.AwaitPkgStatusUpdateInstallStackVersionStatus(ctx, statusactivities.UpdateStatusRequest{
			ID:     version.ID,
			Status: app.NewCompositeTemporalStatus(ctx, app.InstallStackVersionStatusProvisioning),
		})
	}
	if install.SandboxMode.Bool {
		l.Info("sandbox mode org")
		workflow.Sleep(ctx, time.Second*5)

		region := ""
		switch {
		case install.AWSAccount != nil:
			region = install.AWSAccount.Region
		case install.AzureAccount != nil:
			region = install.AzureAccount.Location
		}

		installState, err := activities.AwaitGetInstallStateByInstallID(ctx, install.ID)
		if err != nil {
			return errors.Wrap(err, "unable to get install state for sandbox")
		}
		stateMap, err := installState.WorkflowSafeAsMap(ctx)
		if err != nil {
			return errors.Wrap(err, "unable to convert install state to map")
		}

		data := helpers.GetFakeSandboxStackData(appCfg, region, stateMap)
		if err := activities.AwaitFireSandboxPhoneHome(ctx, &activities.FireSandboxPhoneHomeRequest{
			InstallID:   install.ID,
			PhoneHomeID: version.PhoneHomeID,
			Data:        data,
		}); err != nil {
			return errors.Wrap(err, "unable to fire sandbox phone home")
		}
	}

	if workflow.GetVersion(ctx, "stack-wait-release-group-v1", workflow.DefaultVersion, 1) != workflow.DefaultVersion &&
		!shouldCreateManagedAWSCloudFormationStack(s.CreateManagedStack, install, appCfg) &&
		!install.SandboxMode.Bool {
		if _, err := activities.AwaitSendInstallGroupDirective(ctx, activities.SendInstallGroupDirectiveRequest{
			InstallID: install.ID,
			Directive: installgrouprelease.DirectiveRelease,
			Reason:    installgrouprelease.ReasonStackPendingCustomer,
		}); err != nil {
			return errors.Wrap(err, "unable to release install group")
		}
	}

	result, err := callback.AwaitWithTimeout(ctx, cb, maxTimeout)
	if err != nil {
		statusactivities.AwaitPkgStatusUpdateInstallStackVersionStatus(ctx, statusactivities.UpdateStatusRequest{
			ID: version.ID,
			Status: app.NewCompositeTemporalStatus(ctx, app.InstallStackVersionStatusExpired, map[string]any{
				"err_message": "install stack was not applied before expiring",
			}),
		})

		if s.WorkflowStepID != "" {
			statusactivities.AwaitPkgStatusUpdateInstallWorkflowStepStatus(ctx, statusactivities.UpdateStatusRequest{
				ID: s.WorkflowStepID,
				Status: app.CompositeStatus{
					Status: app.StatusError,
					Metadata: map[string]any{
						"err_step_message": "Stack was not applied within 180 days and expired. Please reprovision install.",
					},
				},
			})
		}

		return errors.Wrap(err, "stack was not applied before expiring")
	}

	_ = result
	l.Debug("callback received, stack run processed by stack-run signal")

	return nil
}

func (s *Signal) pollForManagedStackDeletion(ctx workflow.Context, installID, versionID, connectionID, stackName string) error {
	l := workflow.GetLogger(ctx)
	req := &activities.DeleteManagedAWSCloudFormationStackRequest{
		InstallID:      installID,
		StackVersionID: versionID,
		ConnectionID:   connectionID,
	}
	for attempt := 0; attempt < maxManagedStackDeletionPollAttempts; attempt++ {
		status, err := activities.AwaitGetManagedAWSCloudFormationStackStatus(ctx, req)
		if err != nil {
			return errors.Wrap(err, "unable to check managed install stack deletion status")
		}
		if !status.Found || status.Status == activities.ManagedStackStatusDeleteComplete {
			return nil
		}
		if status.Status == activities.ManagedStackStatusDeleteFailed {
			return fmt.Errorf("cloudformation stack %q deletion failed: %s", stackName, status.Reason)
		}
		l.Info("managed install stack deletion in progress", "attempt", attempt+1, "status", status.Status)
		if err := workflow.Sleep(ctx, managedStackDeletionPollInterval); err != nil {
			return err
		}
	}
	return fmt.Errorf("cloudformation stack %q was not deleted after %d polling attempts", stackName, maxManagedStackDeletionPollAttempts)
}

func isDuplicateOfActive(version *app.InstallStackVersion) bool {
	if version.Status.Status != app.InstallStackVersionStatusOutdated {
		return false
	}
	activeID, _ := version.Status.Metadata[app.InstallStackVersionDuplicateOfMetadataKey].(string)
	return activeID != ""
}
