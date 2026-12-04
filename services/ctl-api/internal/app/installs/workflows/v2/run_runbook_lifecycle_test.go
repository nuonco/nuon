package v2

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/nuonco/nuon/pkg/generics"
	dataconverter "github.com/nuonco/nuon/pkg/temporal/dataconverter"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
)

const (
	runbookInstallID   = "ins_example"
	runbookAppConfigID = "cfg_example"
	runbookConfigID    = "rbc_example"
	runbookComponentID = "cmp_api"
	runbookActionName  = "acme"
)

func TestRunbookLifecycleStepOrder(t *testing.T) {
	t.Run("component deploy brackets plan and apply", func(t *testing.T) {
		result := executeRunbook(t, runbookStep(app.RunbookStepTypeComponentDeploy, "deploy", true, false))

		requireStepOrder(t, result.Steps,
			runbookActionName+" Action Run (pre-deploy-component)",
			"sync and plan deploy/api",
			"apply deploy/api",
			runbookActionName+" Action Run (post-deploy-component)",
		)
		steps := stepsByName(result.Steps)
		pre := steps[runbookActionName+" Action Run (pre-deploy-component)"]
		plan := steps["sync and plan deploy/api"]
		apply := steps["apply deploy/api"]
		post := steps[runbookActionName+" Action Run (post-deploy-component)"]
		require.Equal(t, pre.GroupIdx, plan.GroupIdx)
		require.Equal(t, plan.GroupIdx, apply.GroupIdx)
		require.Equal(t, apply.GroupIdx, post.GroupIdx)
	})

	t.Run("plan only component deploy skips lifecycle actions and apply", func(t *testing.T) {
		result := executeRunbook(t, runbookStep(app.RunbookStepTypeComponentDeploy, "deploy", true, true))

		requireStepOrder(t, result.Steps, "sync and plan deploy/api")
		requireAbsentSteps(t, result.Steps,
			"apply deploy/api",
			runbookActionName+" Action Run (pre-deploy-component)",
			runbookActionName+" Action Run (post-deploy-component)",
		)
	})

	t.Run("component tear down brackets plan and apply", func(t *testing.T) {
		result := executeRunbook(t, runbookStep(app.RunbookStepTypeComponentTearDown, "teardown", true, false))

		requireStepOrder(t, result.Steps,
			runbookActionName+" Action Run (pre-teardown-component)",
			"sync and plan tear down teardown/api",
			"apply tear down teardown/api",
			runbookActionName+" Action Run (post-teardown-component)",
		)
	})

	t.Run("sandbox reprovision bookends the component redeploy", func(t *testing.T) {
		result := executeRunbook(t, runbookStep(app.RunbookStepTypeSandboxReprovision, "reprovision", true, false))

		requireStepOrder(t, result.Steps,
			runbookActionName+" Action Run (pre-reprovision-sandbox)",
			"sandbox reprovision plan: reprovision",
			"sandbox reprovision apply: reprovision",
			app.RunnerHealthyStepName,
			runbookActionName+" Action Run (pre-deploy-all-components)",
			runbookActionName+" Action Run (pre-deploy-component)",
			"sync and plan api",
			"apply api",
			runbookActionName+" Action Run (post-deploy-component)",
			runbookActionName+" Action Run (post-deploy-all-components)",
			runbookActionName+" Action Run (post-reprovision-sandbox)",
		)
		requireAbsentSteps(t, result.Steps,
			"sync secrets",
			"reprovision sandbox dns if enabled",
			runbookActionName+" Action Run (pre-secrets-sync)",
			runbookActionName+" Action Run (post-secrets-sync)",
		)
		steps := stepsByName(result.Steps)
		require.Less(t, steps[runbookActionName+" Action Run (pre-reprovision-sandbox)"].GroupIdx, steps["sandbox reprovision plan: reprovision"].GroupIdx)
		require.Equal(t, steps["sandbox reprovision plan: reprovision"].GroupIdx, steps["sandbox reprovision apply: reprovision"].GroupIdx)
		require.Less(t, steps["sandbox reprovision apply: reprovision"].GroupIdx, steps[runbookActionName+" Action Run (post-reprovision-sandbox)"].GroupIdx)
	})

	t.Run("sandbox reprovision redeploy runs component lifecycle without the flag", func(t *testing.T) {
		result := executeRunbook(t, runbookStep(app.RunbookStepTypeSandboxReprovision, "reprovision", false, false))

		requireStepOrder(t, result.Steps,
			"sandbox reprovision plan: reprovision",
			"sandbox reprovision apply: reprovision",
			app.RunnerHealthyStepName,
			runbookActionName+" Action Run (pre-deploy-all-components)",
			runbookActionName+" Action Run (pre-deploy-component)",
			"sync and plan api",
			"apply api",
			runbookActionName+" Action Run (post-deploy-component)",
			runbookActionName+" Action Run (post-deploy-all-components)",
		)
		requireAbsentSteps(t, result.Steps,
			runbookActionName+" Action Run (pre-reprovision-sandbox)",
			runbookActionName+" Action Run (post-reprovision-sandbox)",
		)
	})

	t.Run("sandbox deprovision brackets plan and apply", func(t *testing.T) {
		result := executeRunbook(t, runbookStep(app.RunbookStepTypeSandboxDeprovision, "deprovision", true, false))

		requireStepOrder(t, result.Steps,
			runbookActionName+" Action Run (pre-deprovision-sandbox)",
			"sandbox deprovision plan: deprovision",
			"sandbox deprovision apply: deprovision",
			runbookActionName+" Action Run (post-deprovision-sandbox)",
		)
		requireAbsentSteps(t, result.Steps,
			app.RunnerHealthyStepName,
			"sync and plan api",
			"apply api",
		)
	})
}

