package apps

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/bins/cli/internal/config"
	"github.com/nuonco/nuon/pkg/oci/marketplacecopy"
	"github.com/nuonco/nuon/sdks/nuon-go"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func TestMarketplaceRunnerRefs(t *testing.T) {
	target := &models.ServiceAWSMarketplaceRunnerImageTarget{
		Repository:       "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/enterprise/runner",
		SourceRepository: "public.ecr.aws/nuon/runner",
		SourceTag:        "0.19.700",
	}
	cases := map[string]struct {
		target  *models.ServiceAWSMarketplaceRunnerImageTarget
		opts    MarketplaceRunnerRelease
		wantSrc string
		wantDst string
		wantErr string
	}{
		"defaults from the control plane": {
			target:  target,
			wantSrc: "public.ecr.aws/nuon/runner:0.19.700",
			wantDst: "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/enterprise/runner:0.19.700",
		},
		"flags override": {
			target:  target,
			opts:    MarketplaceRunnerRelease{Tag: "0.19.701", Source: "ghcr.io/acme/runner", Repository: "acme/enterprise/nuon-runner"},
			wantSrc: "ghcr.io/acme/runner:0.19.701",
			wantDst: "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/enterprise/nuon-runner:0.19.701",
		},
		"full marketplace repository": {
			target:  target,
			opts:    MarketplaceRunnerRelease{Repository: "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/other"},
			wantSrc: "public.ecr.aws/nuon/runner:0.19.700",
			wantDst: "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/other:0.19.700",
		},
		"repository outside marketplace": {
			target:  target,
			opts:    MarketplaceRunnerRelease{Repository: "123456789012.dkr.ecr.us-west-2.amazonaws.com/acme/runner"},
			wantErr: "AWS Marketplace registry",
		},
		"latest is refused": {
			target:  &models.ServiceAWSMarketplaceRunnerImageTarget{Repository: target.Repository, SourceRepository: target.SourceRepository, SourceTag: "latest"},
			wantErr: "--runner-tag",
		},
		"no repository prefix": {
			target:  &models.ServiceAWSMarketplaceRunnerImageTarget{SourceRepository: target.SourceRepository, SourceTag: "0.19.700"},
			wantErr: "repository_prefix",
		},
		"source with a tag": {
			target:  target,
			opts:    MarketplaceRunnerRelease{Source: "public.ecr.aws/nuon/runner:0.19.700"},
			wantErr: "invalid runner source",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			src, dst, err := marketplaceRunnerRefs(tc.target, &tc.opts)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantSrc, src.String())
			require.Equal(t, tc.wantDst, dst.String())
		})
	}
}

func TestMarketplaceRunnerReleaseCopies(t *testing.T) {
	require.False(t, (&MarketplaceRunnerRelease{}).Copies())
	require.False(t, (&MarketplaceRunnerRelease{AWSProfile: "seller", DryRun: true}).Copies())
	require.True(t, (&MarketplaceRunnerRelease{Copy: true}).Copies())
	require.True(t, (&MarketplaceRunnerRelease{Tag: "0.19.700"}).Copies())
	require.True(t, (&MarketplaceRunnerRelease{Source: "ghcr.io/acme/runner"}).Copies())
	require.True(t, (&MarketplaceRunnerRelease{Repository: "acme/enterprise/runner"}).Copies())
}

const (
	testRunnerRepository = "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/enterprise/runner"
	testRunnerDigest     = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testSourceDigest     = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	testOtherDigest      = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	testProductID        = "prod-container"
)

type releaseTestClient struct {
	nuon.Client
	targets   []*models.ServiceAWSMarketplaceImageTarget
	events    []string
	statuses  []string
	polls     int
	noProduct bool
	recorded  *models.ServiceCreateAWSMarketplaceRunnerImageRequest
	recordErr error
	published *models.ServiceCreateAWSMarketplaceContainerVersionRequest

	artifactDigestSuffix string
	artifactAction       string
}

func (c *releaseTestClient) GetApp(_ context.Context, appID string) (*models.AppApp, error) {
	return &models.AppApp{ID: appID}, nil
}

func (c *releaseTestClient) GetAppAWSMarketplaceImages(context.Context, string) ([]*models.ServiceAWSMarketplaceImageTarget, error) {
	c.events = append(c.events, "targets")
	return c.targets, nil
}

