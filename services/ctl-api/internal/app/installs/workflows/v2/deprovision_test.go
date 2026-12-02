package v2

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
)

func TestDeprovisionSkipsNeverProvisionedSandboxBeforeDeletingManagedStack(t *testing.T) {
	var workflowSuite testsuite.WorkflowTestSuite
	env := workflowSuite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{DeadlockDetectionTimeout: time.Minute})

	a := &activities.Activities{}
	for name, fn := range map[string]any{
		"Get":                a.Get,
		"GetAppConfig":       a.GetAppConfig,
		"GetActionWorkflows": a.GetActionWorkflows,
		"GetAppGraph":        a.GetAppGraph,
		"GetInstallSandbox":  a.GetInstallSandbox,
		"GetInstallStack":    a.GetInstallStack,
	} {
		env.RegisterActivityWithOptions(fn, activity.RegisterOptions{Name: name})
	}

	connectionID := "con_example"
	env.OnActivity("Get", mock.Anything, mock.Anything).Return(&app.Install{
		ID:                "ins_example",
		AppConfigID:       "cfg_example",
		CloudConnectionID: &connectionID,
	}, nil)
	env.OnActivity("GetAppConfig", mock.Anything, mock.Anything).Return(&app.AppConfig{
		RunnerConfig: app.AppRunnerConfig{Type: app.AppRunnerTypeAWS},
	}, nil)
	env.OnActivity("GetActionWorkflows", mock.Anything, mock.Anything).Return([]*app.InstallActionWorkflow{}, nil)
	env.OnActivity("GetAppGraph", mock.Anything, mock.Anything).Return([]string{}, nil)
	env.OnActivity("GetInstallSandbox", mock.Anything, mock.Anything).Return(&app.InstallSandbox{
		ID:     "sbox_example",
		Status: app.InstallSandboxStatusQueued,
	}, nil)
	env.OnActivity("GetInstallStack", mock.Anything, mock.Anything).Return(&app.InstallStack{ID: "stk_example"}, nil)

	env.ExecuteWorkflow(Deprovision, &app.Workflow{
		ID: "flw_example",
		Metadata: pgtype.Hstore{
			"install_id": generics.ToPtr("ins_example"),
		},
	})

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())

	var result app.GenerateStepsResult
	require.NoError(t, env.GetWorkflowResult(&result))

	steps := make(map[string]*app.WorkflowStep, len(result.Steps))
	for _, step := range result.Steps {
		steps[step.Name] = step
	}
	require.Contains(t, steps, "deprovision sandbox")
	require.Contains(t, steps, "delete install stack")
	require.Equal(t, app.WorkflowStepExecutionTypeSkipped, steps["deprovision sandbox"].ExecutionType)
	require.Equal(t, "sandbox is not provisioned", generics.FromPtrStr(steps["deprovision sandbox"].Metadata["reason"]))
	require.Equal(t, app.WorkflowStepExecutionTypeUser, steps["delete install stack"].ExecutionType)
	require.Greater(t, steps["delete install stack"].GroupIdx, steps["deprovision sandbox"].GroupIdx)
	require.NotContains(t, steps, "deprovision sandbox plan")
	require.NotContains(t, steps, "deprovision sandbox apply")
}

func TestDeprovisionIncludesSandboxDeprovisionActionTriggers(t *testing.T) {
	actions, cfg := deprovisionLifecycleActions()
	result := executeDeprovision(t, app.InstallSandboxStatusActive, actions, cfg)

	requireStepOrder(t, result.Steps,
		"acme-cleanup Action Run (pre-deprovision)",
		"deprovision dns delegation",
		"acme-cleanup Action Run (pre-deprovision-sandbox)",
		"deprovision sandbox plan",
		"deprovision sandbox apply",
		"acme-cleanup Action Run (post-deprovision-sandbox)",
		"acme-cleanup Action Run (post-deprovision)",
		"delete install stack",
	)

	steps := stepsByName(result.Steps)
	require.Equal(t, steps["deprovision sandbox plan"].GroupIdx, steps["deprovision sandbox apply"].GroupIdx)
	require.Less(t, steps["acme-cleanup Action Run (pre-deprovision-sandbox)"].GroupIdx, steps["deprovision sandbox plan"].GroupIdx)
	require.Less(t, steps["deprovision sandbox apply"].GroupIdx, steps["acme-cleanup Action Run (post-deprovision-sandbox)"].GroupIdx)
	require.Less(t, steps["acme-cleanup Action Run (post-deprovision-sandbox)"].GroupIdx, steps["acme-cleanup Action Run (post-deprovision)"].GroupIdx)
	require.Less(t, steps["acme-cleanup Action Run (post-deprovision)"].GroupIdx, steps["delete install stack"].GroupIdx)

	for _, name := range []string{
		"acme-cleanup Action Run (pre-deprovision-sandbox)",
		"acme-cleanup Action Run (post-deprovision-sandbox)",
	} {
		require.True(t, steps[name].SkipOnFailure)
		require.Equal(t, app.WorkflowStepExecutionTypeSystem, steps[name].ExecutionType)
	}
}

