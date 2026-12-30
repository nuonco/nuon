package v2

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/nuonco/nuon/pkg/config/refs"
	"github.com/nuonco/nuon/pkg/generics"
	dataconverter "github.com/nuonco/nuon/pkg/temporal/dataconverter"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/componentdeploysyncandplan"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/reprovisionsandboxapplyplan"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/reprovisionsandboxplan"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
)

type inputUpdateSuite struct {
	suite.Suite
	testsuite.WorkflowTestSuite
	env *testsuite.TestWorkflowEnvironment

	appliedBuildIDs map[string]string
	appCfg          *app.AppConfig
}

func TestInputUpdateSuite(t *testing.T) {
	suite.Run(t, new(inputUpdateSuite))
}

func (s *inputUpdateSuite) SetupTest() {
	s.env = s.NewTestWorkflowEnvironment()
	s.env.SetDataConverter(converter.NewCompositeDataConverter(
		converter.NewNilPayloadConverter(),
		converter.NewByteSlicePayloadConverter(),
		dataconverter.NewJSONConverter(),
	))
	s.env.SetWorkerOptions(worker.Options{
		DeadlockDetectionTimeout: time.Minute,
	})
	s.appliedBuildIDs = nil

	a := &activities.Activities{}
	for name, fn := range map[string]any{
		"Get":                                  a.Get,
		"GetAppConfig":                         a.GetAppConfig,
		"GetActionWorkflows":                   a.GetActionWorkflows,
		"GetRedeployableBuildIDs":              a.GetRedeployableBuildIDs,
		"GetInstallComponentsBatch":            a.GetInstallComponentsBatch,
		"GetInstallSandbox":                    a.GetInstallSandbox,
		"GetComponentBuild":                    a.GetComponentBuild,
		"GetComponentBuildForConfigConnection": a.GetComponentBuildForConfigConnection,
	} {
		s.env.RegisterActivityWithOptions(fn, activity.RegisterOptions{Name: name})
	}

	s.appCfg = &app.AppConfig{
		ID: "cfg-1",
		ComponentConfigConnections: []app.ComponentConfigConnection{
			{
				ID:          "ccc-1",
				AppConfigID: "cfg-1",
				ComponentID: "comp-1",
				Component:   app.Component{ID: "comp-1", Name: "api", Type: app.ComponentTypeTerraformModule},
				Refs:        []refs.Ref{{Name: "replicas", Type: refs.RefTypeInputs}},
			},
		},
	}

	s.env.OnActivity("Get", mock.Anything, mock.Anything).Return(
		&app.Install{ID: "install-1", AppConfigID: "cfg-1"}, nil)
	s.env.OnActivity("GetAppConfig", mock.Anything, mock.Anything).Return(s.appCfg, nil)
	s.env.OnActivity("GetActionWorkflows", mock.Anything, mock.Anything).Return(
		func(context.Context, *activities.GetActionWorkflows) ([]*app.InstallActionWorkflow, error) {
			return nil, nil
		})
	s.env.OnActivity("GetRedeployableBuildIDs", mock.Anything, mock.Anything).Return(
		func(context.Context, activities.GetRedeployableBuildIDsRequest) (map[string]string, error) {
			return s.appliedBuildIDs, nil
		})
	s.env.OnActivity("GetInstallComponentsBatch", mock.Anything, mock.Anything).Return(
		map[string]*app.InstallComponent{
			"comp-1": {ID: "ic-1", InstallID: "install-1", ComponentID: "comp-1"},
		}, nil)
	s.env.OnActivity("GetInstallSandbox", mock.Anything, mock.Anything).Return(
		&app.InstallSandbox{ID: "sandbox-1", InstallID: "install-1"}, nil)
	s.env.OnActivity("GetComponentBuild", mock.Anything, mock.Anything).Return(
		func(_ context.Context, req activities.GetComponentBuildRequest) (*app.ComponentBuild, error) {
			return &app.ComponentBuild{ID: req.ComponentBuildID}, nil
		})
	s.env.OnActivity("GetComponentBuildForConfigConnection", mock.Anything, mock.Anything).Return(
		&app.ComponentBuild{ID: "bld-latest"}, nil)
}

