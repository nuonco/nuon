package generateinstallstackversion

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/nuonco/nuon/pkg/generics"
	dataconverter "github.com/nuonco/nuon/pkg/temporal/dataconverter"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/signal"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

// executeFixture bundles everything Signal.Execute needs for one run: the
// install, its app config, stack, runner and install state, plus the install
// stack ID the signal is keyed on. Every test in this package starts from
// newEligibleAWSFixture or newAzureFixture and edits one field, so a single
// change to how Execute loads its inputs only needs updating in one place.
type executeFixture struct {
	installStackID string

	install      *app.Install
	cfg          *app.AppConfig
	stack        *app.InstallStack
	runner       *app.Runner
	installState *state.State

	// template is the shared AppStackTemplate the eligible fixtures point the app
	// config at. Left nil for fixtures that are not eligible for the shared path.
	template *app.AppStackTemplate

	// connection is the install's active App Branch connection. Left nil for
	// fixtures that are not eligible for the shared path.
	connection *app.InstallAppBranchConnection

	// Call tracking, set by registerDefaultExecuteMocks and read by tests after
	// ExecuteWorkflow returns, so a test only ever needs ONE OnActivity
	// registration per activity for the whole run (two On() calls for the same
	// activity race each other under testify/temporal's mock matching, with
	// whichever has no Times() limit swallowing every call).
	RenderAWSCalled             bool
	RenderARMCalled             bool
	EnsureServiceAccountCalled  bool
	EnsurePhoneHomeSecretCalled bool
}

const (
	fixtureOrgID        = "org01HZZZZZZZZZZZZZZZZZZZZ"
	fixtureInstallID    = "ins01HZZZZZZZZZZZZZZZZZZZZ"
	fixtureAppConfigID  = "cfg01HZZZZZZZZZZZZZZZZZZZZ"
	fixtureInstallStack = "ist01HZZZZZZZZZZZZZZZZZZZZ"
	fixtureRunnerID     = "run01HZZZZZZZZZZZZZZZZZZZZ"
	fixtureTemplateID   = "ast01HZZZZZZZZZZZZZZZZZZZZ"
	fixtureAppBranchID  = "abr01HZZZZZZZZZZZZZZZZZZZZ"
	fixtureConnectionID = "abc01HZZZZZZZZZZZZZZZZZZZZ"
)

// newSignalWithTestConfig builds a *Signal wired to the given install stack ID
// and a non-nil, zero-value *internal.Config, since Signal.Execute dereferences
// s.cfg (set via WithParams in production, never called in these unit tests) for
// the runner image tag and the CloudFormation template bucket.
func newSignalWithTestConfig(installStackID string) *Signal {
	sig := &Signal{InstallStackID: installStackID}
	sig.WithParams(&signal.Params{Cfg: &internal.Config{}})
	return sig
}

// newEligibleAWSFixture builds an install on the AWS runner type whose app config
// is pinned, locked, has a successful shared AppStackTemplate with no structural
// overrides, and is actively connected to an App Branch — every condition the plan
// requires for the shared template path.
func newEligibleAWSFixture() *executeFixture {
	template := &app.AppStackTemplate{
		ID:          fixtureTemplateID,
		OrgID:       fixtureOrgID,
		AppConfigID: fixtureAppConfigID,
		Platform:    app.CloudPlatformAWS,
		StatusValue: app.StatusSuccess,
		TemplateURL: "https://templates.example.com/shared/" + fixtureTemplateID + ".json",
		Checksum:    "sharedchecksum",
		Parameters: []app.AppStackTemplateParameter{
			{Name: "InstallID", Type: "String", Source: app.AppStackTemplateParameterSourceInstall},
			{Name: "RunnerID", Type: "String", Source: app.AppStackTemplateParameterSourceRunner},
		},
	}

	connection := &app.InstallAppBranchConnection{
		ID:          fixtureConnectionID,
		InstallID:   fixtureInstallID,
		AppBranchID: fixtureAppBranchID,
		Active:      true,
	}

	cfg := &app.AppConfig{
		ID:           fixtureAppConfigID,
		OrgID:        fixtureOrgID,
		BuildsPinned: true,
		BuildsLocked: true,
		RunnerConfig: app.AppRunnerConfig{
			Type: app.AppRunnerTypeAWS,
		},
		StackConfig: app.AppStackConfig{
			Name: "test-stack",
			Type: app.StackTypeAWS,
		},
	}
	cfg.StackTemplateID.String = fixtureTemplateID
	cfg.StackTemplateID.Valid = true

	install := &app.Install{
		ID:          fixtureInstallID,
		OrgID:       fixtureOrgID,
		AppConfigID: fixtureAppConfigID,
		RunnerID:    fixtureRunnerID,
		AWSAccount: &app.AWSAccount{
			Region: "us-east-1",
		},
	}

	stack := &app.InstallStack{
		ID:        fixtureInstallStack,
		InstallID: fixtureInstallID,
	}

	runner := &app.Runner{
		ID: fixtureRunnerID,
	}

	return &executeFixture{
		installStackID: fixtureInstallStack,
		install:        install,
		cfg:            cfg,
		stack:          stack,
		runner:         runner,
		installState:   &state.State{},
		template:       template,
		connection:     connection,
	}
}

