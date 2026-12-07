package installconfigsync

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	sharedactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/activities"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

const testBranchID = "abr-1"

type stepModeSuite struct {
	suite.Suite
	testsuite.WorkflowTestSuite

	env      *testsuite.TestWorkflowEnvironment
	statuses []app.CompositeStatus
}

func TestStepModeSuite(t *testing.T) {
	suite.Run(t, new(stepModeSuite))
}

func (s *stepModeSuite) SetupTest() {
	s.env = s.NewTestWorkflowEnvironment()
	s.env.SetWorkerOptions(worker.Options{DeadlockDetectionTimeout: time.Minute})
	s.statuses = nil

	a := &activities.Activities{}
	for name, fn := range map[string]any{
		"Get":                           a.Get,
		"FetchLatestInstallsCommit":     a.FetchLatestInstallsCommit,
		"GetInstallsVCSConfig":          a.GetInstallsVCSConfig,
		"FetchInstallConfigAtCommit":    a.FetchInstallConfigAtCommit,
		"CreateInstallConfigSync":       a.CreateInstallConfigSync,
		"SyncInstallConfig":             a.SyncInstallConfig,
		"UpdateInstallConfigSyncStatus": a.UpdateInstallConfigSyncStatus,
		"ParseInstallConfigs":           a.ParseInstallConfigs,
	} {
		s.env.RegisterActivityWithOptions(fn, activity.RegisterOptions{Name: name})
	}
	s.env.RegisterActivityWithOptions((&statusactivities.Activities{}).PkgStatusUpdateFlowStepStatus,
		activity.RegisterOptions{Name: "PkgStatusUpdateFlowStepStatus"})
	s.env.RegisterActivityWithOptions((&sharedactivities.Activities{}).EnqueueSignalToOwner,
		activity.RegisterOptions{Name: "EnqueueSignalToOwner"})

	s.env.OnActivity("Get", mock.Anything, mock.Anything).Return(&app.Install{AppID: "app-1", Name: "acme"}, nil)
	s.env.OnActivity("PkgStatusUpdateFlowStepStatus", mock.Anything, mock.Anything).Return(
		func(_ context.Context, req statusactivities.UpdateStatusRequest) error {
			s.statuses = append(s.statuses, req.Status)
			return nil
		})
}

func (s *stepModeSuite) signal() *Signal {
	return &Signal{
		InstallID:         "inst-1",
		StepID:            "step-1",
		StepMode:          true,
		CommitSHA:         "abc123",
		AppBranchFilterID: testBranchID,
		VCSType:           "connected",
		VCSConfigID:       "vcs-1",
		Repo:              "acme/installs",
		InstallsDir:       "installs",
	}
}

func (s *stepModeSuite) run(sig *Signal) error {
	s.env.ExecuteWorkflow(func(ctx workflow.Context) error { return sig.Execute(ctx) })
	s.Require().True(s.env.IsWorkflowCompleted())
	return s.env.GetWorkflowError()
}

func (s *stepModeSuite) fetchReturns(out *activities.FetchInstallConfigAtCommitOutput) {
	s.env.OnActivity("FetchInstallConfigAtCommit", mock.Anything, mock.Anything).Return(out, nil)
}

func (s *stepModeSuite) lastStatus() app.CompositeStatus {
	s.Require().NotEmpty(s.statuses)
	return s.statuses[len(s.statuses)-1]
}

func (s *stepModeSuite) TestStepModeBranchFilter() {
	s.fetchReturns(&activities.FetchInstallConfigAtCommitOutput{
		Found: true, Install: &config.Install{Name: "acme"}, BranchID: "abr-other",
	})

	s.Require().Error(s.run(s.signal()))

	s.Equal(app.StatusError, s.lastStatus().Status)
	s.Contains(s.lastStatus().StatusHumanDescription, "would move install to another app branch")
	s.env.AssertNotCalled(s.T(), "SyncInstallConfig", mock.Anything, mock.Anything)
	s.env.AssertNotCalled(s.T(), "EnqueueSignalToOwner", mock.Anything, mock.Anything)
}

