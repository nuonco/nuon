package prune

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"oras.land/oras-go/v2/registry/remote"
)

const (
	idxDigest   = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	childDigest = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	plainDigest = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
)

func TestParseGARRepository(t *testing.T) {
	ref, err := ParseGARRepository("https://us-central1-docker.pkg.dev/proj/inst/api")
	require.NoError(t, err)
	assert.Equal(t, &GARRepositoryRef{
		URL:        "us-central1-docker.pkg.dev/proj/inst/api",
		Host:       "us-central1-docker.pkg.dev",
		Location:   "us-central1",
		Project:    "proj",
		Repository: "inst",
		Image:      "api",
	}, ref)

	for _, bad := range []string{"us-central1-docker.pkg.dev/proj/inst", "gcr.io/proj/inst/api", "-docker.pkg.dev/p/r/i"} {
		_, err := ParseGARRepository(bad)
		assert.Error(t, err, bad)
	}
}

type fakeGAR struct {
	mu        sync.Mutex
	deleteErr map[string]int
	deleted   []string
	polls     int
}

func (f *fakeGAR) handler(t *testing.T) http.Handler {
	versions := "/v1/projects/proj/locations/us/repositories/inst/packages/api/versions"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == versions:
			assert.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
			if r.URL.Query().Get("pageToken") == "" {
				writeJSON(w, map[string]any{
					"versions": []map[string]any{{
						"name":        versions + "/" + idxDigest,
						"createTime":  "2026-01-01T00:00:00Z",
						"relatedTags": []map[string]string{{"name": "projects/proj/locations/us/repositories/inst/packages/api/tags/1.0"}},
					}},
					"nextPageToken": "p2",
				})
				return
			}
			writeJSON(w, map[string]any{
				"versions": []map[string]any{{"name": versions + "/" + plainDigest, "createTime": "2026-01-02T00:00:00Z"}},
			})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, versions+"/"):
			d := strings.TrimPrefix(r.URL.Path, versions+"/")
			assert.Equal(t, "true", r.URL.Query().Get("force"))
			if code := f.deleteErr[d]; code != 0 {
				w.WriteHeader(code)
				return
			}
			f.deleted = append(f.deleted, d)
			writeJSON(w, map[string]any{"name": "projects/proj/locations/us/operations/op1"})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/projects/proj/locations/us/operations/op1":
			f.polls++
			writeJSON(w, map[string]any{"name": "projects/proj/locations/us/operations/op1", "done": true})
		case r.URL.Path == "/v2/":
			w.WriteHeader(http.StatusOK)
		case strings.HasPrefix(r.URL.Path, "/v2/proj/inst/api/manifests/"):
			serveManifest(w, strings.TrimPrefix(r.URL.Path, "/v2/proj/inst/api/manifests/"))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusTeapot)
		}
	})
}

func serveManifest(w http.ResponseWriter, d string) {
	var body string
	mediaType := "application/vnd.oci.image.manifest.v1+json"
	switch d {
	case idxDigest:
		mediaType = "application/vnd.oci.image.index.v1+json"
		body = `{"schemaVersion":2,"mediaType":"` + mediaType + `","manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"` + childDigest + `","size":2}]}`
	case childDigest, plainDigest:
		body = `{"schemaVersion":2,"mediaType":"` + mediaType + `"}`
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Docker-Content-Digest", d)
	_, _ = w.Write([]byte(body))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func newTestGAR(t *testing.T, f *fakeGAR) *GARRepository {
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	repo, err := remote.NewRepository(host + "/proj/inst/api")
	require.NoError(t, err)
	repo.PlainHTTP = true
	repo.Client = srv.Client()
	repo.ManifestMediaTypes = acceptedManifestMediaTypes
	return &GARRepository{
		ref:      &GARRepositoryRef{URL: "us-docker.pkg.dev/proj/inst/api", Location: "us", Project: "proj", Repository: "inst", Image: "api"},
		token:    "tok",
		http:     srv.Client(),
		oci:      repo,
		endpoint: srv.URL + "/v1/",
	}
}

func TestGARListManifests(t *testing.T) {
	r := newTestGAR(t, &fakeGAR{})

	got, err := r.ListManifests(context.Background())
	require.NoError(t, err)

	byDigest := map[string]Manifest{}
	for _, m := range got {
		byDigest[m.Digest] = m
	}
	require.Len(t, byDigest, 3)
	assert.Equal(t, []string{"1.0"}, byDigest[idxDigest].Tags)
	assert.Equal(t, []string{childDigest}, byDigest[idxDigest].Children)
	assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), byDigest[idxDigest].PushedAt)
	assert.Equal(t, byDigest[idxDigest].PushedAt, byDigest[childDigest].PushedAt, "unlisted child inherits the index push time")
	assert.Empty(t, byDigest[plainDigest].Tags)
}

func TestGARDelete(t *testing.T) {
	f := &fakeGAR{deleteErr: map[string]int{childDigest: http.StatusNotFound, plainDigest: http.StatusBadRequest}}
	r := newTestGAR(t, f)

	deleted, failures, err := r.Delete(context.Background(), []Deletion{{Digest: idxDigest}, {Digest: childDigest}, {Digest: plainDigest}})
	require.NoError(t, err)
	assert.Equal(t, []string{idxDigest}, deleted)
	require.Len(t, failures, 1)
	assert.Equal(t, plainDigest, failures[0].Digest)
	assert.Equal(t, 1, f.polls)
}

func TestGARDeletePermissionDenied(t *testing.T) {
	r := newTestGAR(t, &fakeGAR{deleteErr: map[string]int{idxDigest: http.StatusForbidden}})

	deleted, _, err := r.Delete(context.Background(), []Deletion{{Digest: idxDigest}, {Digest: plainDigest}})
	require.ErrorIs(t, err, ErrPermissionDenied)
	assert.Empty(t, deleted)
}
