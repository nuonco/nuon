package activities

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// TestDeriveCommentPhasesFindsBuildsPhaseForEitherStepName covers the plan's
// row: "Preview comment context with either step name | Builds phase status
// is found for both". previewBuildsStepName today only matches "building
// components and sandbox", so a history written under the renamed
// "package app version" step (change ID app-branch-package-app-version-step-v1)
// is invisible to deriveCommentPhases -- this must find the Builds phase
// under both names once the lookup accounts for the rename.
func TestDeriveCommentPhasesFindsBuildsPhaseForEitherStepName(t *testing.T) {
	for _, tc := range []struct {
		name     string
		stepName string
	}{
		{name: "old step name", stepName: "building components and sandbox"},
		{name: "new step name", stepName: "package app version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := []app.WorkflowStep{
				{
					Name:   tc.stepName,
					Status: app.CompositeStatus{Status: app.StatusSuccess},
				},
			}

			phases := deriveCommentPhases(app.AppBranchRunPreviewModeApply, steps, "cfg-1")

			require.Equal(t, PRCommentPhaseValid, phases.Builds, "the builds phase must be derived regardless of which step name the history used")
		})
	}
}
