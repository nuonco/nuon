package prune

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"oras.land/oras-go/v2/registry/remote"
)

func newTestACR(t *testing.T, deleteStatus map[string]int, deleted *[]string) *ACRRepository {
	var mu sync.Mutex
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/acr/v1/inst/api/_manifests":
			if r.URL.Query().Get("last") == "" {
				w.Header().Set("Link", `</acr/v1/inst/api/_manifests?last=`+idxDigest+`&n=1000>; rel="next"`)
				writeJSON(w, map[string]any{"manifests": []map[string]any{{
					"digest":      idxDigest,
					"tags":        []string{"1.0"},
					"createdTime": "2026-01-01T00:00:00Z",
				}, {
					"digest":      childDigest,
					"createdTime": "2026-01-01T00:00:00Z",
				}}})
				return
			}
			writeJSON(w, map[string]any{"manifests": []map[string]any{{
				"digest":               plainDigest,
				"tags":                 []string{"locked"},
				"createdTime":          "2026-01-02T00:00:00Z",
				"changeableAttributes": map[string]any{"deleteEnabled": false},
			}}})
		case r.URL.Path == "/v2/":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v2/inst/api/manifests/"):
			serveManifest(w, strings.TrimPrefix(r.URL.Path, "/v2/inst/api/manifests/"))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v2/inst/api/manifests/"):
			d := strings.TrimPrefix(r.URL.Path, "/v2/inst/api/manifests/")
			if code := deleteStatus[d]; code != 0 {
				w.WriteHeader(code)
				return
			}
			*deleted = append(*deleted, d)
			w.WriteHeader(http.StatusAccepted)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "https://")
	repo, err := remote.NewRepository(host + "/inst/api")
	require.NoError(t, err)
	repo.Client = srv.Client()
	repo.ManifestMediaTypes = acceptedManifestMediaTypes
	return &ACRRepository{loginServer: host, name: "inst/api", oci: repo}
}

func TestACRListManifests(t *testing.T) {
	r := newTestACR(t, nil, nil)

	got, err := r.ListManifests(context.Background())
	require.NoError(t, err)

	byDigest := map[string]Manifest{}
	for _, m := range got {
		byDigest[m.Digest] = m
	}
	require.Len(t, byDigest, 3)
	assert.Equal(t, []string{childDigest}, byDigest[idxDigest].Children)
	assert.False(t, byDigest[idxDigest].Locked)
	assert.True(t, byDigest[plainDigest].Locked)
	assert.False(t, byDigest[plainDigest].PushedAt.IsZero())
}

func TestACRDelete(t *testing.T) {
	var deleted []string
	r := newTestACR(t, map[string]int{childDigest: http.StatusNotFound, plainDigest: http.StatusMethodNotAllowed}, &deleted)

	got, failures, err := r.Delete(context.Background(), []Deletion{{Digest: idxDigest}, {Digest: childDigest}, {Digest: plainDigest}})
	require.NoError(t, err)
	assert.Equal(t, []string{idxDigest}, got)
	assert.Equal(t, []string{idxDigest}, deleted)
	require.Len(t, failures, 1)
	assert.Equal(t, plainDigest, failures[0].Digest)
}

func TestACRDeletePermissionDenied(t *testing.T) {
	var deleted []string
	r := newTestACR(t, map[string]int{idxDigest: http.StatusForbidden}, &deleted)

	_, _, err := r.Delete(context.Background(), []Deletion{{Digest: idxDigest}})
	require.ErrorIs(t, err, ErrPermissionDenied)
}

func TestNextLink(t *testing.T) {
	assert.Equal(t, "/acr/v1/r/_manifests?last=x&n=5", nextLink(`</acr/v1/r/_manifests?last=x&n=5>; rel="next"`))
	assert.Equal(t, "", nextLink(""))
	assert.Equal(t, "", nextLink(`</x>; rel="prev"`))
}
