package v2

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/pkg/config/refs"
	"github.com/nuonco/nuon/pkg/generics"
	dataconverter "github.com/nuonco/nuon/pkg/temporal/dataconverter"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	signaldb "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal/db"
)

func dagTestConfig() *app.AppConfig {
	cfg := &app.AppConfig{ID: "config"}
	for _, id := range []string{"a", "b", "c"} {
		cfg.ComponentConfigConnections = append(cfg.ComponentConfigConnections, app.ComponentConfigConnection{
			ID: "ccc-" + id, ComponentID: id, Type: app.ComponentTypeTerraformModule,
			Component: app.Component{ID: id, Name: id, Type: app.ComponentTypeTerraformModule},
		})
	}
	cfg.ComponentConfigConnections[2].Refs = []refs.Ref{{Type: refs.RefTypeComponents, Name: "a", Value: "url"}}
	return cfg
}

func TestComponentDeployLayersIncludesActionDependencies(t *testing.T) {
	for name, tc := range map[string]struct {
		action, cycle bool
		want          [][]string
	}{
		"output reference":  {want: [][]string{{"b", "a"}, {"c"}}},
		"action dependency": {action: true, want: [][]string{{"a"}, {"c", "b"}}},
		"action cycle":      {action: true, cycle: true},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := dagTestConfig()
			var actions []*app.InstallActionWorkflow
			if tc.action {
				actions = []*app.InstallActionWorkflow{{ActionWorkflowID: "action"}}
				cfg.ActionWorkflowConfigs = []app.ActionWorkflowConfig{{
					ActionWorkflowID:       "action",
					ComponentDependencyIDs: []string{"a"},
					Triggers:               []app.ActionWorkflowTriggerConfig{{Type: app.ActionWorkflowTriggerTypePreDeployComponent, ComponentID: generics.NewNullString("b")}},
				}}
			}
			if tc.cycle {
				cfg.ComponentConfigConnections[0].ComponentDependencyIDs = []string{"b"}
			}
			dg := newGenCtx(newStepGroup(&app.Workflow{}), &app.Workflow{}, "install", cfg, actions)
			layers, err := componentDeployGraph(dg).Layers([]string{"c", "b", "a"})
			if tc.cycle {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, layers)
		})
	}
}

func TestComponentDAGGenerationSafety(t *testing.T) {
	for name, tc := range map[string]struct {
		image, action, disabled bool
		deps                    [][]int
	}{
		"image sync precedes both consumers":             {image: true, deps: [][]int{{}, {1}, {1}}},
		"action leaves unrelated components independent": {action: true, deps: [][]int{{}, {}, {2}}},
		"disabled dependency cascades":                   {disabled: true, deps: [][]int{{}}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := dagTestConfig()
			var actions []*app.InstallActionWorkflow
			if tc.image {
				cfg.ComponentConfigConnections[0].Type = app.ComponentTypeExternalImage
				cfg.ComponentConfigConnections[0].Component.Type = app.ComponentTypeExternalImage
				cfg.ComponentConfigConnections[1].ComponentDependencyIDs = []string{"a"}
			}
			if tc.action {
				cfg.ActionWorkflowConfigs = []app.ActionWorkflowConfig{{ActionWorkflowID: "action", Triggers: []app.ActionWorkflowTriggerConfig{
					{Type: app.ActionWorkflowTriggerTypePreDeployComponent, ComponentID: generics.NewNullString("b")},
				}}}
				actions = []*app.InstallActionWorkflow{{ID: "install-action", ActionWorkflowID: "action", ActionWorkflow: app.ActionWorkflow{Name: "prepare"}}}
			}
			if tc.disabled {
				cfg.ComponentConfigConnections[0].Toggleable = generics.ToPtr(true)
				cfg.ComponentConfigConnections[0].DefaultEnabled = generics.ToPtr(false)
			}
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetDataConverter(converter.NewCompositeDataConverter(signaldb.NewPayloadConverter(), converter.NewNilPayloadConverter(), converter.NewByteSlicePayloadConverter(), dataconverter.NewJSONConverter()))
			acts := &activities.Activities{}
			env.OnActivity(acts.GetInstallComponentsBatch, mock.Anything, mock.Anything).Return(map[string]*app.InstallComponent{}, nil)
			env.OnActivity(acts.GetComponentBuildForConfigConnection, mock.Anything, mock.Anything).Return(&app.ComponentBuild{ID: "build"}, nil)
			env.ExecuteWorkflow(func(ctx workflow.Context) (*app.GenerateStepsResult, error) {
				flw := &app.Workflow{ID: "flow"}
				sg := newStepGroup(flw)
				dg := newGenCtx(sg, flw, "install", cfg, actions)
				steps, err := getComponentDAGDeploySteps(ctx, dg, []string{"b", "a", "c"})
				return sg.Result(steps), err
			})
			require.NoError(t, env.GetWorkflowError())
			var result app.GenerateStepsResult
			require.NoError(t, env.GetWorkflowResult(&result))
			var deps [][]int
			for _, group := range result.Groups {
				deps = append(deps, group.DependsOn)
				require.False(t, group.Parallel)
			}
			require.Equal(t, tc.deps, deps)
			var names []string
			for _, step := range result.Steps {
				names = append(names, step.Name)
			}
			if tc.image {
				require.Equal(t, []string{"sync a", "sync and plan b", "apply b", "sync and plan c", "apply c"}, names)
			}
			if tc.action {
				require.Contains(t, names[0], "prepare Action Run")
			}
			if tc.disabled {
				require.Equal(t, []string{"sync and plan b", "apply b"}, names)
			}
		})
	}
}

