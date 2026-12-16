package marketplacecopy

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/stretchr/testify/require"
)

func newRegistry(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0))))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

func randomImage(t *testing.T, os, arch string) v1.Image {
	t.Helper()
	img, err := random.Image(256, 1)
	require.NoError(t, err)
	if os == "" {
		return img
	}
	cfg, err := img.ConfigFile()
	require.NoError(t, err)
	cfg = cfg.DeepCopy()
	cfg.OS, cfg.Architecture = os, arch
	img, err = mutate.ConfigFile(img, cfg)
	require.NoError(t, err)
	return img
}

type fixture struct {
	index        v1.ImageIndex
	indexDigest  v1.Hash
	platforms    map[string]v1.Hash
	attestations []v1.Hash
}

func buildIndex(t *testing.T, withAttestation bool) fixture {
	t.Helper()
	f := fixture{platforms: map[string]v1.Hash{}}
	var adds []mutate.IndexAddendum
	for _, arch := range []string{"amd64", "arm64"} {
		img := randomImage(t, "linux", arch)
		h, err := img.Digest()
		require.NoError(t, err)
		f.platforms["linux/"+arch] = h
		adds = append(adds, mutate.IndexAddendum{Add: img, Descriptor: v1.Descriptor{Platform: &v1.Platform{OS: "linux", Architecture: arch}}})
	}
	if withAttestation {
		for _, h := range f.platforms {
			att := randomImage(t, "", "")
			attDigest, err := att.Digest()
			require.NoError(t, err)
			f.attestations = append(f.attestations, attDigest)
			adds = append(adds, mutate.IndexAddendum{Add: att, Descriptor: v1.Descriptor{
				Platform: &v1.Platform{OS: "unknown", Architecture: "unknown"},
				Annotations: map[string]string{
					"vnd.docker.reference.type":   "attestation-manifest",
					"vnd.docker.reference.digest": h.String(),
				},
			}})
		}
	}
	f.index = mutate.AppendManifests(empty.Index, adds...)
	var err error
	f.indexDigest, err = f.index.Digest()
	require.NoError(t, err)
	return f
}

func pushSigned(t *testing.T, ref name.Tag, f fixture) {
	t.Helper()
	require.NoError(t, remote.WriteIndex(ref, f.index))
	signed := []v1.Hash{f.indexDigest}
	signed = append(signed, f.attestations...)
	for _, h := range f.platforms {
		signed = append(signed, h)
	}
	for _, h := range signed {
		require.NoError(t, remote.Write(ref.Context().Tag(SignatureTag(h)), randomImage(t, "", "")))
	}
}

func head(t *testing.T, ref name.Reference) (*v1.Descriptor, bool) {
	t.Helper()
	desc, err := remote.Head(ref)
	if IsNotFound(err) {
		return nil, false
	}
	require.NoError(t, err)
	return desc, true
}

func TestCopyStripsAttestationsAndCopiesSignatures(t *testing.T) {
	ctx := context.Background()
	src, err := name.NewTag(newRegistry(t)+"/nuon/runner:1.2.3", name.Insecure)
	require.NoError(t, err)
	dst, err := name.NewTag(newRegistry(t)+"/acme/enterprise/runner:1.2.3", name.Insecure)
	require.NoError(t, err)
	f := buildIndex(t, true)
	pushSigned(t, src, f)

	res, err := Copy(ctx, Request{Source: src, Destination: dst})
	require.NoError(t, err)
	require.Equal(t, ActionCopied, res.Action)
	require.Equal(t, f.indexDigest.String(), res.SourceDigest)
	require.NotEqual(t, res.SourceDigest, res.Digest)
	require.Len(t, res.Removed, 2)
	require.ElementsMatch(t, []string{"linux/amd64", "linux/arm64"}, res.Platforms)
	require.True(t, res.IndexSignatureDropped)

	stored, err := remote.Index(dst)
	require.NoError(t, err)
	manifest, err := stored.IndexManifest()
	require.NoError(t, err)
	require.Len(t, manifest.Manifests, 2)
	for _, desc := range manifest.Manifests {
		require.NotNil(t, desc.Platform)
		require.NotEqual(t, "unknown", desc.Platform.OS)
	}
	storedDigest, err := stored.Digest()
	require.NoError(t, err)
	require.Equal(t, res.Digest, storedDigest.String())

	require.Len(t, res.Signatures, 2)
	for _, h := range f.platforms {
		_, ok := head(t, dst.Context().Tag(SignatureTag(h)))
		require.True(t, ok, "signature for %s", h)
	}
	_, ok := head(t, dst.Context().Tag(SignatureTag(f.indexDigest)))
	require.False(t, ok)
	for _, h := range f.attestations {
		_, ok := head(t, dst.Context().Tag(SignatureTag(h)))
		require.False(t, ok)
	}

	again, err := Copy(ctx, Request{Source: src, Destination: dst})
	require.NoError(t, err)
	require.Equal(t, ActionUnchanged, again.Action)
	require.Equal(t, res.Digest, again.Digest)
	for _, sig := range again.Signatures {
		require.Equal(t, ActionUnchanged, sig.Action)
	}
}

