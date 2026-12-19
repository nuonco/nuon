package marketplacecopy

import (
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
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/stretchr/testify/require"
	"oras.land/oras-go/v2"
)

func TestCopyAppImagePreservesGraph(t *testing.T) {
	ctx := t.Context()
	srv := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0)), registry.WithReferrersSupport(true)))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	src, err := name.NewTag(host + "/acme/source:v1")
	require.NoError(t, err)
	dst, err := name.NewTag(host + "/acme/product:v1")
	require.NoError(t, err)
	f := buildIndex(t, false)
	pushSigned(t, src, f)
	prefix := strings.TrimSuffix(SignatureTag(f.indexDigest), ".sig")
	for _, suffix := range []string{".att", ".sbom"} {
		require.NoError(t, remote.Write(src.Context().Tag(prefix+suffix), randomImage(t, "", "")))
	}
	repo, err := appRepository(ctx, src.Context(), nil)
	require.NoError(t, err)
	root, err := repo.Resolve(ctx, f.indexDigest.String())
	require.NoError(t, err)
	sig, err := oras.PackManifest(ctx, repo, oras.PackManifestVersion1_1, "application/vnd.dev.cosign.simplesigning.v1+json", oras.PackManifestOptions{Subject: &root})
	require.NoError(t, err)

	req := Request{Source: src.Context().Digest(f.indexDigest.String()), Destination: dst, DryRun: true}
	res, err := CopyAppImage(ctx, req)
	require.NoError(t, err)
	require.Equal(t, ActionCopied, res.Action)
	_, ok := head(t, dst.Context().Digest(f.indexDigest.String()))
	require.False(t, ok)

	req.DryRun = false
	for _, action := range []Action{ActionCopied, ActionUnchanged} {
		res, err = CopyAppImage(ctx, req)
		require.NoError(t, err)
		require.Equal(t, action, res.Action)
		require.Equal(t, f.indexDigest.String(), res.Digest)
		require.ElementsMatch(t, []string{"linux/amd64", "linux/arm64"}, res.Platforms)
	}
	for _, tag := range []string{"v1", prefix + ".sig", prefix + ".att", prefix + ".sbom", SignatureTag(f.platforms["linux/amd64"])} {
		want, ok := head(t, src.Context().Tag(tag))
		require.True(t, ok)
		got, ok := head(t, dst.Context().Tag(tag))
		require.True(t, ok, tag)
		require.Equal(t, want.Digest, got.Digest)
	}
	refs, err := remote.Referrers(dst.Context().Digest(f.indexDigest.String()))
	require.NoError(t, err)
	m, err := refs.IndexManifest()
	require.NoError(t, err)
	require.Len(t, m.Manifests, 1)
	require.Equal(t, sig.Digest.String(), m.Manifests[0].Digest.String())

	req.Destination = dst.Context().Tag("v2")
	res, err = CopyAppImage(ctx, req)
	require.NoError(t, err)
	require.Equal(t, ActionTagged, res.Action)
}

func TestCopyAppImageRejectsRewrites(t *testing.T) {
	src, err := name.NewTag(newRegistry(t) + "/acme/source:v1")
	require.NoError(t, err)
	dst, err := name.NewTag(newRegistry(t) + "/acme/product:v1")
	require.NoError(t, err)
	req := Request{Source: src, Destination: dst}
	_, err = CopyAppImage(t.Context(), req)
	require.ErrorContains(t, err, "pinned by digest")
	f := buildIndex(t, true)
	require.NoError(t, remote.WriteIndex(src, f.index))
	req.Source = src.Context().Digest(f.indexDigest.String())
	_, err = CopyAppImage(t.Context(), req)
	require.ErrorContains(t, err, "attestation")
	_, ok := head(t, dst)
	require.False(t, ok)

	f = buildIndex(t, false)
	require.NoError(t, remote.WriteIndex(src, f.index))
	req.Source = src.Context().Digest(f.indexDigest.String())
	other := mutate.Annotations(f.index, map[string]string{"example.com/version": "other"}).(v1.ImageIndex)
	require.NoError(t, remote.WriteIndex(dst, other))
	for _, req.DryRun = range []bool{true, false} {
		_, err = CopyAppImage(t.Context(), req)
		require.ErrorContains(t, err, "already points at")
	}
	before, err := other.Digest()
	require.NoError(t, err)
	got, ok := head(t, dst)
	require.True(t, ok)
	require.Equal(t, before, got.Digest)
}

func TestCopyAppImageSeparateCredentials(t *testing.T) {
	reg := registry.New(registry.Logger(log.New(io.Discard, "", 0)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || pass != "test" || (r.URL.Path != "/v2/" && !strings.HasPrefix(r.URL.Path, "/v2/"+user+"/")) {
			w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		reg.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	src, err := name.NewTag(host + "/vendor/app:v1")
	require.NoError(t, err)
	dst, err := name.NewTag(host + "/seller/app:v1")
	require.NoError(t, err)
	vendor := &authn.Basic{Username: "vendor", Password: "test"}
	seller := &authn.Basic{Username: "seller", Password: "test"}
	img := randomImage(t, "linux", "amd64")
	digest, err := img.Digest()
	require.NoError(t, err)
	require.NoError(t, remote.Write(src, img, remote.WithAuth(vendor)))
	_, err = CopyAppImage(t.Context(), Request{
		Source: src.Context().Digest(digest.String()), Destination: dst,
		SourceKeychain: staticKeychain{auth: vendor}, DestinationAuth: seller,
	})
	require.NoError(t, err)
	got, err := remote.Head(dst, remote.WithAuth(seller))
	require.NoError(t, err)
	require.Equal(t, digest, got.Digest)
}

func TestCopyArtifactKeepsDigest(t *testing.T) {
	ctx := t.Context()
	host := newRegistry(t)
	src, err := name.NewTag(host + "/acme/builds:bld1")
	require.NoError(t, err)
	dst, err := name.NewTag(host + "/acme/product:bld1")
	require.NoError(t, err)
	repo, err := appRepository(ctx, src.Context(), nil)
	require.NoError(t, err)
	layer, err := oras.PushBytes(ctx, repo, "application/vnd.acme.archive.layer.v1.tar+gzip", []byte("archive"))
	require.NoError(t, err)
	desc, err := oras.PackManifest(ctx, repo, oras.PackManifestVersion1_1, "artifact/acme", oras.PackManifestOptions{Layers: []ocispec.Descriptor{layer}})
	require.NoError(t, err)
	require.NoError(t, repo.Tag(ctx, desc, src.TagStr()))

	req := Request{Source: src.Context().Digest(desc.Digest.String()), Destination: dst}
	_, err = CopyAppImage(ctx, req)
	require.Error(t, err, "an artifact has no image platform")
	for _, action := range []Action{ActionCopied, ActionUnchanged} {
		res, err := CopyArtifact(ctx, req)
		require.NoError(t, err)
		require.Equal(t, action, res.Action)
		require.Equal(t, desc.Digest.String(), res.Digest)
	}
	got, ok := head(t, dst)
	require.True(t, ok)
	require.Equal(t, desc.Digest.String(), got.Digest.String())

	_, err = CopyArtifact(ctx, Request{Source: src, Destination: dst})
	require.ErrorContains(t, err, "pinned by digest")
}
