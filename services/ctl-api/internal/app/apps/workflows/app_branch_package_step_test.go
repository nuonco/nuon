package workflows

import (
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// Covers the plan's "Test writer C" table rows for the package-app-version
// step rename:
//
//   - New workflow version generates steps: step is named "package app
//     version", and "package app version (skipped)" when builds are
//     skipped.
//   - Replay of a history from before the change: step keeps the name
//     "building components and sandbox".
//
// The version-gate change ID is app-branch-package-app-version-step-v1. It
// does not exist in production yet, so workflow.GetVersion always returns
// workflow.DefaultVersion and the step keeps its old name -- these tests are
// expected to fail the "new version" assertions until the gate is added.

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

// TestReplayOfOldHistoryKeepsOldBuildsStepName guards the row: "Replay of a
// history from before the change | Step keeps the name 'building components
// and sandbox'". The test harness's workflow.GetVersion calls always return
// workflow.DefaultVersion (there is no recorded marker history here), which
// is exactly the old-history behavior, so this assertion already holds and
// must keep holding once the version gate for
// app-branch-package-app-version-step-v1 is added.
func (s *AppBranchRunStepsTestSuite) TestReplayOfOldHistoryKeepsOldBuildsStepName() {
	s.stubActivities(app.AppBranchRunTypeGit)

	result := s.generate(map[string]string{
		"app_branch_id": "branch-1",
		"run_id":        "run-1",
		"config_id":     "config-1",
	})

	s.Contains(stepNames(result), "building components and sandbox", "a pre-upgrade history replay must keep the old step name")
}
