package marketplacecopy

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/errdef"
	"oras.land/oras-go/v2/registry/remote"
	"oras.land/oras-go/v2/registry/remote/auth"

	"github.com/nuonco/nuon/pkg/oci/graphcopy"
	"github.com/nuonco/nuon/pkg/oci/registryclient"
)

// CopyAppImage publishes a digest-pinned image without rewriting signed content.
// Unlike Copy, it uses SourceKeychain and DestinationAuth, not remote options.
func CopyAppImage(ctx context.Context, req Request) (*Result, error) {
	if _, ok := req.Source.(name.Digest); !ok {
		return nil, errors.New("app image source must be pinned by digest")
	}
	if len(req.SourceOptions)+len(req.DestinationOptions) != 0 {
		return nil, errors.New("CopyAppImage requires SourceKeychain and DestinationAuth instead of remote options")
	}
	desc, _, srcAuth, err := getSource(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("unable to get %s: %w", req.Source, err)
	}
	digest := desc.Digest.String()
	if digest != req.Source.Identifier() {
		return nil, fmt.Errorf("%s resolved to unexpected digest %s", req.Source, digest)
	}
	res := &Result{
		Source: req.Source.String(), SourceDigest: digest, Digest: digest,
		Repository: req.Destination.Context().Name(), Tag: req.Destination.TagStr(),
		MediaType: string(desc.MediaType), DryRun: req.DryRun,
	}
	var children []string
	switch {
	case desc.MediaType.IsIndex():
		idx, err := desc.ImageIndex()
		if err != nil {
			return nil, err
		}
		manifest, err := idx.IndexManifest()
		if err != nil {
			return nil, err
		}
		if len(manifest.Manifests) == 0 {
			return nil, errors.New("image index has no platform manifests")
		}
		for _, child := range manifest.Manifests {
			if reason := rejectReason(child); reason != "" {
				return nil, fmt.Errorf("AWS Marketplace rejects embedded manifest %s (%s) in %s; removing it would change the digest; rebuild without embedded attestations", child.Digest, reason, req.Source)
			}
			children = append(children, child.Digest.String())
			res.Platforms = append(res.Platforms, child.Platform.String())
		}
	case desc.MediaType.IsImage():
		img, err := desc.Image()
		if err != nil {
			return nil, err
		}
		platform, err := imagePlatform(img)
		if err != nil {
			return nil, err
		}
		res.Platforms = []string{platform}
	default:
		return nil, fmt.Errorf("%s has unsupported media type %s", req.Source, desc.MediaType)
	}

	return publishPinned(ctx, req, srcAuth, res, children)
}

// CopyArtifact publishes a digest-pinned OCI artifact, such as a Nuon build
// archive, whose config is not an image config and so has no platform.
func CopyArtifact(ctx context.Context, req Request) (*Result, error) {
	if _, ok := req.Source.(name.Digest); !ok {
		return nil, errors.New("artifact source must be pinned by digest")
	}
	if len(req.SourceOptions)+len(req.DestinationOptions) != 0 {
		return nil, errors.New("CopyArtifact requires SourceKeychain and DestinationAuth instead of remote options")
	}
	desc, _, srcAuth, err := getSource(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("unable to get %s: %w", req.Source, err)
	}
	digest := desc.Digest.String()
	if digest != req.Source.Identifier() {
		return nil, fmt.Errorf("%s resolved to unexpected digest %s", req.Source, digest)
	}
	if desc.MediaType.IsIndex() || !desc.MediaType.IsImage() {
		return nil, fmt.Errorf("%s is %s, not a single OCI manifest", req.Source, desc.MediaType)
	}
	res := &Result{
		Source: req.Source.String(), SourceDigest: digest, Digest: digest,
		Repository: req.Destination.Context().Name(), Tag: req.Destination.TagStr(),
		MediaType: string(desc.MediaType), DryRun: req.DryRun,
	}
	return publishPinned(ctx, req, srcAuth, res, nil)
}

func publishPinned(ctx context.Context, req Request, srcAuth authn.Authenticator, res *Result, children []string) (*Result, error) {
	digest := res.Digest
	src, err := appRepository(ctx, req.Source.Context(), srcAuth)
	if err != nil {
		return nil, err
	}
	repo, err := appRepository(ctx, req.Destination.Context(), req.DestinationAuth)
	if err != nil {
		return nil, err
	}
	dst := immutableTarget{repo}
	exists, err := dst.checkTag(ctx, res.Tag, digest)
	if err != nil {
		return nil, fmt.Errorf("unable to check %s: %w", req.Destination, err)
	}
	res.Action = ActionUnchanged
	if !exists {
		_, err := dst.Resolve(ctx, digest)
		switch {
		case err == nil:
			res.Action = ActionTagged
		case errors.Is(err, errdef.ErrNotFound):
			res.Action = ActionCopied
		default:
			return nil, fmt.Errorf("unable to check %s for %s: %w", res.Repository, digest, err)
		}
	}
	if req.DryRun {
		return res, nil
	}

	// Revisit even existing subjects to repair partial copies. ExtendedCopy
	// follows referrers of the root, not those of its platform manifests.
	if _, err := graphcopy.CopyWithReferrers(ctx, src, digest, dst, res.Tag, oras.DefaultCopyGraphOptions); err != nil {
		return nil, fmt.Errorf("unable to publish %s to %s: %w", req.Source, req.Destination, err)
	}
	for _, child := range children {
		if _, err := graphcopy.CopyWithReferrers(ctx, src, child, dst, child, oras.DefaultCopyGraphOptions); err != nil {
			return nil, fmt.Errorf("unable to copy platform artifacts for %s: %w", child, err)
		}
	}
	return res, nil
}

// Expose only oras.Target so even legacy artifacts go through Tag rather
// than ORAS's PushReference shortcut, which can overwrite existing tags.
type immutableTarget struct{ oras.Target }

func (d immutableTarget) checkTag(ctx context.Context, tag, digest string) (bool, error) {
	current, err := d.Resolve(ctx, tag)
	if errors.Is(err, errdef.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if current.Digest.String() != digest {
		return false, fmt.Errorf("%s already points at %s, not %s; release under a new tag instead of moving it", tag, current.Digest, digest)
	}
	return true, nil
}

func (d immutableTarget) Tag(ctx context.Context, desc ocispec.Descriptor, tag string) error {
	if exists, err := d.checkTag(ctx, tag, desc.Digest.String()); err != nil || exists {
		return err
	}
	return d.Target.Tag(ctx, desc, tag)
}

func appRepository(ctx context.Context, ref name.Repository, a authn.Authenticator) (*remote.Repository, error) {
	host := ref.RegistryStr()
	if host == name.DefaultRegistry {
		host = "docker.io"
	}
	repo, err := remote.NewRepository(host + "/" + ref.RepositoryStr())
	if err != nil {
		return nil, err
	}
	client := &auth.Client{Client: registryclient.For(ctx), Cache: auth.NewCache()}
	if a != nil {
		cfg, err := authn.Authorization(ctx, a)
		if err != nil {
			return nil, fmt.Errorf("unable to get credentials for %s: %w", host, err)
		}
		client.Credential = auth.StaticCredential(host, auth.Credential{
			Username: cfg.Username, Password: cfg.Password,
			RefreshToken: cfg.IdentityToken, AccessToken: cfg.RegistryToken,
		})
	}
	repo.Client = client
	repo.PlainHTTP = ref.Scheme() == "http"
	return repo, nil
}
