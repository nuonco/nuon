package marketplacecopy

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

type Action string

const (
	ActionCopied    Action = "copied"
	ActionTagged    Action = "tagged"
	ActionUnchanged Action = "unchanged"
)

type Request struct {
	Source      name.Reference
	Destination name.Tag
	// SourceKeychain supplies the source credentials. SourceOptions must not
	// carry auth options of their own when it is set, because go-containerregistry
	// rejects a keychain and an authenticator together.
	SourceKeychain     authn.Keychain
	SourceOptions      []remote.Option
	DestinationOptions []remote.Option
	DryRun             bool

	// CopyAppImage uses ORAS, so pass the seller authenticator directly
	// rather than wrapping it in a go-containerregistry option.
	DestinationAuth authn.Authenticator

	// AnonymousSourceFallback reads the source without credentials when
	// SourceKeychain has none it can resolve or the registry rejects them, for
	// example a stale login in the local Docker config for a public registry.
	AnonymousSourceFallback bool
}

type SignatureCopy struct {
	Tag    string `json:"tag"`
	Signed string `json:"signed"`
	Action Action `json:"action"`
}

type Result struct {
	Source       string            `json:"source"`
	SourceDigest string            `json:"source_digest"`
	Repository   string            `json:"repository"`
	Tag          string            `json:"tag"`
	Digest       string            `json:"digest"`
	MediaType    string            `json:"media_type"`
	Platforms    []string          `json:"platforms,omitempty"`
	Removed      []RemovedManifest `json:"removed,omitempty"`
	Action       Action            `json:"action"`
	Signatures   []SignatureCopy   `json:"signatures,omitempty"`
	DryRun       bool              `json:"dry_run,omitempty"`

	// IndexSignatureDropped is set when the source index was signed but had to
	// be rewritten, so the copy's index digest has no signature.
	IndexSignatureDropped bool `json:"index_signature_dropped,omitempty"`
}

// Image returns the destination as repository:tag.
func (r *Result) Image() string {
	return r.Repository + ":" + r.Tag
}

// Copy copies an image or image index, minus entries AWS Marketplace rejects,
// and the cosign signature tags of every manifest it keeps. It is safe to run
// again: content already at the destination is left alone.
func Copy(ctx context.Context, req Request) (*Result, error) {
	dstOpts := append([]remote.Option{remote.WithContext(ctx)}, req.DestinationOptions...)

	src, srcOpts, _, err := getSource(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("unable to get %s: %w", req.Source, err)
	}

	res := &Result{
		Source:       req.Source.String(),
		SourceDigest: src.Digest.String(),
		Repository:   req.Destination.Context().Name(),
		Tag:          req.Destination.TagStr(),
		MediaType:    string(src.MediaType),
		DryRun:       req.DryRun,
	}

	var (
		digest   v1.Hash
		children []v1.Descriptor
		signed   []v1.Hash
		write    func() error
	)
	switch {
	case src.MediaType.IsIndex():
		idx, err := src.ImageIndex()
		if err != nil {
			return nil, fmt.Errorf("unable to read image index %s: %w", req.Source, err)
		}
		filtered, removed, err := FilterIndex(idx)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", req.Source, err)
		}
		res.Removed = removed
		if digest, err = filtered.Digest(); err != nil {
			return nil, fmt.Errorf("unable to compute index digest: %w", err)
		}
		if res.Platforms, err = Platforms(filtered); err != nil {
			return nil, err
		}
		if len(removed) == 0 {
			signed = append(signed, src.Digest)
		}
		manifest, err := filtered.IndexManifest()
		if err != nil {
			return nil, fmt.Errorf("unable to read image index: %w", err)
		}
		children = manifest.Manifests
		for _, child := range children {
			signed = append(signed, child.Digest)
		}
		write = func() error { return remote.WriteIndex(req.Destination, filtered, dstOpts...) }
	case src.MediaType.IsImage():
		img, err := src.Image()
		if err != nil {
			return nil, fmt.Errorf("unable to read image %s: %w", req.Source, err)
		}
		platform, err := imagePlatform(img)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", req.Source, err)
		}
		res.Platforms = []string{platform}
		digest = src.Digest
		signed = append(signed, src.Digest)
		write = func() error { return remote.Write(req.Destination, img, dstOpts...) }
	default:
		return nil, fmt.Errorf("%s has unsupported media type %s", req.Source, src.MediaType)
	}
	placed, action, err := placeImage(req, digest, children, write, dstOpts)
	if err != nil {
		return nil, err
	}
	res.Action = action
	res.Digest = placed.String()

	if placed != src.Digest {
		if _, err := remote.Head(req.Source.Context().Tag(SignatureTag(src.Digest)), srcOpts...); err == nil {
			res.IndexSignatureDropped = true
		}
	}

	for _, h := range signed {
		if h == src.Digest && placed != src.Digest {
			continue
		}
		sig, err := copySignature(req, h, srcOpts, dstOpts)
		if err != nil {
			return nil, err
		}
		if sig != nil {
			res.Signatures = append(res.Signatures, *sig)
		}
	}
	return res, nil
}

