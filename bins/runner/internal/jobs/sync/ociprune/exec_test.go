package ociprune

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	nuonrunner "github.com/nuonco/nuon/sdks/nuon-runner-go"
	"github.com/nuonco/nuon/sdks/nuon-runner-go/models"

	"github.com/nuonco/nuon/pkg/kube"
	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	pkgctx "github.com/nuonco/nuon/pkg/runner/ctx"
	"github.com/nuonco/nuon/pkg/runner/oci/prune"
)

type fakeRegistry struct {
	url        string
	manifests  []prune.Manifest
	deleted    [][]prune.Deletion
	failOnCall int
	deleteErr  error
	failDigest string
}

func (f *fakeRegistry) RepositoryURL() string {
	if f.url != "" {
		return f.url
	}
	return "123.dkr.ecr.us-east-1.amazonaws.com/inst"
}

func inUseEverywhere(in *prune.InUse) scanClusterFn {
	return func(ctx context.Context, ci *kube.ClusterInfo, repos []string) (map[string]*prune.InUse, error) {
		out := map[string]*prune.InUse{}
		for _, r := range repos {
			out[r] = in
		}
		return out, nil
	}
}

func (f *fakeRegistry) ListManifests(ctx context.Context) ([]prune.Manifest, error) {
	return f.manifests, nil
}

func (f *fakeRegistry) Delete(ctx context.Context, deletions []prune.Deletion) ([]string, []prune.DeleteFailure, error) {
	f.deleted = append(f.deleted, deletions)
	if f.deleteErr != nil && len(f.deleted) == f.failOnCall {
		return nil, nil, f.deleteErr
	}
	var out []string
	var failures []prune.DeleteFailure
	for _, d := range deletions {
		if d.Digest == f.failDigest {
			failures = append(failures, prune.DeleteFailure{Digest: d.Digest, Code: "InvalidImageDigest"})
			continue
		}
		out = append(out, d.Digest)
	}
	return out, failures, nil
}

type fakeClient struct {
	nuonrunner.Client
	results []*models.ServiceCreateRunnerJobExecutionResultRequest
}

func (f *fakeClient) CreateJobExecutionResult(ctx context.Context, jobID, jobExecutionID string, req *models.ServiceCreateRunnerJobExecutionResultRequest) (*models.AppRunnerJobExecutionResult, error) {
	if jobID != "job" || jobExecutionID != "exec" {
		return nil, fmt.Errorf("unexpected job %s execution %s", jobID, jobExecutionID)
	}
	f.results = append(f.results, req)
	return &models.AppRunnerJobExecutionResult{}, nil
}

func (f *fakeClient) last() *models.ServiceCreateRunnerJobExecutionResultRequest {
	if len(f.results) == 0 {
		return nil
	}
	return f.results[len(f.results)-1]
}

func newTestHandler(t *testing.T, dryRun bool, reg *fakeRegistry, scan scanClusterFn) (*handler, *fakeClient) {
	client := &fakeClient{}
	h := &handler{
		apiClient: client,
		openRegistry: func(ctx context.Context, cfg *configs.OCIRegistryRepository) (registry, error) {
			return reg, nil
		},
		scanCluster: scan,
		state: &handlerState{
			jobID:          "job",
			jobExecutionID: "exec",
			plan: &plantypes.PruneOCIPlan{
				Registry:    &configs.OCIRegistryRepository{},
				DryRun:      dryRun,
				OwnedTags:   []string{"bld-old", "bld-new"},
				MaxDeletes:  200,
				ClusterInfo: &kube.ClusterInfo{},
			},
		},
	}
	return h, client
}

func oldManifests() []prune.Manifest {
	old := time.Now().Add(-90 * 24 * time.Hour)
	return []prune.Manifest{
		{Digest: "sha256:old", Tags: []string{"bld-old"}, PushedAt: old},
		{Digest: "sha256:new", Tags: []string{"bld-new"}, PushedAt: old},
	}
}

func testCtx() context.Context {
	return pkgctx.SetLogger(context.Background(), zap.NewNop())
}

