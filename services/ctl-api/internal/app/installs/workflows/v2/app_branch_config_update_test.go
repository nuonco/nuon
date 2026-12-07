package v2

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lib/pq"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/nuonco/nuon/pkg/generics"
	dataconverter "github.com/nuonco/nuon/pkg/temporal/dataconverter"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/installconfigsync"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
)

const (
	oldAppConfigID = "cfg-old"
	newAppConfigID = "cfg-new"
	existingCompID = "comp-existing"
	addedCompID    = "comp-added"
	addedActionID  = "acw-added"
)

// filterComponentsByDiff can only ever return a subset of the order it is given,
// so a component the update adds survives only when that order came from the new
// app config.
func TestFilterComponentsByDiff(t *testing.T) {
	newAppCfg := &app.AppConfig{
		ComponentIDs: pq.StringArray{existingCompID, addedCompID},
	}
	diff := &app.InstallConfigDiff{
		Added:     []app.ComponentDiffEntry{{ComponentID: addedCompID}},
		Changed:   []app.ComponentDiffEntry{{ComponentID: existingCompID}},
		Unchanged: []app.ComponentDiffEntry{{ComponentID: "comp-untouched"}},
	}

	tests := []struct {
		name         string
		componentIDs []string
		diff         *app.InstallConfigDiff
		want         []string
	}{
		{
			name:         "keeps a component only the new config has",
			componentIDs: []string{existingCompID, addedCompID},
			diff:         diff,
			want:         []string{existingCompID, addedCompID},
		},
		{
			name:         "preserves the order it was given",
			componentIDs: []string{addedCompID, existingCompID},
			diff:         diff,
			want:         []string{addedCompID, existingCompID},
		},
		{
			name:         "an order taken from the old config drops the added component",
			componentIDs: []string{existingCompID},
			diff:         diff,
			want:         []string{existingCompID},
		},
		{
			name:         "untouched components are not redeployed",
			componentIDs: []string{existingCompID, "comp-untouched", addedCompID},
			diff:         diff,
			want:         []string{existingCompID, addedCompID},
		},
		{
			name:         "components dropped from the new config are excluded",
			componentIDs: []string{existingCompID, "comp-removed"},
			diff: &app.InstallConfigDiff{
				Changed: []app.ComponentDiffEntry{{ComponentID: existingCompID}, {ComponentID: "comp-removed"}},
			},
			want: []string{existingCompID},
		},
		{
			name:         "no diff deploys every component in the new config",
			componentIDs: []string{existingCompID, addedCompID},
			want:         []string{existingCompID, addedCompID},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, filterComponentsByDiff(tt.componentIDs, newAppCfg, tt.diff))
		})
	}
}

func TestFilterComponentsByDiffIncludesGraphImpacts(t *testing.T) {
	const (
		databaseID = "component-database"
		apiID      = "component-api"
		webID      = "component-web"
		workerID   = "component-worker"
	)
	cfg := &app.AppConfig{
		ComponentIDs: pq.StringArray{databaseID, apiID, webID, workerID},
		ComponentConfigConnections: []app.ComponentConfigConnection{
			{ComponentID: databaseID},
			{ComponentID: apiID, ComponentDependencyIDs: pq.StringArray{databaseID}},
			{ComponentID: webID, ComponentDependencyIDs: pq.StringArray{apiID}},
			{ComponentID: workerID},
		},
	}
	diff := &app.InstallConfigDiff{
		Changed: []app.ComponentDiffEntry{
			{ComponentID: databaseID},
			{ComponentID: apiID},
			{ComponentID: webID},
		},
		Unchanged: []app.ComponentDiffEntry{
			{ComponentID: workerID},
		},
	}

	got := filterComponentsByDiff(
		[]string{databaseID, apiID, webID, workerID},
		cfg,
		diff,
	)
	require.Equal(t, []string{databaseID, apiID, webID}, got)
}

type appBranchConfigUpdateSuite struct {
	suite.Suite
	testsuite.WorkflowTestSuite
	env *testsuite.TestWorkflowEnvironment

	// graphRequests records what the workflow asked the app graph to be ordered
	// against.
	graphRequests []activities.GetAppGraphRequest

	// newConfigActions are the action configs on the config being rolled out.
	newConfigActions []app.ActionWorkflowConfig
	// installActions are what GetActionWorkflows returns, and
	// pendingInstallActions join them once EnsureInstallActions runs.
	installActions        []*app.InstallActionWorkflow
	pendingInstallActions []*app.InstallActionWorkflow
	ensureRequests        []activities.EnsureInstallActionsInput
	ensureErr             error
	planOnly              bool
	syncPlanMocked        bool
}