// newAzureFixture is newEligibleAWSFixture on the Azure runner type. Shared
// stack templates are AWS only, so this install is never eligible.
func newAzureFixture() *executeFixture {
	f := newEligibleAWSFixture()
	f.cfg.RunnerConfig.Type = app.AppRunnerTypeAzure
	f.cfg.StackConfig.Type = app.StackTypeAzure
	f.install.AWSAccount = nil
	f.install.AzureAccount = &app.AzureAccount{}
	f.template.Platform = app.CloudPlatformAzure
	return f
}

// registerDefaultExecuteMocks wires every activity Signal.Execute calls on the
// per-install path with the fixture's objects, so a test only needs to override
// the handful of mocks relevant to what it's checking. It does NOT register the
// shared-template activities (GetAppStackTemplateByID, GetInstallActiveAppBranchConnection,
// HasOrgFeature): Execute does not call them today,
// so registering them unconditionally would hide that fact. Callers that need the
// eligible path to run register those themselves and assert they were invoked.
func registerDefaultExecuteMocks(env *testsuite.TestWorkflowEnvironment, f *executeFixture) {
	// app.AppConfig carries BuildsPinned, BuildsLocked and StackTemplateID on
	// temporaljson tags only, so the SDK's default converter drops them from
	// mocked activity results.
	env.SetDataConverter(converter.NewCompositeDataConverter(
		converter.NewNilPayloadConverter(),
		converter.NewByteSlicePayloadConverter(),
		dataconverter.NewJSONConverter(),
	))
	env.SetWorkerOptions(worker.Options{DeadlockDetectionTimeout: time.Minute})

	env.OnActivity((*activities.Activities).GetInstallForStack, mock.Anything, mock.Anything, mock.Anything).
		Return(f.install, nil).Maybe()
	env.OnActivity((*activities.Activities).GetAppConfig, mock.Anything, mock.Anything, mock.Anything).
		Return(f.cfg, nil).Maybe()
	env.OnActivity((*activities.Activities).GetInstallStack, mock.Anything, mock.Anything, mock.Anything).
		Return(f.stack, nil).Maybe()
	env.OnActivity((*activities.Activities).GetInstallState, mock.Anything, mock.Anything, mock.Anything).
		Return(f.installState, nil).Maybe()
	env.OnActivity((*activities.Activities).GetRunner, mock.Anything, mock.Anything, mock.Anything).
		Return(f.runner, nil).Maybe()
	env.OnActivity((*activities.Activities).CreateInstallStackVersion, mock.Anything, mock.Anything, mock.Anything).
		Return(&app.InstallStackVersion{
			ID:             "isv01HZZZZZZZZZZZZZZZZZZZZ",
			InstallID:      f.install.ID,
			InstallStackID: f.stack.ID,
			StackName:      f.cfg.StackConfig.Name,
			TemplateURL:    "https://templates.example.com/templates/isv01HZZZZZZZZZZZZZZZZZZZZ.json",
			QuickLinkURL:   "https://us-east-1.console.aws.amazon.com/cloudformation/home?region=us-east-1#/stacks/quickcreate?templateUrl=https://templates.example.com/templates/isv01HZZZZZZZZZZZZZZZZZZZZ.json&stackName=" + f.cfg.StackConfig.Name,
		}, nil).Maybe()
	env.OnActivity((*activities.Activities).EnsureInstallStackServiceAccount, mock.Anything, mock.Anything, mock.Anything).
		Run(func(mock.Arguments) { f.EnsureServiceAccountCalled = true }).
		Return(&activities.EnsureInstallStackServiceAccountResponse{}, nil).Maybe()
	env.OnActivity((*activities.Activities).CreateRunnerTokenRequest, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Maybe()
	env.OnActivity((*activities.Activities).EnsureInstallPhoneHomeSecret, mock.Anything, mock.Anything, mock.Anything).
		Run(func(mock.Arguments) { f.EnsurePhoneHomeSecretCalled = true }).
		Return(&activities.EnsureInstallPhoneHomeSecretResponse{}, nil).Maybe()
	env.OnActivity((*activities.Activities).GetPhoneHomeScriptRaw, mock.Anything, mock.Anything, mock.Anything).
		Return([]byte("#!/bin/bash\n"), nil).Maybe()
	env.OnActivity((*activities.Activities).RenderAWSStackTemplate, mock.Anything, mock.Anything, mock.Anything).
		Run(func(mock.Arguments) { f.RenderAWSCalled = true }).
		Return(activities.RenderAWSStackTemplateResponse{RAWJson: []byte(`{}`), Checksum: "perinstall"}, nil).Maybe()
	env.OnActivity((*activities.Activities).RenderARMStackTemplate, mock.Anything, mock.Anything, mock.Anything).
		Run(func(mock.Arguments) { f.RenderARMCalled = true }).
		Return(activities.RenderARMStackTemplateResponse{RAWJson: []byte(`{}`), Checksum: "perinstall"}, nil).Maybe()
	env.OnActivity((*activities.Activities).UploadAWSCloudFormationStackVersionTemplate, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Maybe()
	env.OnActivity((*activities.Activities).SaveInstallStackVersionTemplate, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Maybe()
	env.OnActivity((*activities.Activities).SaveInstallStackVersionTerraform, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Maybe()
	env.OnActivity((*activities.Activities).GetActiveInstallStackVersion, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Maybe()
	env.OnActivity((*activities.Activities).SetInstallStackVersionCompositeError, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Maybe()
	env.OnActivity((*statusactivities.Activities).PkgStatusUpdateInstallStackVersionStatus, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Maybe()
}

// TestExecute_AWSInstallWithRunnerGroupAWSTags_FallsBackToPerInstall verifies
// that an otherwise-eligible AWS install whose runner group configures AWSTags
// falls back to the per-install render path rather than reusing the shared
// template.
func TestExecute_AWSInstallWithRunnerGroupAWSTags_FallsBackToPerInstall(t *testing.T) {
	f := newEligibleAWSFixture()
	f.runner.RunnerGroup.Settings.AWSTags = pgtype.Hstore{
		"env": generics.ToPtr("prod"),
	}

	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestWorkflowEnvironment()
	registerDefaultExecuteMocks(env, f)
	env.OnActivity((*activities.Activities).HasOrgFeature, mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Maybe()
	env.OnActivity((*activities.Activities).GetInstallActiveAppBranchConnection, mock.Anything, mock.Anything, mock.Anything).
		Return(f.connection, nil).Maybe()
	env.OnActivity((*activities.Activities).GetAppStackTemplateByID, mock.Anything, mock.Anything, mock.Anything).
		Return(f.template, nil).Maybe()
	capture := attachRequestCapture(env, t)

	sig := newSignalWithTestConfig(f.installStackID)
	env.ExecuteWorkflow(sig.Execute)

	require.NoError(t, env.GetWorkflowError())
	require.True(t, f.RenderAWSCalled, "per-install render must run when runner group has AWSTags")
	require.Empty(t, capture.createReq.AppStackTemplateID, "CreateInstallStackVersion must not carry an AppStackTemplateID on the per-install path")
	require.Empty(t, capture.saveReq.AppStackTemplateID, "SaveInstallStackVersionTemplate must not carry an AppStackTemplateID on the per-install path")
	env.AssertExpectations(t)
}