func (c *releaseTestClient) CopyAppAWSMarketplaceArtifact(_ context.Context, _, buildID string, dryRun bool) (*models.ServiceAWSMarketplaceArtifactCopy, error) {
	if dryRun {
		c.events = append(c.events, "artifact-dry-run:"+buildID)
	} else {
		c.events = append(c.events, "artifact:"+buildID)
	}
	for _, target := range c.targets {
		if target.BuildID == buildID {
			return &models.ServiceAWSMarketplaceArtifactCopy{BuildID: buildID, Digest: target.Digest + c.artifactDigestSuffix, Action: cmp.Or(c.artifactAction, "copied")}, nil
		}
	}
	return nil, fmt.Errorf("unknown build %s", buildID)
}

func (c *releaseTestClient) GetAppAWSMarketplaceRunnerImage(context.Context, string) (*models.ServiceAWSMarketplaceRunnerImageTarget, error) {
	target := &models.ServiceAWSMarketplaceRunnerImageTarget{
		ContainerProductID: testProductID,
		Repository:         testRunnerRepository,
		SourceRepository:   "public.ecr.aws/nuon/runner",
		SourceTag:          "0.19.700",
	}
	if c.noProduct {
		target.ContainerProductID = ""
	}
	return target, nil
}

func (c *releaseTestClient) CreateAppAWSMarketplaceContainerVersion(_ context.Context, _ string, req *models.ServiceCreateAWSMarketplaceContainerVersionRequest) (*models.AwsmarketplaceChangeSet, error) {
	c.events = append(c.events, "publish")
	c.published = req
	return &models.AwsmarketplaceChangeSet{ID: "cs-1", Name: "nuon-container-" + req.Version, Status: "PREPARING"}, nil
}

func (c *releaseTestClient) GetAppAWSMarketplaceChangeSet(_ context.Context, _, id string) (*models.AwsmarketplaceChangeSet, error) {
	status := "PREPARING"
	if len(c.statuses) > 0 {
		status = c.statuses[min(c.polls, len(c.statuses)-1)]
	}
	c.polls++
	c.events = append(c.events, "poll:"+status)
	return &models.AwsmarketplaceChangeSet{ID: id, Status: status, FailureDescription: "scan failed"}, nil
}

func (c *releaseTestClient) CreateAppAWSMarketplaceRunnerImage(_ context.Context, _ string, req *models.ServiceCreateAWSMarketplaceRunnerImageRequest) (*models.ServiceAWSMarketplaceRunnerImageRecorded, error) {
	c.events = append(c.events, "record")
	if c.recordErr != nil {
		return nil, c.recordErr
	}
	c.recorded = req
	return &models.ServiceAWSMarketplaceRunnerImageRecorded{UpdatedRunnerGroups: 3}, nil
}

type releaseHarness struct {
	appCopies []marketplacecopy.Request
	client    *releaseTestClient
	service   *Service
	copyReq   *marketplacecopy.Request
	copies    int
	tagDigest string
	versions  []string
}

