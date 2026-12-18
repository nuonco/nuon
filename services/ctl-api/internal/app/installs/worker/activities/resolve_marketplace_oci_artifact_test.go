package activities

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func TestWaitForMarketplaceOCIArtifact(t *testing.T) {
	for name, tc := range map[string]struct {
		second  ResolveMarketplaceOCIArtifactResponse
		wantErr string
	}{
		"published":          {second: ResolveMarketplaceOCIArtifactResponse{CopySource: true}},
		"pending disappears": {wantErr: "without a published image"},
		"timeout":            {second: ResolveMarketplaceOCIArtifactResponse{Pending: true}, wantErr: "timed out"},
	} {
		t.Run(name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetWorkerOptions(worker.Options{DeadlockDetectionTimeout: time.Minute})
			resolve := new(Activities).ResolveMarketplaceOCIArtifact
			env.OnActivity(resolve, mock.Anything, mock.Anything).Return(&ResolveMarketplaceOCIArtifactResponse{Pending: true}, nil).Once()
			env.OnActivity(resolve, mock.Anything, mock.Anything).Return(&tc.second, nil).Once()
			env.ExecuteWorkflow(WaitForMarketplaceOCIArtifact, &ResolveMarketplaceOCIArtifactRequest{InstallDeployID: "deploy", InstallID: "install"}, 30*time.Second)
			env.AssertExpectations(t)
			if tc.wantErr != "" {
				require.ErrorContains(t, env.GetWorkflowError(), tc.wantErr)
				return
			}
			var res ResolveMarketplaceOCIArtifactResponse
			require.NoError(t, env.GetWorkflowResult(&res))
			require.True(t, res.CopySource)
		})
	}
}

func TestMarketplaceImageSource(t *testing.T) {
	cfg := &app.AppAWSMarketplaceConfig{RepositoryPrefix: "acme/addon"}
	repo := app.AWSMarketplaceECRDomain + "/acme/addon/api"
	digest := "sha256:" + strings.Repeat("a", 64)
	for name, tc := range map[string]struct {
		repository, digest, changeSet string
		failed, pending, copySource   bool
		artifact                      bool
		wantErr                       string
	}{
		"unpublished":        {},
		"pending":            {changeSet: "scan", pending: true},
		"failed":             {changeSet: "scan", failed: true, wantErr: "scan failed"},
		"published":          {repository: repo, digest: digest, copySource: true},
		"missing digest":     {repository: repo, wantErr: "digest"},
		"missing repository": {digest: digest, wantErr: "repository"},
		"digest mismatch":    {repository: repo, digest: "sha256:" + strings.Repeat("b", 64), wantErr: "digest"},
		"wrong domain":       {repository: "registry.example.com/acme/addon/api", digest: digest, wantErr: "repository"},
		"similar prefix":     {repository: app.AWSMarketplaceECRDomain + "/acme/addon2/api", digest: digest, wantErr: "repository"},
		"tagged repository":  {repository: repo + ":latest", digest: digest, wantErr: "repository"},
		"path traversal":     {repository: repo + "/../other", digest: digest, wantErr: "repository"},
		"artifact pending":   {digest: digest, changeSet: "scan", artifact: true, pending: true},
		"artifact published": {repository: repo, digest: digest, artifact: true, copySource: true},
	} {
		t.Run(name, func(t *testing.T) {
			sourceDigest := digest
			if tc.artifact {
				sourceDigest = ""
			}
			res, err := marketplaceImageSource(cfg, &app.ComponentBuild{
				SourceDigest: sourceDigest, MarketplaceRepository: tc.repository, MarketplaceDigest: tc.digest,
				MarketplaceChangeSetID: tc.changeSet, MarketplaceScanFailed: tc.failed,
			})
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.False(t, res.Resolved)
			require.Equal(t, tc.pending, res.Pending)
			require.Equal(t, tc.copySource, res.CopySource)
			if tc.copySource {
				require.Equal(t, repo, res.Outputs.Repository)
				require.Equal(t, digest, res.Outputs.Digest)
			}
		})
	}
}
