package builds

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	dataconverter "github.com/nuonco/nuon/pkg/temporal/dataconverter"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	branchactivities "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/signals/branches/activities"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

// These tests cover the stack template item in the "package app version"
// step (builds/execute.go), gated by workflow.GetVersion change ID
// app-branch-stack-template-build-v1 and the app-branch-stack-templates org
// feature.
//
// Each test runs the real Signal.Execute with no components (so buildsAsReady
// only exercises the sandbox leg and the background comparison goroutine) and
// a sandbox build that is already up to date, which keeps the mock surface
// to the minimum Execute needs regardless of the stack behavior under test.

// Activities whose request is matched by value are mocked through a bound
// method value, because with a method expression the SDK decodes the request
// into the receiver argument.
var orgHasFeature = (&branchactivities.Activities{}).OrgHasFeature

// stackTestResult captures Execute's error and the last step-status update,
// which is where the final builds list (and any stack row) ends up.
type stackTestResult struct {
	err             error
	lastStatus      statusactivities.UpdateStatusRequest
	lastUpdateInput branchactivities.UpdateAppBranchRunBuildsCompletedInput
}

// runStackTest builds a test workflow environment with the baseline mocks
// Execute needs before it would ever reach stack-template logic: the run,
// the app config, an unchanged sandbox, the comparison goroutine, and the
// step-status activity (captured into lastStatus). Callers add the
// stack-specific activity mocks via extra.
func runStackTest(t *testing.T, run *app.AppBranchRun, appConfig *app.AppConfig, extra func(env *testsuite.TestWorkflowEnvironment)) stackTestResult {
	t.Helper()

	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetDataConverter(converter.NewCompositeDataConverter(
		converter.NewNilPayloadConverter(),
		converter.NewByteSlicePayloadConverter(),
		dataconverter.NewJSONConverter(),
	))
	env.SetWorkerOptions(worker.Options{DeadlockDetectionTimeout: time.Minute})
	env.SetTestTimeout(time.Minute)

	sig := &Signal{AppBranchID: "branch-1", RunID: "run-1", StepID: "step-1"}

	env.OnActivity((*branchactivities.Activities).GetAppBranchRunByID, mock.Anything, mock.Anything, mock.Anything).
		Return(run, nil)
	env.OnActivity((*branchactivities.Activities).GetAppConfigByID, mock.Anything, mock.Anything, mock.Anything).
		Return(appConfig, nil).Maybe()
	env.OnActivity((*branchactivities.Activities).ComputeAndStoreAppBranchRunComparison, mock.Anything, mock.Anything, mock.Anything).
		Return(&branchactivities.ComputeAndStoreAppBranchRunComparisonOutput{}, nil).Maybe()
	env.OnActivity((*branchactivities.Activities).CheckSandboxBuildNeeded, mock.Anything, mock.Anything, mock.Anything).
		Return(&branchactivities.CheckSandboxBuildNeededOutput{NeedsBuild: false, ExistingBuildID: "sandbox-build-1"}, nil).Maybe()
	env.OnActivity((*branchactivities.Activities).UpdateAppBranchRunBuildsCompleted, mock.Anything, mock.Anything, mock.Anything).
		Return(&branchactivities.UpdateAppBranchRunBuildsCompletedOutput{}, nil).Maybe()

	var lastStatus statusactivities.UpdateStatusRequest
	var lastUpdateInput branchactivities.UpdateAppBranchRunBuildsCompletedInput
	env.OnActivity((*statusactivities.Activities).PkgStatusUpdateFlowStepStatus, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Maybe()
	env.SetOnActivityStartedListener(func(info *activity.Info, _ context.Context, args converter.EncodedValues) {
		switch info.ActivityType.Name {
		case "PkgStatusUpdateFlowStepStatus":
			var req statusactivities.UpdateStatusRequest
			if err := args.Get(&req); err == nil {
				lastStatus = req
			}
		case "UpdateAppBranchRunBuildsCompleted":
			var req *branchactivities.UpdateAppBranchRunBuildsCompletedInput
			if err := args.Get(&req); err == nil && req != nil {
				lastUpdateInput = *req
			}
		}
	})

	if extra != nil {
		extra(env)
	}

	env.ExecuteWorkflow(func(ctx workflow.Context) error {
		return sig.Execute(ctx)
	})

	env.AssertExpectations(t)
	return stackTestResult{err: env.GetWorkflowError(), lastStatus: lastStatus, lastUpdateInput: lastUpdateInput}
}

func stackRow(status statusactivities.UpdateStatusRequest) map[string]any {
	builds, _ := status.Status.Metadata["builds"].([]any)
	for _, b := range builds {
		entry, ok := b.(map[string]any)
		if !ok {
			continue
		}
		if entry["component_id"] == "stack" || entry["component_type"] == "stack" {
			return entry
		}
	}
	return nil
}

// TestStackTemplateBuildsWhenComponentsAndSandboxBuild covers: "Components
// and sandbox build | BuildAppStackTemplate is called, PinAppConfigStackTemplate
// is called with its StackTemplateID, and the step metadata written via the
// flow step status update includes a row matching TStackTemplateBuildRow".
func TestStackTemplateBuildsWhenComponentsAndSandboxBuild(t *testing.T) {
	run := &app.AppBranchRun{AppConfigID: "config-1"}
	appConfig := &app.AppConfig{ID: "config-1", OrgID: "org-1"}

	result := runStackTest(t, run, appConfig, func(env *testsuite.TestWorkflowEnvironment) {
		env.OnActivity(orgHasFeature, mock.Anything, mock.MatchedBy(func(req branchactivities.OrgHasFeatureRequest) bool {
			return req.Feature == string(app.OrgFeatureAppBranchStackTemplates)
		})).Return(true, nil).Once()
		env.OnActivity((*branchactivities.Activities).CheckStackTemplateBuildNeeded, mock.Anything, mock.Anything, mock.Anything).
			Return(&branchactivities.CheckStackTemplateBuildNeededOutput{NeedsBuild: true}, nil).Once()
		env.OnActivity((*branchactivities.Activities).BuildAppStackTemplate, mock.Anything, mock.Anything, mock.Anything).
			Return(&branchactivities.BuildAppStackTemplateOutput{
				StackTemplateID: "stack-template-1",
				Status:          app.StatusSuccess,
				Platform:        app.CloudPlatformAWS,
				DownloadURL:     "https://example.com/stack-template-1",
			}, nil).Once()
		env.OnActivity((*branchactivities.Activities).PinAppConfigStackTemplate, mock.Anything, mock.Anything, mock.Anything).
			Return(nil).Once()
	})

	require.NoError(t, result.err)
	row := stackRow(result.lastStatus)
	require.NotNil(t, row, "the final step metadata must include a stack row")
	require.Equal(t, "stack", row["component_type"])
	require.Equal(t, "success", row["status"])
	require.Equal(t, "aws", row["platform"])
	require.Equal(t, "https://example.com/stack-template-1", row["download_url"])
	require.True(t, result.lastUpdateInput.RequireStackTemplate, "a run on the new workflow version with the org feature on must require a stack template before locking")
}

// TestStackTemplateSkippedWhenInputsMatchBaseRun covers: "Stack inputs match
// the base run (CheckStackTemplateBuildNeeded returns NeedsBuild false with
// ExistingStackTemplateID) | BuildAppStackTemplate is NOT called,
// PinAppConfigStackTemplate is called with the existing ID, row status
// skipped with change reason no_changes".
func TestStackTemplateSkippedWhenInputsMatchBaseRun(t *testing.T) {
	run := &app.AppBranchRun{AppConfigID: "config-1"}
	appConfig := &app.AppConfig{ID: "config-1", OrgID: "org-1"}

	result := runStackTest(t, run, appConfig, func(env *testsuite.TestWorkflowEnvironment) {
		env.OnActivity(orgHasFeature, mock.Anything, mock.MatchedBy(func(req branchactivities.OrgHasFeatureRequest) bool {
			return req.Feature == string(app.OrgFeatureAppBranchStackTemplates)
		})).Return(true, nil).Once()
		env.OnActivity((*branchactivities.Activities).CheckStackTemplateBuildNeeded, mock.Anything, mock.Anything, mock.Anything).
			Return(&branchactivities.CheckStackTemplateBuildNeededOutput{
				NeedsBuild:              false,
				ExistingStackTemplateID: "stack-template-base",
				ChangeReason:            "no_changes",
			}, nil).Once()
		env.OnActivity((&branchactivities.Activities{}).PinAppConfigStackTemplate, mock.Anything, &branchactivities.PinAppConfigStackTemplateInput{
			AppConfigID:     "config-1",
			StackTemplateID: "stack-template-base",
		}).Return(nil).Once()
	})

	require.NoError(t, result.err)
	row := stackRow(result.lastStatus)
	require.NotNil(t, row, "the final step metadata must include a stack row")
	require.Equal(t, "skipped", row["status"])
	require.Equal(t, "no_changes", row["change_reason"])
}

// TestStackTemplateNotShareableRecordsSkipReasonAndSucceeds covers the plan's
// "App config that is not shareable" row: stack row shows the skip reason,
// the skipped AppStackTemplate is pinned so the config can lock, and the run
// succeeds.
func TestStackTemplateNotShareableRecordsSkipReasonAndSucceeds(t *testing.T) {
	run := &app.AppBranchRun{AppConfigID: "config-1"}
	appConfig := &app.AppConfig{ID: "config-1", OrgID: "org-1"}

	result := runStackTest(t, run, appConfig, func(env *testsuite.TestWorkflowEnvironment) {
		env.OnActivity(orgHasFeature, mock.Anything, mock.MatchedBy(func(req branchactivities.OrgHasFeatureRequest) bool {
			return req.Feature == string(app.OrgFeatureAppBranchStackTemplates)
		})).Return(true, nil).Once()
		env.OnActivity((*branchactivities.Activities).CheckStackTemplateBuildNeeded, mock.Anything, mock.Anything, mock.Anything).
			Return(&branchactivities.CheckStackTemplateBuildNeededOutput{NeedsBuild: true}, nil).Once()
		env.OnActivity((*branchactivities.Activities).BuildAppStackTemplate, mock.Anything, mock.Anything, mock.Anything).
			Return(&branchactivities.BuildAppStackTemplateOutput{
				StackTemplateID: "stack-template-skipped",
				Status:          app.AppStackTemplateStatusSkipped,
				SkipReason:      "runner nested template predates v0.4.0",
			}, nil).Once()
		env.OnActivity((&branchactivities.Activities{}).PinAppConfigStackTemplate, mock.Anything, &branchactivities.PinAppConfigStackTemplateInput{
			AppConfigID:     "config-1",
			StackTemplateID: "stack-template-skipped",
		}).Return(nil).Once()
	})

	require.NoError(t, result.err, "an app config that is not shareable must still let the run succeed")
	require.Equal(t, true, result.lastStatus.Status.Metadata[app.AppBranchRunLabelBuildsCompleted])
	row := stackRow(result.lastStatus)
	require.NotNil(t, row, "the final step metadata must include a stack row")
	require.Equal(t, "skipped", row["status"])
	require.Equal(t, "runner nested template predates v0.4.0", row["skip_reason"])
}

// TestStackTemplateRenderFailureFailsStepAndMarksBuildsIncomplete covers:
// "Render fails (BuildAppStackTemplate returns an error) | Step fails,
// builds_completed false, row status error with error_message".
func TestStackTemplateRenderFailureFailsStepAndMarksBuildsIncomplete(t *testing.T) {
	run := &app.AppBranchRun{AppConfigID: "config-1"}
	appConfig := &app.AppConfig{ID: "config-1", OrgID: "org-1"}

	result := runStackTest(t, run, appConfig, func(env *testsuite.TestWorkflowEnvironment) {
		env.OnActivity(orgHasFeature, mock.Anything, mock.MatchedBy(func(req branchactivities.OrgHasFeatureRequest) bool {
			return req.Feature == string(app.OrgFeatureAppBranchStackTemplates)
		})).Return(true, nil).Once()
		env.OnActivity((*branchactivities.Activities).CheckStackTemplateBuildNeeded, mock.Anything, mock.Anything, mock.Anything).
			Return(&branchactivities.CheckStackTemplateBuildNeededOutput{NeedsBuild: true}, nil).Once()
		env.OnActivity((*branchactivities.Activities).BuildAppStackTemplate, mock.Anything, mock.Anything, mock.Anything).
			Return((*branchactivities.BuildAppStackTemplateOutput)(nil), branchactivities.ErrBuildAppStackTemplateNotImplemented).Once()
	})

	require.Error(t, result.err, "a stack template render failure must fail the step")
	require.Equal(t, false, result.lastStatus.Status.Metadata[app.AppBranchRunLabelBuildsCompleted])
	row := stackRow(result.lastStatus)
	require.NotNil(t, row, "the final step metadata must include a stack row")
	require.Equal(t, "error", row["status"])
	require.NotEmpty(t, row["error_message"])
}

// TestLockedAppConfigRunsNoStackActivities covers: "Run against a locked app
// config | No stack work, StackTemplateID unchanged". This is a guard:
// Execute's BuildsLocked branch returns before any build logic runs today,
// so it must keep doing so without ever touching the stack activities.
func TestLockedAppConfigRunsNoStackActivities(t *testing.T) {
	run := &app.AppBranchRun{AppConfigID: "config-1"}
	appConfig := &app.AppConfig{ID: "config-1", BuildsLocked: true}

	result := runStackTest(t, run, appConfig, nil)

	require.NoError(t, result.err)
}

// TestNoConfigChangesNotForcedRunsNoStackActivities covers: "No config
// changes and not forced | No stack build". This is a guard: Execute
// returns before any build logic when NoConfigChanges is set and the run is
// not forced, so it must keep doing so without ever touching the stack
// activities.
func TestNoConfigChangesNotForcedRunsNoStackActivities(t *testing.T) {
	run := &app.AppBranchRun{AppConfigID: "config-1", NoConfigChanges: true, Force: false}
	appConfig := &app.AppConfig{ID: "config-1"}

	result := runStackTest(t, run, appConfig, nil)

	require.NoError(t, result.err)
}

// TestBuildOnlyPreviewRunBuildsStackTemplate covers: "Build-only preview run
// | Stack template builds".
func TestBuildOnlyPreviewRunBuildsStackTemplate(t *testing.T) {
	run := &app.AppBranchRun{
		AppConfigID: "config-1",
		Preview:     &app.AppBranchRunPreview{Mode: app.AppBranchRunPreviewModeBuildOnly},
	}
	appConfig := &app.AppConfig{ID: "config-1", OrgID: "org-1"}

	result := runStackTest(t, run, appConfig, func(env *testsuite.TestWorkflowEnvironment) {
		env.OnActivity(orgHasFeature, mock.Anything, mock.MatchedBy(func(req branchactivities.OrgHasFeatureRequest) bool {
			return req.Feature == string(app.OrgFeatureAppBranchStackTemplates)
		})).Return(true, nil).Once()
		env.OnActivity((*branchactivities.Activities).CheckStackTemplateBuildNeeded, mock.Anything, mock.Anything, mock.Anything).
			Return(&branchactivities.CheckStackTemplateBuildNeededOutput{NeedsBuild: true}, nil).Once()
		env.OnActivity((*branchactivities.Activities).BuildAppStackTemplate, mock.Anything, mock.Anything, mock.Anything).
			Return(&branchactivities.BuildAppStackTemplateOutput{
				StackTemplateID: "stack-template-preview",
				Status:          app.StatusSuccess,
				Platform:        app.CloudPlatformAWS,
				DownloadURL:     "https://example.com/stack-template-preview",
			}, nil).Once()
		env.OnActivity((*branchactivities.Activities).PinAppConfigStackTemplate, mock.Anything, mock.Anything, mock.Anything).
			Return(nil).Once()
	})

	require.NoError(t, result.err)
	row := stackRow(result.lastStatus)
	require.NotNil(t, row, "a build-only preview run must still build the stack template")
	require.Equal(t, "success", row["status"])
}

// TestOldHistoryReplayRunsNoStackActivities covers: "Old history replay
// (GetVersion for app-branch-stack-template-build-v1 returns DefaultVersion)
// | No stack activities called and no stack row". OrgHasFeature is not
// mocked, so calling it would fail the workflow.
func TestOldHistoryReplayRunsNoStackActivities(t *testing.T) {
	run := &app.AppBranchRun{AppConfigID: "config-1"}
	appConfig := &app.AppConfig{ID: "config-1", OrgID: "org-1"}

	result := runStackTest(t, run, appConfig, func(env *testsuite.TestWorkflowEnvironment) {
		env.OnGetVersion(stackTemplateBuildVersion, workflow.DefaultVersion, 1).Return(workflow.DefaultVersion)
	})

	require.NoError(t, result.err, "an OrgHasFeature call left unmocked for this history would fail the workflow")
	row := stackRow(result.lastStatus)
	require.Nil(t, row, "a pre-upgrade history replay must not have a stack row")
	require.False(t, result.lastUpdateInput.RequireStackTemplate, "a pre-upgrade history replay must not require a stack template before locking")
}

// TestOrgFeatureOffRunsNoStackActivities covers: "Org feature off | No stack
// work, StackTemplateID unset, and the lock activity gets
// RequireStackTemplate false". OrgHasFeature is mocked to return false for
// app-branch-stack-templates; none of the stack activities are mocked, so if
// Execute called any of them unregistered the workflow would error.
func TestOrgFeatureOffRunsNoStackActivities(t *testing.T) {
	run := &app.AppBranchRun{AppConfigID: "config-1"}
	appConfig := &app.AppConfig{ID: "config-1", OrgID: "org-1"}

	result := runStackTest(t, run, appConfig, func(env *testsuite.TestWorkflowEnvironment) {
		env.OnActivity(orgHasFeature, mock.Anything, mock.MatchedBy(func(req branchactivities.OrgHasFeatureRequest) bool {
			return req.Feature == string(app.OrgFeatureAppBranchStackTemplates)
		})).Return(false, nil).Once()
	})

	require.NoError(t, result.err)
	row := stackRow(result.lastStatus)
	require.Nil(t, row, "the org feature being off must not produce a stack row")
	require.False(t, result.lastUpdateInput.RequireStackTemplate, "UpdateAppBranchRunBuildsCompleted must get RequireStackTemplate false when the org feature is off")
}