func TestExecClusterScanFailureDeletesNothing(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		reg := &fakeRegistry{manifests: oldManifests()}
		scanErr := errors.New("Unauthorized")
		h, client := newTestHandler(t, dryRun, reg, func(ctx context.Context, ci *kube.ClusterInfo, repos []string) (map[string]*prune.InUse, error) {
			return nil, scanErr
		})

		err := h.Exec(testCtx(), &models.AppRunnerJob{ID: "job"}, &models.AppRunnerJobExecution{ID: "exec"})
		got := client.last()

		require.ErrorIs(t, err, scanErr)
		assert.Empty(t, reg.deleted, "dry_run=%t", dryRun)
		assert.Nil(t, h.state.result)
		require.NotNil(t, got)
		assert.False(t, got.Success)
		assert.Equal(t, "scan cluster", got.ErrorMetadata["step"])
	}
}

func TestExecClusterScanSuccessDeletesUnused(t *testing.T) {
	reg := &fakeRegistry{manifests: oldManifests()}
	h, client := newTestHandler(t, false, reg, inUseEverywhere(&prune.InUse{Tags: []string{"bld-new"}}))

	err := h.Exec(testCtx(), &models.AppRunnerJob{ID: "job"}, &models.AppRunnerJobExecution{ID: "exec"})
	got := client.last()

	require.NoError(t, err)
	require.Len(t, reg.deleted, 1)
	assert.Equal(t, []prune.Deletion{{Repository: reg.RepositoryURL(), Digest: "sha256:old", Tags: []string{"bld-old"}}}, reg.deleted[0])

	require.NotNil(t, got)
	assert.True(t, got.Success)
	var res Result
	require.NoError(t, json.Unmarshal([]byte(got.Contents), &res))
	assert.Equal(t, OutcomePruned, res.Outcome)
	assert.Equal(t, []string{"sha256:old"}, res.Deleted)
	assert.Equal(t, 1, res.KeptByReason[prune.KeepReasonInUse])
}

func TestExecDeleteErrorKeepsRecordOfEarlierDeletes(t *testing.T) {
	old := time.Now().Add(-90 * 24 * time.Hour)
	deleteErr := errors.New("throttled")
	reg := &fakeRegistry{
		manifests: []prune.Manifest{
			{Digest: "sha256:idx", Tags: []string{"bld-old"}, PushedAt: old, Children: []string{"sha256:child"}},
			{Digest: "sha256:child", PushedAt: old},
		},
		failOnCall: 2,
		deleteErr:  deleteErr,
	}
	h, client := newTestHandler(t, false, reg, inUseEverywhere(&prune.InUse{}))

	err := h.Exec(testCtx(), &models.AppRunnerJob{ID: "job"}, &models.AppRunnerJobExecution{ID: "exec"})
	got := client.last()

	require.NoError(t, err)
	require.NotNil(t, got)
	assert.True(t, got.Success)
	var res Result
	require.NoError(t, json.Unmarshal([]byte(got.Contents), &res))
	assert.Equal(t, OutcomePartial, res.Outcome)
	assert.Equal(t, []string{"sha256:idx"}, res.Deleted)
	assert.Equal(t, "throttled", res.Message)
}

func TestExecImageFailureSkipsOnlyItsChildren(t *testing.T) {
	old := time.Now().Add(-90 * 24 * time.Hour)
	reg := &fakeRegistry{
		manifests: []prune.Manifest{
			{Digest: "sha256:bad", Tags: []string{"bld-old"}, PushedAt: old, Children: []string{"sha256:bad-child"}},
			{Digest: "sha256:bad-child", PushedAt: old},
			{Digest: "sha256:good", Tags: []string{"bld-new"}, PushedAt: old, Children: []string{"sha256:good-child"}},
			{Digest: "sha256:good-child", PushedAt: old},
		},
		failDigest: "sha256:bad",
	}
	h, client := newTestHandler(t, false, reg, inUseEverywhere(&prune.InUse{}))

	err := h.Exec(testCtx(), &models.AppRunnerJob{ID: "job"}, &models.AppRunnerJobExecution{ID: "exec"})
	got := client.last()

	require.NoError(t, err)
	require.NotNil(t, got)
	var res Result
	require.NoError(t, json.Unmarshal([]byte(got.Contents), &res))
	assert.Equal(t, OutcomePartial, res.Outcome)
	assert.ElementsMatch(t, []string{"sha256:good", "sha256:good-child"}, res.Deleted)
	assert.Equal(t, []string{"sha256:bad-child"}, res.Skipped)
	require.Len(t, res.Failures, 1)
	assert.Equal(t, "sha256:bad", res.Failures[0].Digest)
}