func TestDeprovisionOmitsSandboxTriggersWhenSandboxIsNotDeprovisioned(t *testing.T) {
	actions, cfg := deprovisionLifecycleActions()
	result := executeDeprovision(t, app.InstallSandboxStatusQueued, actions, cfg)

	requireStepOrder(t, result.Steps,
		"acme-cleanup Action Run (pre-deprovision)",
		"deprovision sandbox",
		"acme-cleanup Action Run (post-deprovision)",
		"delete install stack",
	)

	names := make([]string, 0, len(result.Steps))
	for _, step := range result.Steps {
		names = append(names, step.Name)
	}
	require.NotContains(t, names, "acme-cleanup Action Run (pre-deprovision-sandbox)")
	require.NotContains(t, names, "acme-cleanup Action Run (post-deprovision-sandbox)")
	require.NotContains(t, names, "deprovision sandbox plan")
	require.NotContains(t, names, "deprovision sandbox apply")
}

func deprovisionLifecycleActions() ([]*app.InstallActionWorkflow, *app.AppConfig) {
	const actionWorkflowID = "aw_example"
	actions := []*app.InstallActionWorkflow{
		{
			ID:               "iaw_example",
			ActionWorkflowID: actionWorkflowID,
			ActionWorkflow: app.ActionWorkflow{
				ID:   actionWorkflowID,
				Name: "acme-cleanup",
			},
		},
	}
	cfg := &app.AppConfig{
		RunnerConfig: app.AppRunnerConfig{Type: app.AppRunnerTypeAWS},
		ActionWorkflowConfigs: []app.ActionWorkflowConfig{
			{
				ID:               "awc_example",
				ActionWorkflowID: actionWorkflowID,
				SkipOnFailure:    true,
				Triggers: []app.ActionWorkflowTriggerConfig{
					{Type: app.ActionWorkflowTriggerTypePreDeprovision},
					{Type: app.ActionWorkflowTriggerTypePostDeprovision},
					{Type: app.ActionWorkflowTriggerTypePreDeprovisionSandbox},
					{Type: app.ActionWorkflowTriggerTypePostDeprovisionSandbox},
				},
			},
		},
	}
	return actions, cfg
}

func executeDeprovision(t *testing.T, sandboxStatus app.InstallSandboxStatus, actions []*app.InstallActionWorkflow, cfg *app.AppConfig) *app.GenerateStepsResult {
	t.Helper()

	var workflowSuite testsuite.WorkflowTestSuite
	env := workflowSuite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{DeadlockDetectionTimeout: time.Minute})

	a := &activities.Activities{}
	for name, fn := range map[string]any{
		"Get":                a.Get,
		"GetAppConfig":       a.GetAppConfig,
		"GetActionWorkflows": a.GetActionWorkflows,
		"GetAppGraph":        a.GetAppGraph,
		"GetInstallSandbox":  a.GetInstallSandbox,
		"GetInstallStack":    a.GetInstallStack,
	} {
		env.RegisterActivityWithOptions(fn, activity.RegisterOptions{Name: name})
	}

	connectionID := "con_example"
	env.OnActivity("Get", mock.Anything, mock.Anything).Return(&app.Install{
		ID:                "ins_example",
		AppConfigID:       "cfg_example",
		CloudConnectionID: &connectionID,
	}, nil)
	env.OnActivity("GetAppConfig", mock.Anything, mock.Anything).Return(cfg, nil)
	env.OnActivity("GetActionWorkflows", mock.Anything, mock.Anything).Return(actions, nil)
	env.OnActivity("GetAppGraph", mock.Anything, mock.Anything).Return([]string{}, nil)
	env.OnActivity("GetInstallSandbox", mock.Anything, mock.Anything).Return(&app.InstallSandbox{
		ID:     "sbox_example",
		Status: sandboxStatus,
	}, nil)
	env.OnActivity("GetInstallStack", mock.Anything, mock.Anything).Return(&app.InstallStack{ID: "stk_example"}, nil)

	env.ExecuteWorkflow(Deprovision, &app.Workflow{
		ID: "flw_example",
		Metadata: pgtype.Hstore{
			"install_id": generics.ToPtr("ins_example"),
		},
	})

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())

	var result app.GenerateStepsResult
	require.NoError(t, env.GetWorkflowResult(&result))
	return &result
}

func stepsByName(steps []*app.WorkflowStep) map[string]*app.WorkflowStep {
	byName := make(map[string]*app.WorkflowStep, len(steps))
	for _, step := range steps {
		byName[step.Name] = step
	}
	return byName
}

func requireStepOrder(t *testing.T, steps []*app.WorkflowStep, names ...string) {
	t.Helper()
	index := make(map[string]int, len(steps))
	for i, step := range steps {
		if _, ok := index[step.Name]; !ok {
			index[step.Name] = i
		}
	}
	last := -1
	for _, name := range names {
		idx, ok := index[name]
		require.Truef(t, ok, "missing step %q", name)
		require.Greaterf(t, idx, last, "step %q is out of order", name)
		last = idx
	}
}
