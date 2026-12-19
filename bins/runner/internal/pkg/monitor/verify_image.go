package monitor

import (
	"context"
	"runtime"
	"sync"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/pkg/errors"
	"go.uber.org/zap"

	signaturecfg "github.com/nuonco/nuon/pkg/oci/signature"
	"github.com/nuonco/nuon/pkg/runner/oci/signature"
	"github.com/nuonco/nuon/pkg/runner/settings"
)

const (
	ImageVerificationDisabled = "disabled"
	ImageVerificationWarn     = "warn"
	ImageVerificationEnforce  = "enforce"
)

type imageConfig struct {
	ContainerImageURL string
	ContainerImageTag string
}

// retry a failed digest hourly, not every monitor loop
const failedVerificationTTL = time.Hour

type verificationResult struct {
	digest string
	err    error
	at     time.Time
}

var verifiedImages sync.Map

type verifyImageFn func(ctx context.Context, s *settings.Settings) (string, error)

// enforce errors instead of writing an unverified image, keeping the last good one
func runnerImageConfig(ctx context.Context, l *zap.Logger, s *settings.Settings, verify verifyImageFn) (imageConfig, error) {
	cfg := imageConfig{ContainerImageURL: s.ContainerImageURL, ContainerImageTag: s.ContainerImageTag}
	switch s.ContainerImageVerificationMode {
	case "", ImageVerificationDisabled:
		return cfg, nil
	}

	digest, err := verify(ctx, s)
	if err == nil {
		cfg.ContainerImageTag = s.ContainerImageTag + "@" + digest
		return cfg, nil
	}
	if s.ContainerImageVerificationMode == ImageVerificationEnforce {
		return imageConfig{}, errors.Wrapf(err, "runner image %s:%s failed signature verification", s.ContainerImageURL, s.ContainerImageTag)
	}
	l.Warn("runner image failed signature verification",
		zap.String("image", s.ContainerImageURL+":"+s.ContainerImageTag),
		zap.Error(err))
	return cfg, nil
}

func verifyRunnerImage(ctx context.Context, s *settings.Settings) (string, error) {
	if s.ContainerImageURL == "" || s.ContainerImageTag == "" {
		return "", errors.New("runner image url or tag is not set")
	}
	if s.ContainerImageSignatureIssuer == "" || s.ContainerImageSignatureIdentityRegexp == "" {
		return "", errors.New("runner image signature issuer or identity is not set")
	}

	nameOpts := []name.Option{name.WeakValidation}
	ref, err := name.ParseReference(s.ContainerImageURL+":"+s.ContainerImageTag, nameOpts...)
	if err != nil {
		return "", errors.Wrap(err, "unable to parse runner image reference")
	}
	digest, remoteOpts, err := resolveRunnerImageDigest(ctx, ref)
	if err != nil {
		return "", err
	}
	digestRef := ref.Context().Digest(digest)
	key := digestRef.String() + "|" + s.ContainerImageSignatureIssuer + "|" + s.ContainerImageSignatureIdentityRegexp
	if cached, ok := verifiedImages.Load(key); ok {
		result := cached.(verificationResult)
		if result.err == nil {
			return result.digest, nil
		}
		if time.Since(result.at) < failedVerificationTTL {
			return "", result.err
		}
	}

	verified, err := verifiedDigest(digestRef, remoteOpts, func(ref name.Digest) error {
		return signature.VerifyReference(ctx, ref, nameOpts, remoteOpts, &signaturecfg.Verification{
			RequireSignature: true,
			Authorities: []signaturecfg.Authority{{
				Type:          signaturecfg.AuthorityTypeKeyless,
				Issuer:        s.ContainerImageSignatureIssuer,
				SubjectRegexp: s.ContainerImageSignatureIdentityRegexp,
			}},
		})
	})
	verifiedImages.Store(key, verificationResult{digest: verified, err: err, at: time.Now()})
	return verified, err
}

// AWS Marketplace copies have a rewritten index, so only their platform images are signed.
// The returned digest is the one that was verified, never the unsigned index.
func verifiedDigest(ref name.Digest, remoteOpts []remote.Option, verify func(name.Digest) error) (string, error) {
	indexErr := verify(ref)
	if indexErr == nil {
		return ref.DigestStr(), nil
	}
	desc, err := remote.Get(ref, remoteOpts...)
	if err != nil || !desc.MediaType.IsIndex() {
		return "", indexErr
	}
	idx, err := desc.ImageIndex()
	if err != nil {
		return "", errors.Wrap(err, "unable to read runner image index")
	}
	manifest, err := idx.IndexManifest()
	if err != nil {
		return "", errors.Wrap(err, "unable to read runner image index")
	}
	want := v1.Platform{OS: "linux", Architecture: runtime.GOARCH}
	for _, child := range manifest.Manifests {
		if child.Platform == nil || !child.Platform.Satisfies(want) {
			continue
		}
		if err := verify(ref.Context().Digest(child.Digest.String())); err != nil {
			return "", errors.Wrapf(err, "neither the runner image index nor its %s image is signed", want.String())
		}
		return child.Digest.String(), nil
	}
	return "", indexErr
}

// a stale credential helper must not make a public runner image unverifiable
func resolveRunnerImageDigest(ctx context.Context, ref name.Reference) (string, []remote.Option, error) {
	keychainOpts := []remote.Option{remote.WithContext(ctx), remote.WithAuthFromKeychain(authn.DefaultKeychain)}
	desc, keychainErr := remote.Head(ref, keychainOpts...)
	if keychainErr == nil {
		return desc.Digest.String(), keychainOpts, nil
	}

	anonymousOpts := []remote.Option{remote.WithContext(ctx), remote.WithAuth(authn.Anonymous)}
	desc, err := remote.Head(ref, anonymousOpts...)
	if err != nil {
		return "", nil, errors.Wrapf(err, "unable to resolve runner image digest (with docker credentials: %v)", keychainErr)
	}
	return desc.Digest.String(), anonymousOpts, nil
}