func TestExecPrunesEachRepositoryWithItsOwnTagsAndSharedBudget(t *testing.T) {
	old := time.Now().Add(-90 * 24 * time.Hour)
	api := &fakeRegistry{url: "us-docker.pkg.dev/p/inst/api", manifests: []prune.Manifest{
		{Digest: "sha256:a1", Tags: []string{"1.0"}, PushedAt: old},
		{Digest: "sha256:a2", Tags: []string{"2.0"}, PushedAt: old},
	}}
	web := &fakeRegistry{url: "us-docker.pkg.dev/p/inst/web", manifests: []prune.Manifest{
		{Digest: "sha256:w1", Tags: []string{"1.0"}, PushedAt: old},
		{Digest: "sha256:w2", Tags: []string{"3.0"}, PushedAt: old},
	}}
	regs := map[string]*fakeRegistry{"api": api, "web": web}

	h, client := newTestHandler(t, false, api, func(ctx context.Context, ci *kube.ClusterInfo, repos []string) (map[string]*prune.InUse, error) {
		assert.Equal(t, []string{api.url, web.url}, repos)
		return map[string]*prune.InUse{web.url: {Tags: []string{"3.0"}}}, nil
	})
	h.openRegistry = func(ctx context.Context, cfg *configs.OCIRegistryRepository) (registry, error) {
		return regs[cfg.Repository], nil
	}
	h.state.plan.MaxDeletes = 2
	h.state.plan.Repositories = []plantypes.PruneOCIRepository{
		{Registry: &configs.OCIRegistryRepository{Repository: "api"}, OwnedTags: []string{"1.0", "2.0"}, KeepTags: []string{"2.0"}},
		{Registry: &configs.OCIRegistryRepository{Repository: "web"}, OwnedTags: []string{"1.0", "3.0"}},
	}

	err := h.Exec(testCtx(), &models.AppRunnerJob{ID: "job"}, &models.AppRunnerJobExecution{ID: "exec"})
	require.NoError(t, err)

	var res Result
	require.NoError(t, json.Unmarshal([]byte(client.last().Contents), &res))
	assert.Equal(t, OutcomePruned, res.Outcome)
	assert.Equal(t, []string{"sha256:a1", "sha256:w1"}, res.Deleted)
	assert.Equal(t, 4, res.Manifests)
	require.Len(t, api.deleted, 1)
	assert.Equal(t, api.url, api.deleted[0][0].Repository)
	require.Len(t, web.deleted, 1)
	assert.Equal(t, "sha256:w1", web.deleted[0][0].Digest)
}

func TestExecSharedBudgetTruncatesLaterRepositories(t *testing.T) {
	old := time.Now().Add(-90 * 24 * time.Hour)
	api := &fakeRegistry{url: "api", manifests: []prune.Manifest{{Digest: "sha256:a1", Tags: []string{"1.0"}, PushedAt: old}}}
	web := &fakeRegistry{url: "web", manifests: []prune.Manifest{{Digest: "sha256:w1", Tags: []string{"1.0"}, PushedAt: old}}}
	regs := map[string]*fakeRegistry{"api": api, "web": web}

	h, client := newTestHandler(t, true, api, inUseEverywhere(&prune.InUse{}))
	h.openRegistry = func(ctx context.Context, cfg *configs.OCIRegistryRepository) (registry, error) {
		return regs[cfg.Repository], nil
	}
	h.state.plan.MaxDeletes = 1
	h.state.plan.Repositories = []plantypes.PruneOCIRepository{
		{Registry: &configs.OCIRegistryRepository{Repository: "api"}, OwnedTags: []string{"1.0"}},
		{Registry: &configs.OCIRegistryRepository{Repository: "web"}, OwnedTags: []string{"1.0"}},
	}

	require.NoError(t, h.Exec(testCtx(), &models.AppRunnerJob{ID: "job"}, &models.AppRunnerJobExecution{ID: "exec"}))
	var res Result
	require.NoError(t, json.Unmarshal([]byte(client.last().Contents), &res))
	require.Len(t, res.Planned, 1)
	assert.Equal(t, "api", res.Planned[0].Repository)
	assert.True(t, res.Truncated)
}
