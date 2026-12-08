package imagemetadata

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/pkg/errors"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/sdks/nuon-runner-go/models"

	"github.com/nuonco/nuon/pkg/oci/metadata"
	"github.com/nuonco/nuon/pkg/oci/updatepolicy"
	pkgctx "github.com/nuonco/nuon/pkg/runner/ctx"
	"github.com/nuonco/nuon/pkg/runner/oci"
)

func (h *handler) Exec(ctx context.Context, job *models.AppRunnerJob, jobExecution *models.AppRunnerJobExecution) error {
	l, err := pkgctx.Logger(ctx)
	if err != nil {
		return err
	}

	plan := h.state.plan

	// The plan's tag is ignored when an update_policy constraint is set: the
	// runner lists tags from the source registry and semver-selects the
	// highest match, mirroring how the container image build resolves its
	// source ref. Policy evaluation then runs against the selected tag's
	// metadata.
	fetchTag := plan.Tag
	if plan.UpdatePolicy != "" {
		l.Info("resolving image tag with update_policy",
			zap.String("repository", plan.Registry.Repository),
			zap.String("update_policy", plan.UpdatePolicy),
		)
		tags, err := h.ociResolve.Tags(ctx, plan.Registry)
		if err != nil {
			h.errRecorder.Record("list tags for update_policy", err)
			return fmt.Errorf("unable to list source tags: %w", err)
		}
		selected, err := updatepolicy.SelectHighestMatching(tags, plan.UpdatePolicy)
		if err != nil {
			h.errRecorder.Record("select tag for update_policy", err)
			return fmt.Errorf("unable to select tag for update_policy %q: %w", plan.UpdatePolicy, err)
		}
		l.Info("selected image tag for update_policy",
			zap.String("update_policy", plan.UpdatePolicy),
			zap.String("tag", selected),
			zap.Int("tag_count", len(tags)),
		)
		fetchTag = selected
	}

	l.Info("fetching image metadata",
		zap.String("repository", plan.Registry.Repository),
		zap.String("tag", fetchTag),
	)

	// Build fetch options
	fetchOpts := &metadata.FetchOptions{
		Image:                       plan.Registry.Repository,
		Tag:                         fetchTag,
		IncludeIndex:                plan.IncludeIndex,
		IncludeAttestationManifests: plan.IncludeAttestationManifests,
		IncludeAttestationLayers:    plan.IncludeAttestationLayers,
	}

	// Get registry auth if configured
	accessInfo, err := oci.FetchAccessInfo(ctx, plan.Registry)
	if err != nil {
		h.errRecorder.Record("get registry auth", err)
		return errors.Wrap(err, "unable to get registry auth")
	}
	fetchOpts.Image = accessInfo.RepositoryURI()
	if accessInfo.Auth != nil {
		fetchOpts.Auth = &metadata.RegistryAuth{
			ServerAddress: accessInfo.Auth.ServerAddress,
			Username:      accessInfo.Auth.Username,
			Password:      accessInfo.Auth.Password,
		}
	}

	// Fetch the metadata
	imgMetadata, err := metadata.FetchImageMetadata(ctx, fetchOpts)
	if err != nil {
		h.errRecorder.Record("fetch image metadata", err)
		return errors.Wrap(err, "unable to fetch image metadata")
	}
	h.state.metadata = imgMetadata

	l.Info("image metadata fetched successfully",
		zap.String("digest", imgMetadata.Digest),
		zap.Bool("signed", imgMetadata.Signed),
		zap.Bool("has_sbom", imgMetadata.SBOM != nil && imgMetadata.SBOM.Present),
		zap.Int("attestations_count", len(imgMetadata.Attestations)),
	)

	// Serialize metadata to JSON and gzip it
	metadataJSON, err := json.Marshal(imgMetadata)
	if err != nil {
		h.errRecorder.Record("marshal metadata", err)
		return errors.Wrap(err, "unable to marshal image metadata")
	}

	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(metadataJSON); err != nil {
		h.errRecorder.Record("gzip metadata", err)
		return errors.Wrap(err, "unable to gzip image metadata")
	}
	if err := gw.Close(); err != nil {
		h.errRecorder.Record("close gzip writer", err)
		return errors.Wrap(err, "unable to close gzip writer")
	}

	// Base64 encode the gzipped content for the API
	contentsCompressed := base64.URLEncoding.EncodeToString(buf.Bytes())

	// Write job execution result with compressed metadata
	resultReq := &models.ServiceCreateRunnerJobExecutionResultRequest{
		Success:            true,
		ContentsCompressed: contentsCompressed,
	}
	if _, err := h.apiClient.CreateJobExecutionResult(ctx, job.ID, jobExecution.ID, resultReq); err != nil {
		h.errRecorder.Record("write job execution result", err)
	}

	return nil
}