func TestCopyKeepsCleanIndexDigestAndSignature(t *testing.T) {
	ctx := context.Background()
	src, err := name.NewTag(newRegistry(t)+"/nuon/runner:1.2.3", name.Insecure)
	require.NoError(t, err)
	dst, err := name.NewTag(newRegistry(t)+"/acme/runner:1.2.3", name.Insecure)
	require.NoError(t, err)
	f := buildIndex(t, false)
	pushSigned(t, src, f)

	res, err := Copy(ctx, Request{Source: src, Destination: dst})
	require.NoError(t, err)
	require.Equal(t, f.indexDigest.String(), res.Digest)
	require.Empty(t, res.Removed)
	require.False(t, res.IndexSignatureDropped)
	require.Len(t, res.Signatures, 3)
	_, ok := head(t, dst.Context().Tag(SignatureTag(f.indexDigest)))
	require.True(t, ok)
}

func TestCopyDryRunWritesNothing(t *testing.T) {
	ctx := context.Background()
	src, err := name.NewTag(newRegistry(t)+"/nuon/runner:1.2.3", name.Insecure)
	require.NoError(t, err)
	dst, err := name.NewTag(newRegistry(t)+"/acme/runner:1.2.3", name.Insecure)
	require.NoError(t, err)
	f := buildIndex(t, true)
	pushSigned(t, src, f)

	res, err := Copy(ctx, Request{Source: src, Destination: dst, DryRun: true})
	require.NoError(t, err)
	require.True(t, res.DryRun)
	require.Equal(t, ActionCopied, res.Action)
	require.Len(t, res.Signatures, 2)
	_, ok := head(t, dst)
	require.False(t, ok)
	for _, h := range f.platforms {
		_, ok := head(t, dst.Context().Tag(SignatureTag(h)))
		require.False(t, ok)
	}
}

func TestCopyTagsExistingDigestAndRefusesToMoveTag(t *testing.T) {
	ctx := context.Background()
	src, err := name.NewTag(newRegistry(t)+"/nuon/runner:1.2.3", name.Insecure)
	require.NoError(t, err)
	dstRegistry := newRegistry(t)
	first, err := name.NewTag(dstRegistry+"/acme/runner:1.2.3", name.Insecure)
	require.NoError(t, err)
	f := buildIndex(t, false)
	pushSigned(t, src, f)

	_, err = Copy(ctx, Request{Source: src, Destination: first})
	require.NoError(t, err)

	alias := first.Context().Tag("stable")
	res, err := Copy(ctx, Request{Source: src, Destination: alias})
	require.NoError(t, err)
	require.Equal(t, ActionTagged, res.Action)
	desc, ok := head(t, alias)
	require.True(t, ok)
	require.Equal(t, f.indexDigest, desc.Digest)

	other := first.Context().Tag("1.2.4")
	require.NoError(t, remote.Write(other, randomImage(t, "linux", "amd64")))
	_, err = Copy(ctx, Request{Source: src, Destination: other})
	require.ErrorContains(t, err, "already points at")
}

