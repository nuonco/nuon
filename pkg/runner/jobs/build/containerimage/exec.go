package containerimage

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/nuonco/nuon/sdks/nuon-runner-go/models"

	"github.com/nuonco/nuon/pkg/oci/imageref"
	signaturecfg "github.com/nuonco/nuon/pkg/oci/signature"
	"github.com/nuonco/nuon/pkg/oci/updatepolicy"
	pkgctx "github.com/nuonco/nuon/pkg/runner/ctx"
	"github.com/nuonco/nuon/pkg/runner/jobs/buildinputs"
	signatureverify "github.com/nuonco/nuon/pkg/runner/oci/signature"
	"github.com/nuonco/nuon/pkg/runner/registry"
	"github.com/nuonco/nuon/pkg/sourceidentity"
)

func (h *handler) Exec(ctx context.Context, job *models.AppRunnerJob, jobExecution *models.AppRunnerJobExecution) error {
	l, err := pkgctx.Logger(ctx)
	if err != nil {
		return err
	}

	srcCfg := h.state.cfg.RepoCfg
	dstCfg := h.state.regCfg

	// imageref owns the rules that turn the planner-provided image+tag into
	// the pull ref and the recorded source identity, so they can never
	// disagree. When the user set an `update_policy` semver constraint, pick
	// the concrete tag by listing tags from the source registry and
	// semver-selecting the highest match; otherwise the pull ref comes
	// straight from the spec.
	spec := imageref.Spec{
		Image:        h.state.cfg.Image,
		Tag:          h.state.cfg.Tag,
		UpdatePolicy: h.state.cfg.UpdatePolicy,
	}
	var selected string
	var tags []string
	pinned := ""
	if i := h.state.plan.SourceIdentity; i != nil {
		pinned = i.Digest
	}
	if pinned == "" && h.state.cfg.PinnedSourceDigest != "" {
		pinned = h.state.cfg.PinnedSourceDigest
	}
	if spec.UpdatePolicy != "" {
		l.Info(fmt.Sprintf("resolving image source %s with update_policy %q", spec.Image, spec.UpdatePolicy))
		tags, err = h.ociResolve.Tags(ctx, srcCfg)
		if err != nil {
			h.writeErrorResult(ctx, "list tags for update_policy", err)
			return fmt.Errorf("unable to list source tags: %w", err)
		}
		selected, err = updatepolicy.SelectHighestMatching(tags, spec.UpdatePolicy)
		if pinned != "" && errors.Is(err, updatepolicy.ErrNoMatchingTag) {
			selected, err = "", nil
		}
		if err != nil {
			h.writeErrorResult(ctx, "select tag for update_policy", err)
			return fmt.Errorf("unable to select tag for update_policy %q: %w", spec.UpdatePolicy, err)
		}
		l.Info(fmt.Sprintf("update_policy %q selected tag %q from %d source tags", spec.UpdatePolicy, selected, len(tags)))
	}
	srcTag := spec.PullRef(selected)
	if pinned != "" {
		srcTag = pinned
	}

	// Resolve the upstream source ref to its manifest descriptor BEFORE
	// pulling/pushing any blobs. The descriptor's digest is the canonical
	// content address we use to:
	//   - decide whether this build is a no-op (digest matches the previous
	//     build's recorded SourceDigest)
	//   - record source identity on the ComponentBuild row for downstream
	//     drift detection and dependency-aware deploys.
	l.Info(fmt.Sprintf("resolving image source %s:%s", h.state.cfg.Image, srcTag))
	desc, err := h.ociResolve.Resolve(ctx, srcCfg, srcTag)
	if err != nil {
		h.writeErrorResult(ctx, "resolve image source", err)
		return fmt.Errorf("unable to resolve image source: %w", err)
	}

	resolvedDigest := string(desc.Digest)
	if pinned != "" && selected != "" {
		selected, err = h.pinnedTag(ctx, spec, tags, resolvedDigest)
		if err != nil {
			h.writeErrorResult(ctx, "resolve tag for pinned digest", err)
			return fmt.Errorf("unable to find a tag for pinned digest %s: %w", resolvedDigest, err)
		}
		if selected == "" {
			l.Warn(fmt.Sprintf("could not confirm a tag matching update_policy %q for pinned digest %s (checked up to %d tags; tags that failed to resolve were skipped); reporting the build without a resolved tag", spec.UpdatePolicy, resolvedDigest, maxPinnedTagCandidates))
		}
	}
	identity, err := sourceidentity.ResolveImage(h.state.plan.SourceIdentity, resolvedDigest)
	if err != nil {
		return err
	}
	if err := buildinputs.Claim(ctx, h.apiClient, job.ID, jobExecution.ID, identity); err != nil {
		return err
	}
	h.state.plan.SourceIdentity = identity
	if err := signatureverify.Verify(ctx, srcCfg, resolvedDigest, h.state.cfg.Verification); err != nil {
		h.writeErrorResult(ctx, signaturecfg.VerifyStep, err)
		return fmt.Errorf("unable to verify image signature: %w", err)
	}
	if h.state.cfg.Verification != nil && h.state.cfg.Verification.RequireSignature {
		l.Info(fmt.Sprintf("verified image signature for %s@%s", h.state.cfg.Image, resolvedDigest))
	}
	noOp := h.state.cfg.PreviousSourceDigest != "" && h.state.cfg.PreviousSourceDigest == resolvedDigest

	// Each build gets its own result tag (the build id), so the copy must run
	// even when the content is unchanged (noOp): it writes the manifest under
	// this build's tag so the deploy can resolve it. oras skips blobs already
	// present in the destination, so an unchanged image is a cheap manifest-only
	// write. Skipping the copy strands the deploy on a build-id tag that was
	// never pushed. noOp is retained purely as a drift/reporting signal.
	if noOp {
		l.Info(fmt.Sprintf("upstream digest %s matches previous build; writing manifest to this build's tag (unchanged content)", resolvedDigest))
	} else {
		l.Info(fmt.Sprintf("copying image from %s:%s to %s", h.state.cfg.Image, srcTag, h.state.plan.DstTag))
	}
	if _, err := h.ociCopy.Copy(ctx,
		srcCfg,
		resolvedDigest,
		dstCfg,
		h.state.resultTag,
	); err != nil {
		h.writeErrorResult(ctx, "copy image", err)
		return err
	}

	resolvedAt := time.Now().UTC()
	resultReq := registry.ToAPIResult(desc)
	src := spec.Identity(selected)
	resultReq.SourceRef = src.SourceRef
	resultReq.SourceImage = src.SourceImage
	resultReq.ResolvedTag = src.ResolvedTag
	resultReq.SourceDigest = resolvedDigest
	resultReq.SourceMediaType = desc.MediaType
	resultReq.ResolvedAt = resolvedAt.Format(time.RFC3339Nano)
	resultReq.NoOp = noOp

	if err := buildinputs.Report(ctx, h.apiClient, job.ID, jobExecution.ID, resultReq, identity, nil); err != nil {
		h.errRecorder.Record("write job execution result", err)
	}
	return nil
}

const maxPinnedTagCandidates = 20

// pinnedTag returns the highest tag matching the update policy that resolves
// to a retry's claimed digest. Newer matching tags may have been published
// since the claim, so the highest match alone is not enough.
func (h *handler) pinnedTag(ctx context.Context, spec imageref.Spec, tags []string, pinned string) (string, error) {
	tags = slices.Clone(tags)
	for range maxPinnedTagCandidates {
		tag, err := updatepolicy.SelectHighestMatching(tags, spec.UpdatePolicy)
		if errors.Is(err, updatepolicy.ErrNoMatchingTag) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		tags = slices.DeleteFunc(tags, func(t string) bool { return t == tag })
		desc, err := h.ociResolve.Resolve(ctx, h.state.cfg.RepoCfg, spec.PullRef(tag))
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			continue
		}
		if string(desc.Digest) == pinned {
			return tag, nil
		}
	}
	return "", nil
}