// SignatureTag is the tag cosign stores the signature of a manifest under.
func SignatureTag(h v1.Hash) string {
	return h.Algorithm + "-" + h.Hex + ".sig"
}

// getSource returns the source descriptor, options and effective authenticator
// so signatures are read with the same credentials, even after fallback.
func getSource(ctx context.Context, req Request) (*remote.Descriptor, []remote.Option, authn.Authenticator, error) {
	anonymous := append([]remote.Option{remote.WithContext(ctx)}, req.SourceOptions...)
	if req.SourceKeychain == nil {
		src, err := remote.Get(req.Source, anonymous...)
		return src, anonymous, nil, err
	}

	auth, err := authn.Resolve(ctx, req.SourceKeychain, req.Source.Context())
	if err != nil {
		if !req.AnonymousSourceFallback {
			return nil, nil, nil, fmt.Errorf("unable to find credentials: %w", err)
		}
	} else {
		withAuth := append(slices.Clip(anonymous), remote.WithAuth(auth))
		src, err := remote.Get(req.Source, withAuth...)
		if err == nil || !req.AnonymousSourceFallback || !IsAuthError(err) {
			return src, withAuth, auth, err
		}
	}
	src, err := remote.Get(req.Source, anonymous...)
	return src, anonymous, nil, err
}

// placeImage returns the digest the destination tag ends up at. That is the
// existing one when the tag already holds the same platform manifests under a
// differently serialized index, for example one an earlier release wrote.
func placeImage(req Request, digest v1.Hash, children []v1.Descriptor, write func() error, dstOpts []remote.Option) (v1.Hash, Action, error) {
	existing, err := remote.Head(req.Destination, dstOpts...)
	switch {
	case err == nil && existing.Digest == digest:
		return digest, ActionUnchanged, nil
	case err == nil:
		same, err := holdsManifests(req.Destination, children, dstOpts)
		if err != nil {
			return v1.Hash{}, "", err
		}
		if same {
			return existing.Digest, ActionUnchanged, nil
		}
		return v1.Hash{}, "", fmt.Errorf("%s already points at %s, not %s; release under a new tag instead of moving it", req.Destination, existing.Digest, digest)
	case !IsNotFound(err):
		return v1.Hash{}, "", fmt.Errorf("unable to check %s: %w", req.Destination, err)
	}

	stored, err := remote.Get(req.Destination.Context().Digest(digest.String()), dstOpts...)
	if err == nil {
		if !req.DryRun {
			if err := remote.Tag(req.Destination, stored, dstOpts...); err != nil {
				return v1.Hash{}, "", fmt.Errorf("unable to tag %s: %w", req.Destination, err)
			}
		}
		return digest, ActionTagged, nil
	}
	if !IsNotFound(err) {
		return v1.Hash{}, "", fmt.Errorf("unable to check %s for %s: %w", req.Destination.Context(), digest, err)
	}

	if !req.DryRun {
		if err := write(); err != nil {
			return v1.Hash{}, "", fmt.Errorf("unable to push %s, check that the repository exists in the container product: %w", req.Destination, err)
		}
	}
	return digest, ActionCopied, nil
}