func newRejectingRegistry(t *testing.T) string {
	t.Helper()
	inner := registry.New(registry.Logger(log.New(io.Discard, "", 0)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v2/":
			w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
			w.WriteHeader(http.StatusUnauthorized)
		case r.Header.Get("Authorization") != "":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"errors":[{"code":"UNAUTHORIZED","message":"stale credentials"}]}`))
		default:
			inner.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

type staticKeychain struct {
	auth authn.Authenticator
	err  error
}

func (k staticKeychain) Resolve(authn.Resource) (authn.Authenticator, error) {
	return k.auth, k.err
}

func TestCopyRetriesSourceAnonymouslyAfterAuthError(t *testing.T) {
	ctx := context.Background()
	stale := staticKeychain{auth: authn.FromConfig(authn.AuthConfig{Username: "AWS", Password: "expired"})}
	broken := staticKeychain{err: errors.New("docker-credential-desktop: executable file not found")}

	for desc, keychain := range map[string]staticKeychain{"rejected credentials": stale, "unresolvable credentials": broken} {
		t.Run(desc, func(t *testing.T) {
			srcHost := newRejectingRegistry(t)
			src, err := name.NewTag(srcHost+"/nuon/tool:1.0.0", name.Insecure)
			require.NoError(t, err)
			dst, err := name.NewTag(newRegistry(t)+"/acme/tool:1.0.0", name.Insecure)
			require.NoError(t, err)
			img := randomImage(t, "linux", "amd64")
			require.NoError(t, remote.Write(src, img, remote.WithAuth(authn.Anonymous)))
			h, err := img.Digest()
			require.NoError(t, err)
			require.NoError(t, remote.Write(src.Context().Tag(SignatureTag(h)), randomImage(t, "", ""), remote.WithAuth(authn.Anonymous)))

			_, err = Copy(ctx, Request{Source: src, Destination: dst, SourceKeychain: keychain})
			require.Error(t, err)
			_, ok := head(t, dst)
			require.False(t, ok)

			res, err := Copy(ctx, Request{
				Source:                  src,
				Destination:             dst,
				SourceKeychain:          keychain,
				SourceOptions:           []remote.Option{remote.WithUserAgent("nuon-test")},
				AnonymousSourceFallback: true,
			})
			require.NoError(t, err)
			require.Equal(t, ActionCopied, res.Action)
			require.Len(t, res.Signatures, 1)
			_, ok = head(t, dst)
			require.True(t, ok)
		})
	}
}

func TestCopyUsesKeychainCredentials(t *testing.T) {
	ctx := context.Background()
	src, err := name.NewTag(newRegistry(t)+"/nuon/tool:1.0.0", name.Insecure)
	require.NoError(t, err)
	dst, err := name.NewTag(newRegistry(t)+"/acme/tool:1.0.0", name.Insecure)
	require.NoError(t, err)
	require.NoError(t, remote.Write(src, randomImage(t, "linux", "amd64")))

	keychain := staticKeychain{auth: authn.FromConfig(authn.AuthConfig{Username: "AWS", Password: "fresh"})}
	res, err := Copy(ctx, Request{Source: src, Destination: dst, SourceKeychain: keychain, AnonymousSourceFallback: true})
	require.NoError(t, err)
	require.Equal(t, ActionCopied, res.Action)
}

func TestCopyAcceptsEquivalentIndexAlreadyAtTag(t *testing.T) {
	ctx := context.Background()
	src, err := name.NewTag(newRegistry(t)+"/nuon/runner:1.2.3", name.Insecure)
	require.NoError(t, err)
	dst, err := name.NewTag(newRegistry(t)+"/acme/runner:1.2.3", name.Insecure)
	require.NoError(t, err)
	f := buildIndex(t, true)
	pushSigned(t, src, f)

	filtered, _, err := FilterIndex(f.index)
	require.NoError(t, err)
	earlier := mutate.Annotations(filtered, map[string]string{"org.example.written-by": "an earlier release"}).(v1.ImageIndex)
	require.NoError(t, remote.WriteIndex(dst, earlier))
	earlierDigest, err := earlier.Digest()
	require.NoError(t, err)
	filteredDigest, err := filtered.Digest()
	require.NoError(t, err)
	require.NotEqual(t, filteredDigest, earlierDigest)

	res, err := Copy(ctx, Request{Source: src, Destination: dst})
	require.NoError(t, err)
	require.Equal(t, ActionUnchanged, res.Action)
	require.Equal(t, earlierDigest.String(), res.Digest)
	require.True(t, res.IndexSignatureDropped)
	require.Len(t, res.Signatures, 2)
	desc, ok := head(t, dst)
	require.True(t, ok)
	require.Equal(t, earlierDigest, desc.Digest)

	other := dst.Context().Tag("1.2.4")
	manifest, err := filtered.IndexManifest()
	require.NoError(t, err)
	fewer := mutate.RemoveManifests(filtered, func(d v1.Descriptor) bool { return d.Digest == manifest.Manifests[0].Digest })
	require.NoError(t, remote.WriteIndex(other, fewer))
	_, err = Copy(ctx, Request{Source: src, Destination: other})
	require.ErrorContains(t, err, "already points at")
}

func TestCopyDoesNotRetryOtherSourceErrors(t *testing.T) {
	src, err := name.NewTag(newRegistry(t)+"/nuon/missing:1.0.0", name.Insecure)
	require.NoError(t, err)
	dst, err := name.NewTag(newRegistry(t)+"/acme/missing:1.0.0", name.Insecure)
	require.NoError(t, err)

	_, err = Copy(context.Background(), Request{Source: src, Destination: dst, AnonymousSourceFallback: true})
	require.Error(t, err)
	require.True(t, IsNotFound(err))
	require.False(t, IsAuthError(err))
}

func TestCopySingleImage(t *testing.T) {
	ctx := context.Background()
	src, err := name.NewTag(newRegistry(t)+"/nuon/tool:1.0.0", name.Insecure)
	require.NoError(t, err)
	dst, err := name.NewTag(newRegistry(t)+"/acme/tool:1.0.0", name.Insecure)
	require.NoError(t, err)

	img := randomImage(t, "linux", "amd64")
	require.NoError(t, remote.Write(src, img))
	h, err := img.Digest()
	require.NoError(t, err)
	require.NoError(t, remote.Write(src.Context().Tag(SignatureTag(h)), randomImage(t, "", "")))

	res, err := Copy(ctx, Request{Source: src, Destination: dst})
	require.NoError(t, err)
	require.Equal(t, h.String(), res.Digest)
	require.Equal(t, []string{"linux/amd64"}, res.Platforms)
	require.Len(t, res.Signatures, 1)

	noPlatform, err := name.NewTag(src.Context().Name()+":bare", name.Insecure)
	require.NoError(t, err)
	require.NoError(t, remote.Write(noPlatform, randomImage(t, "", "")))
	_, err = Copy(ctx, Request{Source: noPlatform, Destination: dst.Context().Tag("bare")})
	require.ErrorContains(t, err, "no platform")
}

func TestFilterIndex(t *testing.T) {
	linux := &v1.Platform{OS: "linux", Architecture: "amd64"}
	cases := map[string]struct {
		descs      []v1.Descriptor
		wantKept   int
		wantReason []string
		wantErr    string
	}{
		"keeps platform manifests": {
			descs:    []v1.Descriptor{{Platform: linux}},
			wantKept: 1,
		},
		"drops attestation annotation": {
			descs:      []v1.Descriptor{{Platform: linux}, {Platform: linux, Annotations: map[string]string{"vnd.docker.reference.type": "attestation-manifest"}}},
			wantKept:   1,
			wantReason: []string{"attestation"},
		},
		"drops unknown and missing platforms": {
			descs:      []v1.Descriptor{{Platform: linux}, {Platform: &v1.Platform{OS: "unknown", Architecture: "unknown"}}, {}},
			wantKept:   1,
			wantReason: []string{"unknown platform", "no platform"},
		},
		"errors when nothing is left": {
			descs:   []v1.Descriptor{{Platform: &v1.Platform{OS: "unknown", Architecture: "unknown"}}},
			wantErr: "no manifest with a platform",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var adds []mutate.IndexAddendum
			for _, desc := range tc.descs {
				adds = append(adds, mutate.IndexAddendum{Add: randomImage(t, "", ""), Descriptor: desc})
			}
			idx := mutate.AppendManifests(empty.Index, adds...)
			filtered, removed, err := FilterIndex(idx)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			manifest, err := filtered.IndexManifest()
			require.NoError(t, err)
			require.Len(t, manifest.Manifests, tc.wantKept)
			var reasons []string
			for _, r := range removed {
				reasons = append(reasons, r.Reason)
			}
			require.Equal(t, tc.wantReason, reasons)
			if len(removed) == 0 {
				require.Same(t, idx, filtered)
			}
		})
	}
}

func TestDecodeECRToken(t *testing.T) {
	auth, err := decodeECRToken(base64.StdEncoding.EncodeToString([]byte("AWS:secret")))
	require.NoError(t, err)
	cfg, err := auth.Authorization()
	require.NoError(t, err)
	require.Equal(t, &authn.AuthConfig{Username: "AWS", Password: "secret"}, cfg)

	_, err = decodeECRToken(base64.StdEncoding.EncodeToString([]byte("nocolon")))
	require.Error(t, err)
	_, err = decodeECRToken("not base64!")
	require.Error(t, err)
}