func newReleaseHarness(t *testing.T) *releaseHarness {
	t.Helper()
	machineOutput(t)

	h := &releaseHarness{client: &releaseTestClient{}, tagDigest: testRunnerDigest}
	h.service = &Service{api: h.client, cfg: &config.Config{}}

	prevAppCopy := releaseCopyAppImage
	t.Cleanup(func() { releaseCopyAppImage = prevAppCopy })
	releaseCopyAppImage = func(_ context.Context, req marketplacecopy.Request) (*marketplacecopy.Result, error) {
		h.appCopies = append(h.appCopies, req)
		h.client.events = append(h.client.events, "app:"+req.Destination.TagStr())
		return &marketplacecopy.Result{
			Source: req.Source.String(), Repository: req.Destination.Context().Name(),
			Tag: req.Destination.TagStr(), DryRun: req.DryRun,
		}, nil
	}

	prevInterval, prevAuth, prevCopy, prevDigest, prevProduct := marketplaceReleasePollInterval, releaseDestinationAuth, releaseCopy, releaseImageDigest, releaseContainerProduct
	t.Cleanup(func() {
		marketplaceReleasePollInterval, releaseDestinationAuth, releaseCopy, releaseImageDigest, releaseContainerProduct = prevInterval, prevAuth, prevCopy, prevDigest, prevProduct
	})
	marketplaceReleasePollInterval = 5 * time.Millisecond
	releaseDestinationAuth = func(context.Context, string) (authn.Authenticator, error) { return authn.Anonymous, nil }
	releaseCopy = func(_ context.Context, req marketplacecopy.Request) (*marketplacecopy.Result, error) {
		h.copies++
		h.copyReq = &req
		h.client.events = append(h.client.events, "copy")
		return &marketplacecopy.Result{
			Source:       req.Source.String(),
			SourceDigest: testSourceDigest,
			Repository:   req.Destination.Context().Name(),
			Tag:          req.Destination.TagStr(),
			Digest:       testRunnerDigest,
			Action:       marketplacecopy.ActionCopied,
			DryRun:       req.DryRun,
		}, nil
	}
	releaseImageDigest = func(context.Context, name.Tag, string) (string, error) {
		h.client.events = append(h.client.events, "digest")
		return h.tagDigest, nil
	}
	releaseContainerProduct = func(_ context.Context, productID, _ string) (map[string]any, error) {
		h.client.events = append(h.client.events, "product")
		require.Equal(t, testProductID, productID)
		return containerProductEntity(h.versions...), nil
	}
	return h
}

func containerProductEntity(images ...string) map[string]any {
	var versions []any
	for _, img := range images {
		versions = append(versions, map[string]any{
			"Id":           "version-" + img,
			"VersionTitle": "1.0.0",
			"Sources": []any{map[string]any{
				"Type":   "DockerImages",
				"Id":     "source-1",
				"Images": []any{img},
			}},
			"DeliveryOptions": []any{map[string]any{
				"Id":       "do-1",
				"Type":     "ElasticContainerRegistry",
				"SourceId": "source-1",
				"Title":    "Container images",
			}},
		})
	}
	return map[string]any{"Versions": versions}
}

func (h *releaseHarness) release(runner MarketplaceRunnerRelease, timeout time.Duration) error {
	req := &models.ServiceCreateAWSMarketplaceContainerVersionRequest{Version: "1.0.0"}
	return h.service.MarketplaceRelease(context.Background(), "app1", req, &runner, false, timeout, true)
}

func (h *releaseHarness) recordOnly(runner MarketplaceRunnerRelease) error {
	runner.RecordOnly = true
	return h.service.MarketplaceRelease(context.Background(), "app1", &models.ServiceCreateAWSMarketplaceContainerVersionRequest{}, &runner, false, time.Minute, true)
}

func TestMarketplaceReleaseWithoutRunnerKeepsImageOnlyBehavior(t *testing.T) {
	image := "709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/enterprise/api:1.0.0"

	t.Run("no wait prints the change set", func(t *testing.T) {
		h := newReleaseHarness(t)
		var err error
		out := captureStdout(t, func() {
			err = h.service.MarketplaceRelease(context.Background(), "app1", &models.ServiceCreateAWSMarketplaceContainerVersionRequest{Version: "1.0.0", Images: []string{image}}, &MarketplaceRunnerRelease{}, false, 2*time.Hour, true)
		})
		require.NoError(t, err)
		require.Equal(t, []string{"publish"}, h.client.events)
		require.Zero(t, h.copies)
		require.Equal(t, []string{image}, h.client.published.Images)

		var got map[string]any
		require.NoError(t, json.Unmarshal([]byte(out), &got))
		require.Equal(t, map[string]any{"id": "cs-1", "name": "nuon-container-1.0.0", "status": "PREPARING", "changes": nil, "error_details": nil, "errors": nil}, got)
	})

	t.Run("wait prints the final change set without recording", func(t *testing.T) {
		h := newReleaseHarness(t)
		h.client.statuses = []string{"APPLYING", "SUCCEEDED"}
		var err error
		out := captureStdout(t, func() {
			err = h.service.MarketplaceRelease(context.Background(), "app1", &models.ServiceCreateAWSMarketplaceContainerVersionRequest{Version: "1.0.0", Images: []string{image}}, &MarketplaceRunnerRelease{AWSProfile: "seller"}, true, 2*time.Hour, true)
		})
		require.NoError(t, err)
		require.Equal(t, []string{"publish", "poll:APPLYING", "poll:SUCCEEDED"}, h.client.events)
		require.Nil(t, h.client.recorded)
		require.Contains(t, out, `"status":"SUCCEEDED"`)
		require.NotContains(t, out, `"runner"`)
	})

	t.Run("images are required without --runner", func(t *testing.T) {
		h := newReleaseHarness(t)
		err := h.release(MarketplaceRunnerRelease{}, time.Minute)
		require.ErrorContains(t, err, "nothing to release")
		require.ErrorContains(t, err, "--runner")
		require.Empty(t, h.client.events)
	})
}