func (s *stepModeSuite) TestStepModeNoAppBranchSkipped() {
	s.fetchReturns(&activities.FetchInstallConfigAtCommitOutput{Found: true, Install: &config.Install{Name: "acme"}})

	s.Require().NoError(s.run(s.signal()))

	s.Equal(app.StatusSuccess, s.lastStatus().Status)
	s.Equal("skipped: no app_branch", s.lastStatus().StatusHumanDescription)
	s.env.AssertNotCalled(s.T(), "SyncInstallConfig", mock.Anything, mock.Anything)
	s.env.AssertNotCalled(s.T(), "CreateInstallConfigSync", mock.Anything, mock.Anything)
}

func (s *stepModeSuite) TestStepModeDryRunWritesNothing() {
	s.fetchReturns(&activities.FetchInstallConfigAtCommitOutput{
		Found: true, Install: &config.Install{Name: "acme"}, BranchID: testBranchID,
	})
	sig := s.signal()
	sig.DryRun = true

	s.Require().NoError(s.run(sig))

	s.Equal(app.StatusSuccess, s.lastStatus().Status)
	s.Equal("plan only", s.lastStatus().StatusHumanDescription)
	s.env.AssertNotCalled(s.T(), "CreateInstallConfigSync", mock.Anything, mock.Anything)
	s.env.AssertNotCalled(s.T(), "SyncInstallConfig", mock.Anything, mock.Anything)
}

func (s *stepModeSuite) TestStepModeNoFile() {
	s.fetchReturns(&activities.FetchInstallConfigAtCommitOutput{})

	s.Require().NoError(s.run(s.signal()))

	s.Equal(app.StatusSuccess, s.lastStatus().Status)
	s.Equal("no install config found", s.lastStatus().StatusHumanDescription)
	s.env.AssertNotCalled(s.T(), "SyncInstallConfig", mock.Anything, mock.Anything)
}

func (s *stepModeSuite) TestStepModeSyncsMatchingBranch() {
	s.fetchReturns(&activities.FetchInstallConfigAtCommitOutput{
		Found: true, Install: &config.Install{Name: "acme"}, BranchID: testBranchID,
		FilePath: "installs/acme.toml",
	})
	s.env.OnActivity("CreateInstallConfigSync", mock.Anything, mock.MatchedBy(func(in *activities.CreateInstallConfigSyncInput) bool {
		return in.AppBranchID == testBranchID
	})).Return(&activities.CreateInstallConfigSyncOutput{ID: "ics-1"}, nil)
	s.env.OnActivity("SyncInstallConfig", mock.Anything, mock.MatchedBy(func(in *activities.SyncInstallConfigInput) bool {
		return in.SkipStackWorkflow && in.RejectAppBranchChange && in.InstallConfigSyncID == "ics-1" &&
			in.FilePath == "installs/acme.toml"
	})).Return(&activities.SyncInstallConfigOutput{Changed: true}, nil)
	s.env.OnActivity("UpdateInstallConfigSyncStatus", mock.Anything, mock.Anything).Return(nil)

	s.Require().NoError(s.run(s.signal()))

	s.Equal(app.StatusSuccess, s.lastStatus().Status)
}

func (s *stepModeSuite) TestStandaloneSkipsStepPath() {
	s.env.OnActivity("FetchLatestInstallsCommit", mock.Anything, mock.Anything).
		Return(&activities.FetchLatestInstallsCommitOutput{}, nil)
	s.env.OnActivity("GetInstallsVCSConfig", mock.Anything, mock.Anything).
		Return(&activities.GetInstallsVCSConfigOutput{HasVCSConfig: false}, nil)
	sig := s.signal()
	sig.StepMode = false

	s.Require().NoError(s.run(sig))

	s.env.AssertExpectations(s.T())
	s.env.AssertNotCalled(s.T(), "FetchInstallConfigAtCommit", mock.Anything, mock.Anything)
}