// holdsManifests reports whether ref is an index of exactly the given platform
// manifests, in any order.
func holdsManifests(ref name.Tag, want []v1.Descriptor, opts []remote.Option) (bool, error) {
	if len(want) == 0 {
		return false, nil
	}
	desc, err := remote.Get(ref, opts...)
	if err != nil {
		return false, fmt.Errorf("unable to read %s: %w", ref, err)
	}
	if !desc.MediaType.IsIndex() {
		return false, nil
	}
	idx, err := desc.ImageIndex()
	if err != nil {
		return false, fmt.Errorf("unable to read image index %s: %w", ref, err)
	}
	manifest, err := idx.IndexManifest()
	if err != nil {
		return false, fmt.Errorf("unable to read image index %s: %w", ref, err)
	}
	if len(manifest.Manifests) != len(want) {
		return false, nil
	}
	key := func(d v1.Descriptor) string {
		if d.Platform == nil {
			return d.Digest.String()
		}
		return d.Digest.String() + " " + d.Platform.String()
	}
	remaining := map[string]int{}
	for _, d := range want {
		remaining[key(d)]++
	}
	for _, d := range manifest.Manifests {
		k := key(d)
		if remaining[k] == 0 {
			return false, nil
		}
		remaining[k]--
	}
	return true, nil
}

func copySignature(req Request, signedDigest v1.Hash, srcOpts, dstOpts []remote.Option) (*SignatureCopy, error) {
	tag := SignatureTag(signedDigest)
	src, err := remote.Get(req.Source.Context().Tag(tag), srcOpts...)
	if IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("unable to get signature %s: %w", tag, err)
	}

	out := &SignatureCopy{Tag: tag, Signed: signedDigest.String(), Action: ActionCopied}
	dst := req.Destination.Context().Tag(tag)
	existing, err := remote.Head(dst, dstOpts...)
	switch {
	case err == nil && existing.Digest == src.Digest:
		out.Action = ActionUnchanged
		return out, nil
	case err != nil && !IsNotFound(err):
		return nil, fmt.Errorf("unable to check signature %s: %w", dst, err)
	}
	if req.DryRun {
		return out, nil
	}
	if err := writeDescriptor(dst, src, dstOpts); err != nil {
		return nil, fmt.Errorf("unable to push signature %s: %w", dst, err)
	}
	return out, nil
}

func writeDescriptor(ref name.Tag, desc *remote.Descriptor, opts []remote.Option) error {
	if desc.MediaType.IsIndex() {
		idx, err := desc.ImageIndex()
		if err != nil {
			return err
		}
		return remote.WriteIndex(ref, idx, opts...)
	}
	img, err := desc.Image()
	if err != nil {
		return err
	}
	return remote.Write(ref, img, opts...)
}

func imagePlatform(img v1.Image) (string, error) {
	cfg, err := img.ConfigFile()
	if err != nil {
		return "", fmt.Errorf("unable to read image config: %w", err)
	}
	if cfg.OS == "" || cfg.Architecture == "" || cfg.OS == unknownPlatform || cfg.Architecture == unknownPlatform {
		return "", fmt.Errorf("image has no platform")
	}
	platform := v1.Platform{OS: cfg.OS, Architecture: cfg.Architecture, Variant: cfg.Variant}
	return platform.String(), nil
}

func IsAuthError(err error) bool {
	var terr *transport.Error
	return errors.As(err, &terr) && (terr.StatusCode == http.StatusUnauthorized || terr.StatusCode == http.StatusForbidden)
}

func IsNotFound(err error) bool {
	var terr *transport.Error
	return errors.As(err, &terr) && terr.StatusCode == http.StatusNotFound
}