func TestMarketplaceReleaseAppImages(t *testing.T) {
	api := &models.ServiceAWSMarketplaceImageTarget{BuildID: "bld1", Source: "ghcr.io/acme/api@" + testSourceDigest, Destination: marketplacecopy.Registry + "/acme/api:bld1"}
	worker := &models.ServiceAWSMarketplaceImageTarget{BuildID: "bld2", Source: "ghcr.io/acme/worker@" + testOtherDigest, Destination: marketplacecopy.Registry + "/acme/worker:bld2"}
	opts := MarketplaceRunnerRelease{AppImages: true, AWSProfile: "seller"}

	t.Run("copies by digest and waits without a runner", func(t *testing.T) {
		h := newReleaseHarness(t)
		h.client.targets = []*models.ServiceAWSMarketplaceImageTarget{api, worker}
		h.client.statuses = []string{"APPLYING", "SUCCEEDED"}
		seller := &authn.Basic{Username: "seller"}
		releaseDestinationAuth = func(_ context.Context, profile string) (authn.Authenticator, error) {
			require.Equal(t, "seller", profile)
			return seller, nil
		}
		require.NoError(t, h.release(opts, time.Minute))
		require.Equal(t, []string{"targets", "app:bld1", "app:bld2", "publish", "poll:APPLYING", "poll:SUCCEEDED"}, h.client.events)
		require.Equal(t, []string{api.BuildID, worker.BuildID}, h.client.published.AppBuildIds)
		require.Equal(t, []string{api.Destination, worker.Destination}, h.client.published.Images)
		require.Len(t, h.appCopies, 2)
		for i, req := range h.appCopies {
			require.IsType(t, name.Digest{}, req.Source)
			require.Equal(t, h.client.targets[i].Source, req.Source.String())
			require.Equal(t, authn.DefaultKeychain, req.SourceKeychain)
			require.True(t, req.AnonymousSourceFallback)
			require.Same(t, seller, req.DestinationAuth)
			require.Nil(t, req.SourceOptions)
			require.Nil(t, req.DestinationOptions)
		}
	})

	t.Run("combines runner and manual images without repeating destinations", func(t *testing.T) {
		h := newReleaseHarness(t)
		h.client.targets = []*models.ServiceAWSMarketplaceImageTarget{api, worker}
		h.client.statuses = []string{"SUCCEEDED"}
		manual := marketplacecopy.Registry + "/acme/extra:v1"
		req := &models.ServiceCreateAWSMarketplaceContainerVersionRequest{Version: "1.0.0", Images: []string{manual, api.Destination}}
		require.NoError(t, h.service.MarketplaceRelease(context.Background(), "app1", req, &MarketplaceRunnerRelease{AppImages: true, Copy: true}, false, time.Minute, true))
		require.Equal(t, []string{testRunnerRepository + ":0.19.700", manual, api.Destination, worker.Destination}, h.client.published.Images)
		require.Equal(t, []string{api.BuildID, worker.BuildID}, h.client.published.AppBuildIds)
		require.NotNil(t, h.client.recorded)
	})

	t.Run("asks the API to copy artifacts", func(t *testing.T) {
		tf := &models.ServiceAWSMarketplaceImageTarget{BuildID: "bld3", Kind: "artifact", Digest: testOtherDigest, Source: "111122223333.dkr.ecr.us-west-2.amazonaws.com/acme/app@" + testOtherDigest, Destination: marketplacecopy.Registry + "/acme/infra:bld3"}
		h := newReleaseHarness(t)
		h.client.targets = []*models.ServiceAWSMarketplaceImageTarget{api, tf}
		h.client.statuses = []string{"SUCCEEDED"}
		require.NoError(t, h.release(opts, time.Minute))
		require.Equal(t, []string{"targets", "app:bld1", "artifact:bld3", "publish", "poll:SUCCEEDED"}, h.client.events)
		require.Len(t, h.appCopies, 1)
		require.Equal(t, []string{api.Destination, tf.Destination}, h.client.published.Images)
		require.Equal(t, []string{api.BuildID, tf.BuildID}, h.client.published.AppBuildIds)

		h = newReleaseHarness(t)
		h.client.targets = []*models.ServiceAWSMarketplaceImageTarget{tf}
		h.client.artifactAction = "unchanged"
		require.NoError(t, h.release(MarketplaceRunnerRelease{AppImages: true, DryRun: true}, time.Minute))
		require.Equal(t, []string{"targets", "artifact-dry-run:bld3"}, h.client.events)
		require.Nil(t, h.client.published)

		dst, err := name.NewTag(tf.Destination)
		require.NoError(t, err)
		res, err := h.service.copyMarketplaceArtifact(context.Background(), "app1", tf, dst, true)
		require.NoError(t, err)
		require.Equal(t, marketplacecopy.ActionUnchanged, res.Action, "dry run reports what the registry already has")
		require.True(t, res.DryRun)

		h = newReleaseHarness(t)
		h.client.targets = []*models.ServiceAWSMarketplaceImageTarget{tf}
		h.client.artifactDigestSuffix = "0"
		require.ErrorContains(t, h.release(opts, time.Minute), "was copied as")
		require.Nil(t, h.client.published)
	})

	t.Run("failed scan fails release", func(t *testing.T) {
		h := newReleaseHarness(t)
		h.client.targets = []*models.ServiceAWSMarketplaceImageTarget{api}
		h.client.statuses = []string{"FAILED"}
		require.ErrorContains(t, h.release(opts, time.Minute), "ended FAILED")
	})

	t.Run("dry run does not publish", func(t *testing.T) {
		h := newReleaseHarness(t)
		h.client.targets = []*models.ServiceAWSMarketplaceImageTarget{api}
		require.NoError(t, h.release(MarketplaceRunnerRelease{AppImages: true, DryRun: true}, time.Minute))
		require.True(t, h.appCopies[0].DryRun)
		require.Nil(t, h.client.published)
	})

	t.Run("rejects invalid options and unpinned sources before copying", func(t *testing.T) {
		h := newReleaseHarness(t)
		require.ErrorContains(t, h.recordOnly(opts), "--app-images")
		require.ErrorContains(t, h.release(opts, 0), "--timeout")
		require.Empty(t, h.client.events)
		require.ErrorContains(t, h.release(opts, time.Minute), "no images")
		h.client.targets = []*models.ServiceAWSMarketplaceImageTarget{{BuildID: api.BuildID, Source: "ghcr.io/acme/api:latest", Destination: api.Destination}}
		require.ErrorContains(t, h.release(opts, time.Minute), "invalid app image source")
		require.Empty(t, h.appCopies)
		require.Nil(t, h.client.published)
	})
}

