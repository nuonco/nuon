package workflows

import (
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// The builds step rename is gated by workflow.GetVersion change ID
// app-branch-package-app-version-step-v1.

func (s *AppBranchRunStepsTestSuite) TestNewVersionNamesBuildsStepPackageAppVersion() {
	s.stubActivities(app.AppBranchRunTypeGit)

	result := s.generate(map[string]string{
		"app_branch_id": "branch-1",
		"run_id":        "run-1",
		"config_id":     "config-1",
	})

	s.Contains(stepNames(result), "package app version", "the builds step must be renamed under the new workflow version")
	s.NotContains(stepNames(result), "building components and sandbox", "the old step name must not appear once the new version is in effect")
}

func (s *AppBranchRunStepsTestSuite) TestNewVersionNamesSkippedBuildsStepPackageAppVersionSkipped() {
	s.stubActivities(app.AppBranchRunTypeManual)

	result := s.generate(map[string]string{
		"app_branch_id": "branch-1",
		"run_id":        "run-1",
		"config_id":     "config-1",
		"app_config_id": "cfg-1",
		"skip_builds":   "true",
	})

	s.Contains(stepNames(result), "package app version (skipped)", "the skipped builds step must be renamed under the new workflow version")
	s.NotContains(stepNames(result), "building components and sandbox (skipped)")
}

func (s *AppBranchRunStepsTestSuite) TestReplayOfOldHistoryKeepsOldBuildsStepName() {
	s.stubActivities(app.AppBranchRunTypeGit)
	s.env.OnGetVersion(packageAppVersionStepVersion, workflow.DefaultVersion, 1).Return(workflow.DefaultVersion)

	result := s.generate(map[string]string{
		"app_branch_id": "branch-1",
		"run_id":        "run-1",
		"config_id":     "config-1",
	})

	s.Contains(stepNames(result), "building components and sandbox", "a pre-upgrade history replay must keep the old step name")
}
