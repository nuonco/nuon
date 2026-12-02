package v2

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func TestRunbookStepWorkflow(t *testing.T) {
	workflow := &app.Workflow{}

	planOnly := runbookStepWorkflow(workflow, &app.RunbookStepConfig{
		Type:     app.RunbookStepTypeComponentDeploy,
		PlanOnly: true,
	})
	require.True(t, planOnly.PlanOnly)
	require.False(t, workflow.PlanOnly)

	nextStep := runbookStepWorkflow(workflow, &app.RunbookStepConfig{Type: app.RunbookStepTypeComponentDeploy})
	require.False(t, nextStep.PlanOnly)

	sandbox := runbookStepWorkflow(workflow, &app.RunbookStepConfig{
		Type:     app.RunbookStepTypeSandboxReprovision,
		PlanOnly: true,
	})
	require.True(t, sandbox.PlanOnly)
	require.False(t, workflow.PlanOnly)

	action := runbookStepWorkflow(workflow, &app.RunbookStepConfig{
		Type:     app.RunbookStepTypeAction,
		PlanOnly: true,
	})
	require.False(t, action.PlanOnly)
}

func TestRunbookComponentLifecycleSteps_Disabled(t *testing.T) {
	comp := &app.Component{ID: "cmp"}

	steps, err := runbookComponentLifecycleSteps(nil, nil, comp, app.ActionWorkflowTriggerTypePreDeployComponent)
	require.NoError(t, err)
	require.Empty(t, steps)

	planOnly := &genCtx{flw: &app.Workflow{PlanOnly: true}}
	steps, err = runbookComponentLifecycleSteps(nil, planOnly, comp, app.ActionWorkflowTriggerTypePostDeployComponent)
	require.NoError(t, err)
	require.Empty(t, steps)

	steps, err = runbookComponentActionImageSyncSteps(nil, planOnly, comp, app.ActionWorkflowTriggerTypePreDeployComponent)
	require.NoError(t, err)
	require.Empty(t, steps)
}

func TestSelectRunbookActionWorkflows(t *testing.T) {
	installed := []*app.InstallActionWorkflow{
		{ID: "iaw1", ActionWorkflowID: "aw1"},
		{ID: "iaw2", ActionWorkflowID: "aw2"},
	}

	all, err := selectRunbookActionWorkflows(installed, nil)
	require.NoError(t, err)
	require.Len(t, all, 2)

	targets := &app.InstallExecutionTargets{Actions: map[string]app.RunbookActionTarget{
		"aw1": {InstallActionWorkflowID: "iaw1"},
	}}
	selected, err := selectRunbookActionWorkflows(installed, targets)
	require.NoError(t, err)
	require.Len(t, selected, 1)
	require.Equal(t, "iaw1", selected[0].ID)

	targets.Actions["aw3"] = app.RunbookActionTarget{InstallActionWorkflowID: "iaw3"}
	_, err = selectRunbookActionWorkflows(installed, targets)
	require.Error(t, err)
}