func TestMarketplaceReleaseRecordsOnlyAfterChangeSetSucceeds(t *testing.T) {
	h := newReleaseHarness(t)
	h.client.statuses = []string{"PREPARING", "APPLYING", "SUCCEEDED"}

	var err error
	out := captureStdout(t, func() { err = h.release(MarketplaceRunnerRelease{Copy: true}, time.Minute) })
	require.NoError(t, err)

	require.Equal(t, []string{"copy", "publish", "poll:PREPARING", "poll:APPLYING", "poll:SUCCEEDED", "digest", "record"}, h.client.events)
	require.Equal(t, []string{testRunnerRepository + ":0.19.700"}, h.client.published.Images)
	require.Equal(t, &models.ServiceCreateAWSMarketplaceRunnerImageRequest{
		Repository:   testRunnerRepository,
		Tag:          "0.19.700",
		Digest:       testRunnerDigest,
		SourceImage:  "public.ecr.aws/nuon/runner:0.19.700",
		SourceDigest: testSourceDigest,
	}, h.client.recorded)

	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	require.Equal(t, "cs-1", got["id"])
	require.Equal(t, "SUCCEEDED", got["status"])
	require.Contains(t, got, "runner")
	require.Contains(t, got, "runner_image")
	require.Equal(t, []any{testRunnerRepository + ":0.19.700"}, got["images"])
}