func (s *inputUpdateSuite) run() *app.GenerateStepsResult {
	return s.runWorkflow(&app.Workflow{
		ID:        "flw-1",
		Type:      app.WorkflowTypeInputUpdate,
		PlanOnly:  true,
		OwnerID:   "install-1",
		OwnerType: "installs",
		Metadata: pgtype.Hstore{
			"install_id":        generics.ToPtr("install-1"),
			"inputs":            generics.ToPtr("replicas"),
			"deploy_dependents": generics.ToPtr("false"),
		},
	})
}

func (s *inputUpdateSuite) runWorkflow(flw *app.Workflow) *app.GenerateStepsResult {
	s.env.ExecuteWorkflow(InputUpdate, flw)

	s.Require().True(s.env.IsWorkflowCompleted())
	s.Require().NoError(s.env.GetWorkflowError())

	var result app.GenerateStepsResult
	s.Require().NoError(s.env.GetWorkflowResult(&result))
	return &result
}

func planBuildID(t *testing.T, steps []*app.WorkflowStep) string {
	t.Helper()
	for _, step := range steps {
		if step.Name != "sync and plan api" {
			continue
		}
		sig, ok := step.QueueSignal.Signal.(*componentdeploysyncandplan.Signal)
		require.True(t, ok, "step signal is %T", step.QueueSignal.Signal)
		return sig.BuildID
	}
	t.Fatal("sync and plan api step not found")
	return ""
}

func (s *inputUpdateSuite) TestDeploysAppliedBuild() {
	s.appliedBuildIDs = map[string]string{"comp-1": "bld-applied"}
	result := s.run()
	s.Require().Equal("bld-applied", planBuildID(s.T(), result.Steps))
}

func (s *inputUpdateSuite) TestFallsBackToLatestBuildWhenNothingApplied() {
	s.appliedBuildIDs = map[string]string{}
	result := s.run()
	s.Require().Equal("bld-latest", planBuildID(s.T(), result.Steps))
}

func (s *inputUpdateSuite) runSandboxReprovision() (planBuildID, applyBuildID string) {
	s.appCfg.SandboxConfig.Refs = []refs.Ref{{Name: "replicas", Type: refs.RefTypeInputs}}
	result := s.runWorkflow(&app.Workflow{
		ID:        "flw-1",
		Type:      app.WorkflowTypeInputUpdate,
		OwnerID:   "install-1",
		OwnerType: "installs",
		Metadata: pgtype.Hstore{
			"install_id":      generics.ToPtr("install-1"),
			"inputs":          generics.ToPtr("replicas"),
			"skip_components": generics.ToPtr("true"),
		},
	})

	var planned, applied bool
	for _, step := range result.Steps {
		if step.QueueSignal == nil {
			continue
		}
		switch sig := step.QueueSignal.Signal.(type) {
		case *reprovisionsandboxplan.Signal:
			planned, planBuildID = true, sig.AppSandboxBuildID
		case *reprovisionsandboxapplyplan.Signal:
			applied, applyBuildID = true, sig.AppSandboxBuildID
		}
	}
	s.Require().True(planned)
	s.Require().True(applied)
	return planBuildID, applyBuildID
}

func (s *inputUpdateSuite) TestReprovisionsAppliedSandboxBuild() {
	s.appliedBuildIDs = map[string]string{"sandbox": "bld-sandbox-applied"}
	planBuildID, applyBuildID := s.runSandboxReprovision()
	s.Require().Equal("bld-sandbox-applied", planBuildID)
	s.Require().Equal("bld-sandbox-applied", applyBuildID)
}

func (s *inputUpdateSuite) TestSandboxFallsBackToLatestBuild() {
	s.appliedBuildIDs = map[string]string{}
	planBuildID, applyBuildID := s.runSandboxReprovision()
	s.Require().Empty(planBuildID)
	s.Require().Empty(applyBuildID)
}
