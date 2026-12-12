package appconfigupdated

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

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	emitterclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/emitter/client"
)

func TestAppConfigUpdated_DoesNotMigrate(t *testing.T) {
	tests := map[string]struct {
		oldAppConfigID     string
		currentAppConfigID string
	}{
		"old_differs_from_current": {
			oldAppConfigID:     "cfg-old",
			currentAppConfigID: "cfg-new",
		},
		"old_empty": {
			oldAppConfigID:     "",
			currentAppConfigID: "cfg-new",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var ts testsuite.WorkflowTestSuite
			env := ts.NewTestWorkflowEnvironment()
			env.SetWorkerOptions(worker.Options{DeadlockDetectionTimeout: time.Minute})

			var started []string
			env.SetOnActivityStartedListener(func(info *activity.Info, _ context.Context, _ converter.EncodedValues) {
				started = append(started, info.ActivityType.Name)
			})

			// Migration is mocked so that, if the signal still calls it, the call is recorded.
			env.OnActivity((*activities.Activities).MigrateInstallInputs, mock.Anything, mock.Anything, mock.Anything).
				Return(nil)

			env.OnActivity((*activities.Activities).Get, mock.Anything, mock.Anything, mock.Anything).
				Return(&app.Install{ID: "inst-1", AppConfigID: tt.currentAppConfigID}, nil)
			env.OnActivity((*activities.Activities).ApplyAppDefaultLabels, mock.Anything, mock.Anything, mock.Anything).
				Return(nil)
			env.OnActivity((*activities.Activities).RenderInstallLabels, mock.Anything, mock.Anything, mock.Anything).
				Return(nil)
			env.OnActivity((*activities.Activities).GetInstallSignalsQueue, mock.Anything, mock.Anything, mock.Anything).
				Return(&app.Queue{ID: "q-signals"}, nil)
			env.OnActivity((*activities.Activities).GetInstallActionCronSignalsQueue, mock.Anything, mock.Anything, mock.Anything).
				Return(&app.Queue{ID: "q-action-cron"}, nil)
			env.OnActivity((*activities.Activities).GetInstallDriftCronSignalsQueue, mock.Anything, mock.Anything, mock.Anything).
				Return(&app.Queue{ID: "q-drift-cron"}, nil)
			env.OnActivity((*activities.Activities).GetAppConfig, mock.Anything, mock.Anything, mock.Anything).
				Return(&app.AppConfig{ID: tt.currentAppConfigID}, nil)
			env.RegisterActivity(&emitterclient.Client{})
			env.OnActivity("GetEmittersByQueueID", mock.Anything, mock.Anything).
				Return([]app.QueueEmitter{}, nil)
			env.OnActivity((*activities.Activities).GetRegistryRetentionMode, mock.Anything, mock.Anything, mock.Anything).
				Return(&activities.GetRegistryRetentionModeResponse{Mode: config.RegistryRetentionModeOff}, nil)
			env.OnActivity((*activities.Activities).GetInstallRegistryPruneQueue, mock.Anything, mock.Anything, mock.Anything).
				Return(&activities.GetInstallRegistryPruneQueueResponse{}, nil)
			env.OnActivity((*activities.Activities).GetActionWorkflows, mock.Anything, mock.Anything, mock.Anything).
				Return([]*app.InstallActionWorkflow{}, nil)
			env.OnActivity((*activities.Activities).GetInstallComponents, mock.Anything, mock.Anything, mock.Anything).
				Return([]app.InstallComponent{}, nil)
			env.OnActivity((*activities.Activities).GetInstallRunbookCrons, mock.Anything, mock.Anything, mock.Anything).
				Return([]activities.InstallRunbookCron{}, nil)

			sig := &Signal{
				InstallID:      "inst-1",
				OldAppConfigID: tt.oldAppConfigID,
			}
			env.ExecuteWorkflow(func(ctx workflow.Context) error {
				return sig.Execute(ctx)
			})

			require.NoError(t, env.GetWorkflowError())
			for _, activityName := range started {
				require.NotEqual(t, "MigrateInstallInputs", activityName, "appconfigupdated must not migrate install inputs")
			}
		})
	}
}