func TestMarketplaceReleaseRunnerTagImpliesRunner(t *testing.T) {
	h := newReleaseHarness(t)
	h.client.statuses = []string{"SUCCEEDED"}

	require.NoError(t, h.release(MarketplaceRunnerRelease{Tag: "0.19.701"}, time.Minute))
	require.Equal(t, 1, h.copies)
	require.Equal(t, "0.19.701", h.copyReq.Destination.TagStr())
	require.Equal(t, "0.19.701", h.client.recorded.Tag)
}

func TestMarketplaceReleaseDoesNotRecordWhenTagMoved(t *testing.T) {
	h := newReleaseHarness(t)
	h.client.statuses = []string{"SUCCEEDED"}
	h.tagDigest = testOtherDigest

	err := h.release(MarketplaceRunnerRelease{Copy: true}, time.Minute)
	require.ErrorContains(t, err, "resolves to "+testOtherDigest)
	require.ErrorContains(t, err, "not recorded")
	require.Nil(t, h.client.recorded)
	require.NotContains(t, h.client.events, "record")
}

func TestMarketplaceReleaseDoesNotRecordWhenChangeSetFails(t *testing.T) {
	for _, status := range []string{"FAILED", "CANCELLED"} {
		t.Run(status, func(t *testing.T) {
			h := newReleaseHarness(t)
			h.client.statuses = []string{"PREPARING", status}

			err := h.release(MarketplaceRunnerRelease{Copy: true}, time.Minute)
			require.ErrorContains(t, err, "ended "+status)
			require.ErrorContains(t, err, "not recorded")
			require.ErrorContains(t, err, "run the same release command again")
			require.Nil(t, h.client.recorded)
			require.NotContains(t, h.client.events, "record")
		})
	}
}

func TestMarketplaceReleaseDoesNotRecordOnTimeout(t *testing.T) {
	h := newReleaseHarness(t)
	h.client.statuses = []string{"PREPARING"}

	err := h.release(MarketplaceRunnerRelease{Copy: true, AWSProfile: "seller"}, 60*time.Millisecond)
	require.ErrorContains(t, err, "did not finish")
	require.ErrorContains(t, err, "not recorded")
	require.ErrorContains(t, err, fmt.Sprintf("nuon marketplace release --record-only --app-id app1 --runner-tag 0.19.700 --runner-repository %s --aws-profile seller", testRunnerRepository))
	require.Nil(t, h.client.recorded)
	require.NotContains(t, h.client.events, "record")
	require.Contains(t, h.client.events, "publish")
}

func TestMarketplaceReleaseRejectsNonPositiveTimeoutBeforeCopying(t *testing.T) {
	h := newReleaseHarness(t)

	err := h.release(MarketplaceRunnerRelease{Copy: true}, 0)
	require.ErrorContains(t, err, "--timeout must be positive")
	require.Empty(t, h.client.events)
}

func TestMarketplaceReleaseRecordFailureTellsHowToRetry(t *testing.T) {
	h := newReleaseHarness(t)
	h.client.statuses = []string{"SUCCEEDED"}
	h.client.recordErr = errors.New("boom")

	err := h.release(MarketplaceRunnerRelease{Copy: true}, time.Minute)
	require.ErrorContains(t, err, "is published but recording")
	require.ErrorContains(t, err, "--record-only")
}

func TestMarketplaceReleaseDryRunWritesNothing(t *testing.T) {
	h := newReleaseHarness(t)

	require.NoError(t, h.release(MarketplaceRunnerRelease{Copy: true, DryRun: true}, time.Minute))
	require.Equal(t, []string{"copy"}, h.client.events)
	require.True(t, h.copyReq.DryRun)
	require.Nil(t, h.client.published)
	require.Nil(t, h.client.recorded)

	h = newReleaseHarness(t)
	h.versions = []string{testRunnerRepository + ":0.19.700"}
	require.NoError(t, h.recordOnly(MarketplaceRunnerRelease{DryRun: true}))
	require.Equal(t, []string{"digest", "product"}, h.client.events)
	require.Nil(t, h.client.recorded)
}