func TestAppBranchConfigUpdateSuite(t *testing.T) {
	suite.Run(t, new(appBranchConfigUpdateSuite))
}

func (s *appBranchConfigUpdateSuite) SetupTest() {
	s.env = s.NewTestWorkflowEnvironment()

	// app.* models carry their Temporal payload shape on `temporaljson` tags, so
	// the SDK's default converter would drop fields the step generator reads —
	// notably ComponentConfigConnection.Component, which is `json:"-"`.
	s.env.SetDataConverter(converter.NewCompositeDataConverter(
		converter.NewNilPayloadConverter(),
		converter.NewByteSlicePayloadConverter(),
		dataconverter.NewJSONConverter(),
	))
	s.env.SetWorkerOptions(worker.Options{
		DeadlockDetectionTimeout: time.Minute,
	})
	s.graphRequests = nil
	s.newConfigActions = nil
	s.installActions = nil
	s.pendingInstallActions = nil
	s.ensureRequests = nil
	s.ensureErr = nil
	s.syncPlanMocked = false
	s.planOnly = true

	// Registering by name is what lets the test env deserialize each call's
	// arguments before handing them to the mock; without it the mock sees zero
	// values.
	a := &activities.Activities{}
	for name, fn := range map[string]any{
		"Get":                                  a.Get,
		"HasFeature":                           a.HasFeature,
		"GetAppConfig":                         a.GetAppConfig,
		"GetComponentBuildForConfigConnection": a.GetComponentBuildForConfigConnection,
		"GetAppGraph":                          a.GetAppGraph,
		"GetInstallAppConfigVersionDiff":       a.GetInstallAppConfigVersionDiff,
		"GetActionWorkflows":                   a.GetActionWorkflows,
		"EnsureInstallActions":                 a.EnsureInstallActions,
		"GetInstallComponentsBatch":            a.GetInstallComponentsBatch,
		"GetInstallStack":                      a.GetInstallStack,
		"ClassifyInstallGroupDirective":        a.ClassifyInstallGroupDirective,
		"SendInstallGroupDirective":            a.SendInstallGroupDirective,
		"InstallUpdateTerminal":                a.InstallUpdateTerminal,
		"RecomputeInstallConfigDiff":           a.RecomputeInstallConfigDiff,
		"GetAppBranchInstallConfigSyncPlan":    a.GetAppBranchInstallConfigSyncPlan,
	} {
		s.env.RegisterActivityWithOptions(fn, activity.RegisterOptions{Name: name})
	}
}

// newAppConfig is the config being rolled out: it carries a component the
// install's current config does not have.
func (s *appBranchConfigUpdateSuite) newAppConfig() *app.AppConfig {
	return &app.AppConfig{
		ID:           newAppConfigID,
		ComponentIDs: pq.StringArray{existingCompID, addedCompID},
		ComponentConfigConnections: []app.ComponentConfigConnection{
			{
				ID:          "ccc-existing",
				AppConfigID: newAppConfigID,
				ComponentID: existingCompID,
				Component:   app.Component{ID: existingCompID, Name: "existing", Type: app.ComponentTypeTerraformModule},
			},
			{
				ID:                     "ccc-added",
				AppConfigID:            newAppConfigID,
				ComponentID:            addedCompID,
				Component:              app.Component{ID: addedCompID, Name: "added", Type: app.ComponentTypeTerraformModule},
				ComponentDependencyIDs: pq.StringArray{existingCompID},
			},
		},
		ActionWorkflowConfigs: s.newConfigActions,
	}
}