func runbookStep(stepType app.RunbookStepType, name string, lifecycle, planOnly bool) app.RunbookStepConfig {
	return app.RunbookStepConfig{
		ID:                  "stp_example",
		Name:                name,
		Type:                stepType,
		ComponentName:       "api",
		RunLifecycleActions: lifecycle,
		PlanOnly:            planOnly,
	}
}

func requireAbsentSteps(t *testing.T, steps []*app.WorkflowStep, names ...string) {
	t.Helper()
	got := make([]string, 0, len(steps))
	for _, step := range steps {
		got = append(got, step.Name)
	}
	for _, name := range names {
		require.NotContains(t, got, name)
	}
}

func executeRunbook(t *testing.T, step app.RunbookStepConfig) *app.GenerateStepsResult {
	t.Helper()

	var workflowSuite testsuite.WorkflowTestSuite
	env := workflowSuite.NewTestWorkflowEnvironment()
	env.SetDataConverter(converter.NewCompositeDataConverter(
		converter.NewNilPayloadConverter(),
		converter.NewByteSlicePayloadConverter(),
		dataconverter.NewJSONConverter(),
	))
	env.SetWorkerOptions(worker.Options{DeadlockDetectionTimeout: time.Minute})

	a := &activities.Activities{}
	for name, fn := range map[string]any{
		"Get":                                  a.Get,
		"GetRunbookConfigByID":                 a.GetRunbookConfigByID,
		"GetRunbookStepSelections":             a.GetRunbookStepSelections,
		"GetAppConfig":                         a.GetAppConfig,
		"GetActionWorkflows":                   a.GetActionWorkflows,
		"GetComponentByName":                   a.GetComponentByName,
		"GetComponent":                         a.GetComponent,
		"GetInstallComponent":                  a.GetInstallComponent,
		"GetInstallSandbox":                    a.GetInstallSandbox,
		"GetAppGraph":                          a.GetAppGraph,
		"GetInstallComponentsBatch":            a.GetInstallComponentsBatch,
		"GetComponentBuildForConfigConnection": a.GetComponentBuildForConfigConnection,
	} {
		env.RegisterActivityWithOptions(fn, activity.RegisterOptions{Name: name})
	}

	component := &app.Component{ID: runbookComponentID, Name: "api", Type: app.ComponentTypeTerraformModule}
	env.OnActivity("GetRunbookConfigByID", mock.Anything, mock.Anything).Return(&app.RunbookConfig{
		ID:          runbookConfigID,
		AppConfigID: runbookAppConfigID,
		Steps:       []app.RunbookStepConfig{step},
	}, nil)
	env.OnActivity("GetRunbookStepSelections", mock.Anything, mock.Anything).Return([]app.RunbookStepSelection{}, nil)
	env.OnActivity("Get", mock.Anything, mock.Anything).Return(&app.Install{
		ID:          runbookInstallID,
		AppConfigID: runbookAppConfigID,
	}, nil)
	env.OnActivity("GetAppConfig", mock.Anything, mock.Anything).Return(runbookLifecycleAppConfig(), nil)
	env.OnActivity("GetActionWorkflows", mock.Anything, mock.Anything).Return(runbookLifecycleActions(), nil).Maybe()
	env.OnActivity("GetComponentByName", mock.Anything, mock.Anything).Return(component, nil).Maybe()
	env.OnActivity("GetComponent", mock.Anything, mock.Anything).Return(component, nil).Maybe()
	env.OnActivity("GetInstallComponent", mock.Anything, mock.Anything).Return(&app.InstallComponent{
		ID:          "ic_api",
		InstallID:   runbookInstallID,
		ComponentID: runbookComponentID,
	}, nil).Maybe()
	env.OnActivity("GetInstallSandbox", mock.Anything, mock.Anything).Return(&app.InstallSandbox{
		ID:        "sbox_example",
		InstallID: runbookInstallID,
	}, nil).Maybe()
	env.OnActivity("GetAppGraph", mock.Anything, mock.Anything).Return([]string{runbookComponentID}, nil).Maybe()
	env.OnActivity("GetInstallComponentsBatch", mock.Anything, mock.Anything).Return(map[string]*app.InstallComponent{
		runbookComponentID: {ID: "ic_api", InstallID: runbookInstallID, ComponentID: runbookComponentID},
	}, nil).Maybe()
	env.OnActivity("GetComponentBuildForConfigConnection", mock.Anything, mock.Anything).Return(&app.ComponentBuild{ID: "bld_api"}, nil).Maybe()

	env.ExecuteWorkflow(RunRunbook, &app.Workflow{
		ID:        "flw_example",
		OwnerID:   runbookInstallID,
		OwnerType: "installs",
		Metadata: pgtype.Hstore{
			"runbook_config_id": generics.ToPtr(runbookConfigID),
		},
	})

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())

	var result app.GenerateStepsResult
	require.NoError(t, env.GetWorkflowResult(&result))
	return &result
}