func TestMarketplaceReleaseRecordOnly(t *testing.T) {
	h := newReleaseHarness(t)
	h.versions = []string{"709825985650.dkr.ecr.us-east-1.amazonaws.com/acme/enterprise/api:1.0.0", testRunnerRepository + ":0.19.701"}

	var err error
	out := captureStdout(t, func() {
		err = h.recordOnly(MarketplaceRunnerRelease{Tag: "0.19.701", Repository: "acme/enterprise/runner"})
	})
	require.NoError(t, err)

	require.Equal(t, []string{"digest", "product", "record"}, h.client.events)
	require.Zero(t, h.copies)
	require.Nil(t, h.client.published)
	require.Equal(t, &models.ServiceCreateAWSMarketplaceRunnerImageRequest{
		Repository: testRunnerRepository,
		Tag:        "0.19.701",
		Digest:     testRunnerDigest,
	}, h.client.recorded)
	require.Contains(t, out, `"updated_runner_groups"`)
}

func TestMarketplaceReleaseRecordOnlyRequiresPublishedVersion(t *testing.T) {
	t.Run("image in no version", func(t *testing.T) {
		h := newReleaseHarness(t)
		h.versions = []string{testRunnerRepository + ":0.19.600"}

		err := h.recordOnly(MarketplaceRunnerRelease{})
		require.ErrorContains(t, err, "is not in any version of container product "+testProductID)
		require.Nil(t, h.client.recorded)
		require.NotContains(t, h.client.events, "record")
	})

	t.Run("no container product", func(t *testing.T) {
		h := newReleaseHarness(t)
		h.client.noProduct = true

		err := h.recordOnly(MarketplaceRunnerRelease{})
		require.ErrorContains(t, err, "container_product_id")
		require.Equal(t, []string{"digest"}, h.client.events)
	})
}

func TestMarketplaceReleaseRecordOnlyRejectsImages(t *testing.T) {
	h := newReleaseHarness(t)

	err := h.service.MarketplaceRelease(context.Background(), "app1", &models.ServiceCreateAWSMarketplaceContainerVersionRequest{Images: []string{"x"}}, &MarketplaceRunnerRelease{RecordOnly: true}, false, time.Minute, true)
	require.ErrorContains(t, err, "--record-only")
	require.Empty(t, h.client.events)
}

func TestMarketplaceReleaseRequiresVersion(t *testing.T) {
	h := newReleaseHarness(t)

	err := h.service.MarketplaceRelease(context.Background(), "app1", &models.ServiceCreateAWSMarketplaceContainerVersionRequest{}, &MarketplaceRunnerRelease{Copy: true}, false, time.Minute, true)
	require.ErrorContains(t, err, "--version")
	require.Empty(t, h.client.events)
}

func TestMarketplaceReleaseCopiesWithAnonymousSourceFallback(t *testing.T) {
	h := newReleaseHarness(t)
	h.client.statuses = []string{"SUCCEEDED"}

	require.NoError(t, h.release(MarketplaceRunnerRelease{Copy: true}, time.Minute))
	require.True(t, h.copyReq.AnonymousSourceFallback)
	require.Equal(t, authn.DefaultKeychain, h.copyReq.SourceKeychain)
	require.Empty(t, h.copyReq.SourceOptions)
}

func TestContainerProductPublishes(t *testing.T) {
	img := &marketplacecopy.Result{Repository: testRunnerRepository, Tag: "0.19.700", Digest: testRunnerDigest}

	require.True(t, containerProductPublishes(containerProductEntity(testRunnerRepository+":0.19.700"), img))
	require.True(t, containerProductPublishes(containerProductEntity(testRunnerRepository+"@"+testRunnerDigest), img))
	require.False(t, containerProductPublishes(containerProductEntity(testRunnerRepository+":0.19.7000"), img))
	require.False(t, containerProductPublishes(containerProductEntity(testRunnerRepository+"@"+testOtherDigest), img))
	require.False(t, containerProductPublishes(containerProductEntity(), img))
	require.False(t, containerProductPublishes(map[string]any{"Description": testRunnerRepository + ":0.19.700"}, img))
}