func (s *appBranchConfigUpdateSuite) mockActivities(diff *app.InstallConfigDiff, graphOrder []string) {
	if !s.syncPlanMocked {
		s.env.OnActivity("GetAppBranchInstallConfigSyncPlan", mock.Anything, mock.Anything).Return(
			&activities.GetAppBranchInstallConfigSyncPlanOutput{}, nil).Maybe()
	}
	s.env.OnActivity("Get", mock.Anything, mock.Anything).Return(
		&app.Install{ID: "install-1", AppConfigID: oldAppConfigID}, nil)
	s.env.OnActivity("HasFeature", mock.Anything, mock.Anything).Return(true, nil)
	s.env.OnActivity("GetAppConfig", mock.Anything, mock.Anything).Return(s.newAppConfig(), nil)
	s.env.OnActivity("GetComponentBuildForConfigConnection", mock.Anything, mock.Anything).Return(
		&app.ComponentBuild{ID: "bld-1"}, nil).Maybe()
	s.env.OnActivity("GetInstallAppConfigVersionDiff", mock.Anything, mock.Anything).Return(diff, nil)
	s.env.OnActivity("GetActionWorkflows", mock.Anything, mock.Anything).Return(
		func(context.Context, *activities.GetActionWorkflows) ([]*app.InstallActionWorkflow, error) {
			return s.installActions, nil
		})
	s.env.OnActivity("EnsureInstallActions", mock.Anything, mock.Anything).Return(
		func(_ context.Context, input *activities.EnsureInstallActionsInput) error {
			s.ensureRequests = append(s.ensureRequests, *input)
			if s.ensureErr != nil {
				return s.ensureErr
			}
			s.installActions = append(s.installActions, s.pendingInstallActions...)
			s.pendingInstallActions = nil
			return nil
		}).Maybe()
	s.env.OnActivity("GetInstallComponentsBatch", mock.Anything, mock.Anything).Return(
		map[string]*app.InstallComponent{}, nil)

	s.env.OnActivity("GetInstallStack", mock.Anything, mock.Anything).Return(
		&app.InstallStack{ID: "stk-1"}, nil).Maybe()
	s.env.OnActivity("ClassifyInstallGroupDirective", mock.Anything, mock.Anything).Return(
		&activities.ClassifyInstallGroupDirectiveResponse{Directive: "await"}, nil)
	s.env.OnActivity("SendInstallGroupDirective", mock.Anything, mock.Anything).Return(
		&activities.SendInstallGroupDirectiveResponse{}, nil).Maybe()
	s.env.OnActivity("InstallUpdateTerminal", mock.Anything, mock.Anything).Return(
		&activities.InstallUpdateTerminalResponse{Terminal: true}, nil).Maybe()
	s.env.OnActivity("RecomputeInstallConfigDiff", mock.Anything, mock.Anything).Return(
		&activities.RecomputeInstallConfigDiffResponse{}, nil).Maybe()

	s.env.OnActivity("GetAppGraph", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			s.graphRequests = append(s.graphRequests, args.Get(1).(activities.GetAppGraphRequest))
		}).
		Return(graphOrder, nil)
}

func (s *appBranchConfigUpdateSuite) workflow() *app.Workflow {
	return &app.Workflow{
		ID:       "flw-1",
		PlanOnly: s.planOnly,
		Metadata: pgtype.Hstore{
			"install_id":               generics.ToPtr("install-1"),
			"new_app_config_id":        generics.ToPtr(newAppConfigID),
			"install_config_update_id": generics.ToPtr("iacv-1"),
		},
	}
}

func (s *appBranchConfigUpdateSuite) run(diff *app.InstallConfigDiff, graphOrder []string) *app.GenerateStepsResult {
	s.mockActivities(diff, graphOrder)
	s.env.ExecuteWorkflow(AppBranchConfigUpdate, s.workflow())

	s.Require().True(s.env.IsWorkflowCompleted())
	s.Require().NoError(s.env.GetWorkflowError())

	var result app.GenerateStepsResult
	s.Require().NoError(s.env.GetWorkflowResult(&result))
	return &result
}

// The install is still pinned to its old config while these steps are generated,
// so ordering the graph against the install leaves a newly added component with
// no vertex — and therefore no deploy step.
func (s *appBranchConfigUpdateSuite) TestOrdersGraphAgainstNewAppConfig() {
	s.run(
		&app.InstallConfigDiff{
			Added:   []app.ComponentDiffEntry{{ComponentID: addedCompID}},
			Changed: []app.ComponentDiffEntry{{ComponentID: existingCompID}},
		},
		[]string{existingCompID, addedCompID},
	)

	s.Require().Len(s.graphRequests, 1)
	s.Equal(newAppConfigID, s.graphRequests[0].AppConfigID)
	s.Equal("install-1", s.graphRequests[0].InstallID)
}

