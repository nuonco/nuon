package activities

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

func TestWaitForMarketplaceSandboxArtifact(t *testing.T) {
	pending := &ResolveMarketplaceOCIArtifactResponse{Pending: true, ChangeSetID: "cs-1"}
	published := &ResolveMarketplaceOCIArtifactResponse{CopySource: true, Outputs: state.OCIArtifactOutputs{Repository: "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/nuon-sandbox", Digest: "sha256:abc"}}
	unreachable := &ResolveMarketplaceOCIArtifactResponse{Pending: true, ChangeSetID: "cs-1", RefreshError: "InvalidIdentityToken"}
	for name, tc := range map[string]struct {
		responses []*ResolveMarketplaceOCIArtifactResponse
		statuses  int
		published bool
		wantErr   string
	}{
		"waits out a long scan":      {append(repeatResponse(pending, 60), published), 2, true, ""},
		"rides out failed checks":    {append(append(repeatResponse(unreachable, 19), pending), append(repeatResponse(unreachable, 19), published)...), 2, true, ""},
		"seller stays unreachable":   {repeatResponse(unreachable, 20), 1, false, "unable to check the AWS Marketplace scan for sandbox run run: InvalidIdentityToken"},
		"published already":          {[]*ResolveMarketplaceOCIArtifactResponse{published}, 0, true, ""},
		"not released":               {[]*ResolveMarketplaceOCIArtifactResponse{{}}, 0, false, ""},
		"scan ends without an image": {[]*ResolveMarketplaceOCIArtifactResponse{pending, {}}, 1, false, "without a published image for sandbox run run"},
	} {
		t.Run(name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetWorkerOptions(worker.Options{DeadlockDetectionTimeout: time.Minute})
			for _, res := range tc.responses {
				env.OnActivity(new(Activities).ResolveMarketplaceSandboxArtifact, mock.Anything, mock.Anything).Return(res, nil).Once()
			}
			var statuses []UpdateRunStatusRequest
			env.OnActivity(new(Activities).UpdateRunStatus, mock.Anything, mock.Anything).Return(func(_ context.Context, req UpdateRunStatusRequest) error {
				statuses = append(statuses, req)
				return nil
			}).Maybe()
			var shown []string
			env.OnActivity(new(statusactivities.Activities).UpdateRunStatusV2, mock.Anything, mock.Anything).Return(func(_ context.Context, req statusactivities.UpdateRunStatusV2Request) error {
				shown = append(shown, req.StatusDescription)
				return nil
			}).Maybe()
			env.ExecuteWorkflow(func(ctx workflow.Context) (*ResolveMarketplaceOCIArtifactResponse, error) {
				return WaitForMarketplaceSandboxArtifact(ctx, &ResolveMarketplaceSandboxArtifactRequest{InstallID: "install", SandboxBuildID: "build"}, "run", MarketplaceScanTimeout)
			})
			env.AssertExpectations(t)
			require.Len(t, statuses, tc.statuses)
			require.Len(t, shown, tc.statuses, "the dashboard reads the v2 status")
			for _, status := range statuses {
				require.Equal(t, "run", status.RunID)
				require.Equal(t, app.SandboxRunStatusPlanning, status.Status)
			}
			if tc.wantErr != "" {
				require.ErrorContains(t, env.GetWorkflowError(), tc.wantErr)
				return
			}
			var res ResolveMarketplaceOCIArtifactResponse
			require.NoError(t, env.GetWorkflowResult(&res))
			require.Equal(t, tc.published, res.CopySource)
		})
	}
}

func repeatResponse(res *ResolveMarketplaceOCIArtifactResponse, n int) []*ResolveMarketplaceOCIArtifactResponse {
	out := make([]*ResolveMarketplaceOCIArtifactResponse, n)
	for i := range out {
		out[i] = res
	}
	return out
}
