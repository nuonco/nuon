package v2

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/executeactionworkflow"
)

type noopWorkflowContext struct{ workflow.Context }

func (noopWorkflowContext) Value(any) any { return nil }

func TestRunbookStepWorkflow(t *testing.T) {
	flw := &app.Workflow{}

	planOnly := runbookStepWorkflow(flw, &app.RunbookStepConfig{
		Type:     app.RunbookStepTypeComponentDeploy,
		PlanOnly: true,
	})
	require.True(t, planOnly.PlanOnly)
	require.False(t, flw.PlanOnly)

	nextStep := runbookStepWorkflow(flw, &app.RunbookStepConfig{Type: app.RunbookStepTypeComponentDeploy})
	require.False(t, nextStep.PlanOnly)

	sandbox := runbookStepWorkflow(flw, &app.RunbookStepConfig{
		Type:     app.RunbookStepTypeSandboxReprovision,
		PlanOnly: true,
	})
	require.True(t, sandbox.PlanOnly)
	require.False(t, flw.PlanOnly)

	action := runbookStepWorkflow(flw, &app.RunbookStepConfig{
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

func runbookLifecycleGenCtx(planOnly bool) *genCtx {
	appCfg := &app.AppConfig{
		ID: "cfg_example",
		ComponentConfigConnections: []app.ComponentConfigConnection{
			{ID: "ccc_api", ComponentID: "cmp_api", Type: app.ComponentTypeTerraformModule, Component: app.Component{ID: "cmp_api", Name: "api"}},
			{ID: "ccc_web", ComponentID: "cmp_web", Type: app.ComponentTypeTerraformModule, Component: app.Component{ID: "cmp_web", Name: "web"}},
		},
		ActionWorkflowConfigs: []app.ActionWorkflowConfig{
			{
				ID:               "awc_pre",
				ActionWorkflowID: "aw_pre",
				Triggers: []app.ActionWorkflowTriggerConfig{
					{Type: app.ActionWorkflowTriggerTypePreDeployComponent, ComponentID: generics.NewNullString("cmp_api")},
					{Type: app.ActionWorkflowTriggerTypePreTeardownComponent, ComponentID: generics.NewNullString("cmp_api")},
					{Type: app.ActionWorkflowTriggerTypePreReprovisionSandbox},
					{Type: app.ActionWorkflowTriggerTypePreDeprovisionSandbox},
				},
			},
			{
				ID:               "awc_post",
				ActionWorkflowID: "aw_post",
				Triggers: []app.ActionWorkflowTriggerConfig{
					{Type: app.ActionWorkflowTriggerTypePostDeployComponent, ComponentID: generics.NewNullString("cmp_api")},
					{Type: app.ActionWorkflowTriggerTypePostTeardownComponent, ComponentID: generics.NewNullString("cmp_api")},
					{Type: app.ActionWorkflowTriggerTypePostReprovisionSandbox},
					{Type: app.ActionWorkflowTriggerTypePostDeprovisionSandbox},
				},
			},
			{
				ID:               "awc_web",
				ActionWorkflowID: "aw_web",
				Triggers: []app.ActionWorkflowTriggerConfig{
					{Type: app.ActionWorkflowTriggerTypePreDeployComponent, ComponentID: generics.NewNullString("cmp_web")},
				},
			},
		},
	}
	awData := []*app.InstallActionWorkflow{
		{ID: "iaw_pre", ActionWorkflowID: "aw_pre", ActionWorkflow: app.ActionWorkflow{ID: "aw_pre", Name: "acme-pre"}},
		{ID: "iaw_post", ActionWorkflowID: "aw_post", ActionWorkflow: app.ActionWorkflow{ID: "aw_post", Name: "acme-post"}},
		{ID: "iaw_web", ActionWorkflowID: "aw_web", ActionWorkflow: app.ActionWorkflow{ID: "aw_web", Name: "acme-web"}},
	}

	flw := &app.Workflow{ID: "flw_example", PlanOnly: planOnly}
	sg := newStepGroup(flw)
	sg.nextGroup()
	return newGenCtx(sg, flw, "ins_example", appCfg, awData)
}

func requireLifecycleStep(t *testing.T, step *app.WorkflowStep, name string, groupIdx int, trigger app.ActionWorkflowTriggerType) {
	t.Helper()
	require.Equal(t, name, step.Name)
	require.Equal(t, groupIdx, step.GroupIdx)

	sig, ok := step.QueueSignal.Signal.(*executeactionworkflow.Signal)
	require.True(t, ok)
	require.Equal(t, trigger, sig.Signal.TriggerType)
}

func TestRunbookComponentLifecycleSteps(t *testing.T) {
	tests := map[string]struct {
		planOnly  bool
		disabled  bool
		component string
		trigger   app.ActionWorkflowTriggerType
		want      []string
	}{
		"pre deploy runs the pre action": {
			component: "cmp_api",
			trigger:   app.ActionWorkflowTriggerTypePreDeployComponent,
			want:      []string{"acme-pre Action Run (pre-deploy-component)"},
		},
		"post deploy runs the post action": {
			component: "cmp_api",
			trigger:   app.ActionWorkflowTriggerTypePostDeployComponent,
			want:      []string{"acme-post Action Run (post-deploy-component)"},
		},
		"pre tear down runs the pre action": {
			component: "cmp_api",
			trigger:   app.ActionWorkflowTriggerTypePreTeardownComponent,
			want:      []string{"acme-pre Action Run (pre-teardown-component)"},
		},
		"post tear down runs the post action": {
			component: "cmp_api",
			trigger:   app.ActionWorkflowTriggerTypePostTeardownComponent,
			want:      []string{"acme-post Action Run (post-teardown-component)"},
		},
		"actions scoped to another component are not run": {
			component: "cmp_web",
			trigger:   app.ActionWorkflowTriggerTypePostDeployComponent,
			want:      nil,
		},
		"only the component's own action is run": {
			component: "cmp_web",
			trigger:   app.ActionWorkflowTriggerTypePreDeployComponent,
			want:      []string{"acme-web Action Run (pre-deploy-component)"},
		},
		"plan only emits nothing": {
			planOnly:  true,
			component: "cmp_api",
			trigger:   app.ActionWorkflowTriggerTypePreDeployComponent,
			want:      nil,
		},
		"flag off emits nothing": {
			disabled:  true,
			component: "cmp_api",
			trigger:   app.ActionWorkflowTriggerTypePreDeployComponent,
			want:      nil,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dg := runbookLifecycleGenCtx(tc.planOnly)
			lifecycle := dg
			if tc.disabled {
				lifecycle = nil
			}

			steps, err := runbookComponentLifecycleSteps(noopWorkflowContext{}, lifecycle, &app.Component{ID: tc.component}, tc.trigger)
			require.NoError(t, err)
			require.Len(t, steps, len(tc.want))
			for i, step := range steps {
				requireLifecycleStep(t, step, tc.want[i], dg.sg.idx, tc.trigger)
			}
		})
	}
}

func TestRunbookSandboxLifecycleTriggerSteps(t *testing.T) {
	tests := map[string]struct {
		trigger app.ActionWorkflowTriggerType
		want    []string
	}{
		"pre reprovision": {
			trigger: app.ActionWorkflowTriggerTypePreReprovisionSandbox,
			want:    []string{"acme-pre Action Run (pre-reprovision-sandbox)"},
		},
		"post reprovision": {
			trigger: app.ActionWorkflowTriggerTypePostReprovisionSandbox,
			want:    []string{"acme-post Action Run (post-reprovision-sandbox)"},
		},
		"pre deprovision": {
			trigger: app.ActionWorkflowTriggerTypePreDeprovisionSandbox,
			want:    []string{"acme-pre Action Run (pre-deprovision-sandbox)"},
		},
		"post deprovision": {
			trigger: app.ActionWorkflowTriggerTypePostDeprovisionSandbox,
			want:    []string{"acme-post Action Run (post-deprovision-sandbox)"},
		},
		"secrets sync actions are not configured": {
			trigger: app.ActionWorkflowTriggerTypePreSecretsSync,
			want:    nil,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dg := runbookLifecycleGenCtx(false)

			steps, err := getLifecycleActionsSteps(noopWorkflowContext{}, dg, tc.trigger)
			require.NoError(t, err)
			require.Len(t, steps, len(tc.want))
			for i, step := range steps {
				requireLifecycleStep(t, step, tc.want[i], dg.sg.idx, tc.trigger)
			}
		})
	}
}