func (s *appBranchConfigUpdateSuite) TestDeploysComponentOnlyInNewConfig() {
	result := s.run(
		&app.InstallConfigDiff{
			Added:   []app.ComponentDiffEntry{{ComponentID: addedCompID}},
			Changed: []app.ComponentDiffEntry{{ComponentID: existingCompID}},
		},
		[]string{existingCompID, addedCompID},
	)

	s.Equal([]string{"existing", "added"}, deployedComponents(result.Steps))
}

// A component the update leaves alone stays off the deploy list even though the
// new config's graph includes it.
func (s *appBranchConfigUpdateSuite) TestSkipsUnchangedComponents() {
	result := s.run(
		&app.InstallConfigDiff{
			Added:     []app.ComponentDiffEntry{{ComponentID: addedCompID}},
			Unchanged: []app.ComponentDiffEntry{{ComponentID: existingCompID}},
		},
		[]string{existingCompID, addedCompID},
	)

	s.Equal([]string{"added"}, deployedComponents(result.Steps))
}

// The stack apply is what brings a replacement runner up, so gating it on the
// outgoing runner would make an offline runner unrecoverable through this path.
func (s *appBranchConfigUpdateSuite) TestStackChangeWaitsOnlyAfterTheStackApply() {
	result := s.run(
		&app.InstallConfigDiff{
			StackChanged: true,
			Changed:      []app.ComponentDiffEntry{{ComponentID: existingCompID}},
		},
		[]string{existingCompID},
	)

	names := stepNames(result.Steps)
	s.Require().Equal([]int{indexOf(names, runnerHealthyStepName)}, gateIndexes(names))
	s.Greater(indexOf(names, runnerHealthyStepName), indexOf(names, "await install stack"))
}

func (s *appBranchConfigUpdateSuite) TestWithoutStackChangeGatesUpFront() {
	result := s.run(
		&app.InstallConfigDiff{
			Changed: []app.ComponentDiffEntry{{ComponentID: existingCompID}},
		},
		[]string{existingCompID},
	)

	names := stepNames(result.Steps)
	s.Require().Len(gateIndexes(names), 1)
	s.Equal(-1, indexOf(names, "await install stack"))
	s.Less(indexOf(names, runnerHealthyStepName), indexOf(names, "sync and plan existing"))
}

// The update app config step only creates install actions for newly added
// actions when it runs, so without creating them up front a new action's
// pre-deploy trigger never gets a step on the rollout that adds it.
func (s *appBranchConfigUpdateSuite) TestRunsPreDeployActionAddedInNewConfig() {
	s.planOnly = false
	s.newConfigActions = []app.ActionWorkflowConfig{{
		AppConfigID:      newAppConfigID,
		ActionWorkflowID: addedActionID,
		Triggers: []app.ActionWorkflowTriggerConfig{{
			Type:        app.ActionWorkflowTriggerTypePreDeployComponent,
			ComponentID: generics.NewNullString(existingCompID),
		}},
	}}
	s.pendingInstallActions = []*app.InstallActionWorkflow{{
		ID:               "iaw-added",
		ActionWorkflowID: addedActionID,
		ActionWorkflow:   app.ActionWorkflow{ID: addedActionID, Name: "added_pre_deploy"},
	}}

	result := s.run(
		&app.InstallConfigDiff{
			Changed: []app.ComponentDiffEntry{{ComponentID: existingCompID}},
		},
		[]string{existingCompID},
	)

	s.Equal([]activities.EnsureInstallActionsInput{{
		InstallID:   "install-1",
		AppConfigID: newAppConfigID,
	}}, s.ensureRequests)

	names := stepNames(result.Steps)
	preDeploy := indexOf(names, "added_pre_deploy Action Run (pre-deploy-component)")
	s.Require().NotEqual(-1, preDeploy, "steps: %v", names)
	s.Less(preDeploy, indexOf(names, "sync and plan existing"))
}

