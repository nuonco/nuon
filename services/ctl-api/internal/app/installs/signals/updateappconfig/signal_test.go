package updateappconfig

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	sharedactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/activities"
)

func TestUpdateAppConfig_Migration(t *testing.T) {
	tests := map[string]struct {
		installAppConfigID string
		newAppConfigID     string
		migrateErr         error
		wantMigrateCalls   int
		wantMigrateOld     string
		wantMigrateNew     string
		wantUpdateCalls    int
		wantEnqueue        bool
		wantEnqueueAfter   bool
		wantErr            bool
		wantErrContains    string
	}{
		"migrates_before_enqueue": {
			installAppConfigID: "cfg-old",
			newAppConfigID:     "cfg-new",
			wantMigrateCalls:   1,
			wantMigrateOld:     "cfg-old",
			wantMigrateNew:     "cfg-new",
			wantUpdateCalls:    1,
			wantEnqueue:        true,
			wantEnqueueAfter:   true,
		},
		"migration_failure_fails_signal": {
			installAppConfigID: "cfg-old",
			newAppConfigID:     "cfg-new",
			migrateErr:         temporal.NewNonRetryableApplicationError("migrate failed", "TEST", nil),
			wantMigrateCalls:   1,
			wantMigrateOld:     "cfg-old",
			wantMigrateNew:     "cfg-new",
			wantUpdateCalls:    0,
			wantEnqueue:        false,
			wantErr:            true,
			wantErrContains:    "migrate install inputs",
		},
		"same_config_skips_migration": {
			installAppConfigID: "cfg-same",
			newAppConfigID:     "cfg-same",
			wantMigrateCalls:   0,
			wantUpdateCalls:    1,
			wantEnqueue:        true,
		},
		"empty_old_config_skips_migration": {
			installAppConfigID: "",
			newAppConfigID:     "cfg-new",
			wantMigrateCalls:   0,
			wantUpdateCalls:    1,
			wantEnqueue:        true,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var ts testsuite.WorkflowTestSuite
			env := ts.NewTestWorkflowEnvironment()
			env.SetWorkerOptions(worker.Options{DeadlockDetectionTimeout: time.Minute})

			var started []string
			var migrateInput activities.MigrateInstallInputsInput
			var decodeErr error
			env.SetOnActivityStartedListener(func(info *activity.Info, _ context.Context, args converter.EncodedValues) {
				started = append(started, info.ActivityType.Name)
				if info.ActivityType.Name == "MigrateInstallInputs" {
					decodeErr = args.Get(&migrateInput)
				}
			})

			env.OnActivity((*activities.Activities).Get, mock.Anything, mock.Anything, mock.Anything).
				Return(&app.Install{ID: "inst-1", AppConfigID: tt.installAppConfigID}, nil)
			env.OnActivity((*activities.Activities).ComputeInstallConfigDiff, mock.Anything, mock.Anything, mock.Anything).
				Return(&activities.ComputeInstallConfigDiffOutput{Diff: &app.InstallConfigDiff{}}, nil)
			env.OnActivity((*activities.Activities).UpdateInstallAppConfigID, mock.Anything, mock.Anything, mock.Anything).
				Return(nil)
			env.OnActivity((*activities.Activities).ReconcileInstallComponents, mock.Anything, mock.Anything, mock.Anything).
				Return(nil)
			env.OnActivity((*activities.Activities).ReconcileInstallActions, mock.Anything, mock.Anything, mock.Anything).
				Return(nil)
			env.OnActivity((*activities.Activities).ReconcileInstallRunbooks, mock.Anything, mock.Anything, mock.Anything).
				Return(nil)
			env.OnActivity((*activities.Activities).MigrateInstallRoles, mock.Anything, mock.Anything, mock.Anything).
				Return(nil)
			env.OnActivity((*activities.Activities).MigrateInstallRunnerConfig, mock.Anything, mock.Anything, mock.Anything).
				Return(nil)
			env.OnActivity((*activities.Activities).MigrateInstallInputs, mock.Anything, mock.Anything, mock.Anything).
				Return(tt.migrateErr)
			env.OnActivity((*sharedactivities.Activities).EnqueueSignalToOwner, mock.Anything, mock.Anything, mock.Anything).
				Return(&sharedactivities.EnqueueSignalToOwnerResponse{}, nil)

			sig := &Signal{
				InstallID:      "inst-1",
				NewAppConfigID: tt.newAppConfigID,
				// AppBranchRunID skips CreateInstallAppConfigVersion, which is not under test.
				AppBranchRunID: "run-1",
			}
			env.ExecuteWorkflow(func(ctx workflow.Context) error {
				return sig.Execute(ctx)
			})

			if tt.wantErr {
				require.Error(t, env.GetWorkflowError())
				if tt.wantErrContains != "" {
					require.ErrorContains(t, env.GetWorkflowError(), tt.wantErrContains)
				}
			} else {
				require.NoError(t, env.GetWorkflowError())
			}

			migrateCalls := 0
			updateCalls := 0
			enqueueCalls := 0
			migrateIdx, updateIdx, enqueueIdx := -1, -1, -1
			for i, name := range started {
				switch name {
				case "MigrateInstallInputs":
					migrateCalls++
					migrateIdx = i
				case "UpdateInstallAppConfigID":
					updateCalls++
					updateIdx = i
				case "EnqueueSignalToOwner":
					enqueueCalls++
					enqueueIdx = i
				}
			}

			require.Equal(t, tt.wantMigrateCalls, migrateCalls, "migrate install inputs calls")
			if tt.wantMigrateCalls > 0 {
				require.NoError(t, decodeErr, "decode migrate install inputs input")
				require.Equal(t, tt.wantMigrateOld, migrateInput.OldAppConfigID, "migrate old app config id")
				require.Equal(t, tt.wantMigrateNew, migrateInput.NewAppConfigID, "migrate new app config id")
			}

			require.Equal(t, tt.wantUpdateCalls, updateCalls, "update install app config id calls")

			if tt.wantEnqueue {
				require.Equal(t, 1, enqueueCalls, "appconfigupdated enqueue calls")
			} else {
				require.Equal(t, 0, enqueueCalls, "appconfigupdated enqueue calls")
			}

			if tt.wantEnqueueAfter {
				require.Greater(t, enqueueIdx, migrateIdx, "enqueue must happen after migration")
				require.Less(t, migrateIdx, updateIdx, "migration must start before update app config id")
				require.Less(t, updateIdx, enqueueIdx, "update app config id must start before enqueue")
			}
		})
	}
}