func TestDeployAllComponentsDAGGeneration(t *testing.T) {
	for name, tc := range map[string]struct{ enabled, planOnly, legacy bool }{
		"opt in": {enabled: true}, "flag off": {}, "plan only": {enabled: true, planOnly: true}, "legacy history": {enabled: true, legacy: true},
	} {
		t.Run(name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetDataConverter(converter.NewCompositeDataConverter(
				signaldb.NewPayloadConverter(), converter.NewNilPayloadConverter(),
				converter.NewByteSlicePayloadConverter(), dataconverter.NewJSONConverter(),
			))
			acts := &activities.Activities{}
			env.OnActivity(acts.Get, mock.Anything, activities.GetRequest{InstallID: "install"}).Return(&app.Install{ID: "install", OrgID: "org", AppConfigID: "config"}, nil)
			env.OnActivity(acts.GetAppConfig, mock.Anything, mock.Anything).Return(dagTestConfig(), nil)
			env.OnActivity(acts.GetActionWorkflows, mock.Anything, mock.Anything).Return([]*app.InstallActionWorkflow{}, nil)
			env.OnActivity(acts.GetAppGraph, mock.Anything, activities.GetAppGraphRequest{InstallID: "install", AppConfigID: "config"}).Return([]string{"b", "a", "c"}, nil)
			env.OnActivity(acts.GetInstallComponentsBatch, mock.Anything, mock.Anything).Return(map[string]*app.InstallComponent{}, nil)
			env.OnActivity(acts.GetComponentBuildForConfigConnection, mock.Anything, mock.Anything).Return(&app.ComponentBuild{ID: "build"}, nil)
			if tc.legacy {
				env.OnGetVersion("component-deploy-waves-v1", workflow.DefaultVersion, 1).Return(workflow.DefaultVersion)
			} else if !tc.planOnly {
				env.OnActivity(acts.HasOrgFeature, mock.Anything, activities.HasOrgFeatureRequest{OrgID: "org", Feature: string(app.OrgFeatureComponentDeployWaves)}).Return(tc.enabled, nil).Once()
			}
			env.ExecuteWorkflow(DeployAllComponents, &app.Workflow{ID: "flow", PlanOnly: tc.planOnly, Metadata: pgtype.Hstore{"install_id": generics.ToPtr("install")}})
			require.NoError(t, env.GetWorkflowError())
			var result app.GenerateStepsResult
			require.NoError(t, env.GetWorkflowResult(&result))
			require.Len(t, result.Groups, 4)
			require.Nil(t, result.Groups[0].DependsOn)
			for i, group := range result.Groups[1:] {
				require.False(t, group.Parallel)
				if tc.enabled && !tc.legacy && !tc.planOnly {
					want := []int{}
					if i == 2 {
						want = []int{result.Groups[2].GroupIdx}
					}
					require.Equal(t, want, group.DependsOn)
				} else {
					require.Nil(t, group.DependsOn)
				}
				var names []string
				for _, step := range result.Steps {
					if step.GroupIdx == group.GroupIdx {
						names = append(names, step.Name)
					}
				}
				comp := []string{"b", "a", "c"}[i]
				want := []string{"sync and plan " + comp}
				if !tc.planOnly {
					want = append(want, "apply "+comp)
				}
				require.Equal(t, want, names)
			}
			env.AssertExpectations(t)
		})
	}
}