// A plan-only update gets no lifecycle action steps, so it has no reason to
// create install actions for a config the install may never move to.
func (s *appBranchConfigUpdateSuite) TestPlanOnlyDoesNotCreateInstallActions() {
	s.run(
		&app.InstallConfigDiff{
			Changed: []app.ComponentDiffEntry{{ComponentID: existingCompID}},
		},
		[]string{existingCompID},
	)

	s.Empty(s.ensureRequests)
}

// A failure creating install actions must stop generation: carrying on would
// drop the new action's steps without any signal.
func (s *appBranchConfigUpdateSuite) TestEnsureInstallActionsFailureFailsWorkflow() {
	s.planOnly = false
	s.ensureErr = temporal.NewNonRetryableApplicationError("db down", "Test", nil)
	s.mockActivities(
		&app.InstallConfigDiff{
			Changed: []app.ComponentDiffEntry{{ComponentID: existingCompID}},
		},
		[]string{existingCompID},
	)
	s.env.ExecuteWorkflow(AppBranchConfigUpdate, s.workflow())

	s.Require().True(s.env.IsWorkflowCompleted())
	s.Require().Error(s.env.GetWorkflowError())
	s.Contains(s.env.GetWorkflowError().Error(), "unable to ensure install actions")
}

func stepNames(steps []*app.WorkflowStep) []string {
	names := make([]string, 0, len(steps))
	for _, step := range steps {
		names = append(names, step.Name)
	}
	return names
}

func gateIndexes(names []string) []int {
	var idxs []int
	for i, name := range names {
		if name == runnerHealthyStepName {
			idxs = append(idxs, i)
		}
	}
	return idxs
}

func indexOf(names []string, want string) int {
	for i, name := range names {
		if name == want {
			return i
		}
	}
	return -1
}

func deployedComponents(steps []*app.WorkflowStep) []string {
	const prefix = "sync and plan "

	names := make([]string, 0, len(steps))
	for _, step := range steps {
		if strings.HasPrefix(step.Name, prefix) {
			names = append(names, strings.TrimPrefix(step.Name, prefix))
		}
	}
	return names
}

func (s *appBranchConfigUpdateSuite) enableSync() {
	s.syncPlanMocked = true
	s.env.OnActivity("GetAppBranchInstallConfigSyncPlan", mock.Anything, mock.Anything).Return(
		&activities.GetAppBranchInstallConfigSyncPlanOutput{
			Enabled: true, AppBranchID: "abr-1", CommitSHA: "abc123", VCSType: "connected",
			VCSConfigID: "vcs-1", Repo: "acme/installs", InstallsDir: ".",
		}, nil)
}

func (s *appBranchConfigUpdateSuite) TestAddsSyncStepAfterUpdateAppConfig() {
	s.enableSync()
	s.planOnly = false
	result := s.run(
		&app.InstallConfigDiff{Changed: []app.ComponentDiffEntry{{ComponentID: existingCompID}}},
		[]string{existingCompID},
	)

	names := stepNames(result.Steps)
	s.Require().GreaterOrEqual(len(names), 3)
	s.Equal("update app config", names[0])
	s.Equal("sync install config", names[1])
	s.Contains(names[2:], "sync and plan existing")
}

func (s *appBranchConfigUpdateSuite) TestAddsSyncStepWhenDiffEmpty() {
	s.enableSync()
	result := s.run(&app.InstallConfigDiff{}, nil)
	s.Equal([]string{"update app config", "sync install config"}, stepNames(result.Steps))
}

func (s *appBranchConfigUpdateSuite) TestNoSyncStepWhenNotManaged() {
	result := s.run(&app.InstallConfigDiff{}, nil)
	s.Equal([]string{"update app config"}, stepNames(result.Steps))
}

func (s *appBranchConfigUpdateSuite) TestPlanOnlySyncStep() {
	s.enableSync()
	result := s.run(&app.InstallConfigDiff{}, nil)

	var sync *app.WorkflowStep
	for _, st := range result.Steps {
		if st.Name == "sync install config" {
			sync = st
		}
	}
	s.Require().NotNil(sync)
	raw, err := json.Marshal(sync.QueueSignal.Signal)
	s.Require().NoError(err)
	var sig installconfigsync.Signal
	s.Require().NoError(json.Unmarshal(raw, &sig))
	s.True(sig.DryRun)
	s.True(sig.StepMode)
	s.Equal("abr-1", sig.AppBranchFilterID)
	s.Equal("abc123", sig.CommitSHA)
}