func runbookLifecycleAppConfig() *app.AppConfig {
	return &app.AppConfig{
		ID: runbookAppConfigID,
		ComponentConfigConnections: []app.ComponentConfigConnection{
			{
				ID:          "ccc_api",
				AppConfigID: runbookAppConfigID,
				ComponentID: runbookComponentID,
				Type:        app.ComponentTypeTerraformModule,
				Component: app.Component{
					ID:   runbookComponentID,
					Name: "api",
					Type: app.ComponentTypeTerraformModule,
				},
			},
		},
		ActionWorkflowConfigs: []app.ActionWorkflowConfig{
			{
				ID:               "awc_example",
				ActionWorkflowID: "aw_example",
				Triggers: []app.ActionWorkflowTriggerConfig{
					{Type: app.ActionWorkflowTriggerTypePreDeployComponent, ComponentID: generics.NewNullString(runbookComponentID)},
					{Type: app.ActionWorkflowTriggerTypePostDeployComponent, ComponentID: generics.NewNullString(runbookComponentID)},
					{Type: app.ActionWorkflowTriggerTypePreTeardownComponent, ComponentID: generics.NewNullString(runbookComponentID)},
					{Type: app.ActionWorkflowTriggerTypePostTeardownComponent, ComponentID: generics.NewNullString(runbookComponentID)},
					{Type: app.ActionWorkflowTriggerTypePreDeployAllComponents},
					{Type: app.ActionWorkflowTriggerTypePostDeployAllComponents},
					{Type: app.ActionWorkflowTriggerTypePreReprovisionSandbox},
					{Type: app.ActionWorkflowTriggerTypePostReprovisionSandbox},
					{Type: app.ActionWorkflowTriggerTypePreDeprovisionSandbox},
					{Type: app.ActionWorkflowTriggerTypePostDeprovisionSandbox},
					{Type: app.ActionWorkflowTriggerTypePreSecretsSync},
					{Type: app.ActionWorkflowTriggerTypePostSecretsSync},
				},
			},
		},
	}
}

func runbookLifecycleActions() []*app.InstallActionWorkflow {
	return []*app.InstallActionWorkflow{
		{
			ID:               "iaw_example",
			ActionWorkflowID: "aw_example",
			ActionWorkflow: app.ActionWorkflow{
				ID:   "aw_example",
				Name: runbookActionName,
			},
		},
	}
}
