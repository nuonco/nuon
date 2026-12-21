package ociregistry

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/distribution/distribution/v3/registry/auth"
	"github.com/distribution/distribution/v3/registry/handlers"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/ociregistrytoken"
)

var registerAuth sync.Once

func newTestRegistry(t *testing.T) *httptest.Server {
	t.Helper()
	registerAuth.Do(func() {
		signer, err := ociregistrytoken.New(testSecret)
		require.NoError(t, err)
		require.NoError(t, auth.Register(authName, func(map[string]any) (auth.AccessController, error) {
			return &accessController{signer: signer}, nil
		}))
	})

	cfg := registryConfig(&internal.Config{EmbeddedRegistryStoragePath: t.TempDir(), EmbeddedRegistryHTTPPort: "0"})
	server := httptest.NewServer(handlers.NewApp(context.Background(), cfg))
	t.Cleanup(server.Close)
	return server
}

type testClient struct {
	t      *testing.T
	server *httptest.Server
}

func (c testClient) do(method, path, token, contentType string, body []byte) *http.Response {
	c.t.Helper()
	if !strings.HasPrefix(path, "http") {
		path = c.server.URL + path
	}
	req, err := http.NewRequest(method, path, bytes.NewReader(body))
	require.NoError(c.t, err)
	if token != "" {
		req.SetBasicAuth(ociregistrytoken.Username, token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if method == http.MethodGet || method == http.MethodHead {
		req.Header.Set("Accept", "application/vnd.oci.image.manifest.v1+json")
	}
	resp, err := c.server.Client().Do(req)
	require.NoError(c.t, err)
	_, _ = io.Copy(io.Discard, resp.Body)
	require.NoError(c.t, resp.Body.Close())
	return resp
}

func digestOf(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (c testClient) pushBlob(repository, token string, blob []byte) int {
	c.t.Helper()
	resp := c.do(http.MethodPost, "/v2/"+repository+"/blobs/uploads/", token, "", nil)
	if resp.StatusCode != http.StatusAccepted {
		return resp.StatusCode
	}
	location := resp.Header.Get("Location")
	sep := "?"
	if strings.Contains(location, "?") {
		sep = "&"
	}
	return c.do(http.MethodPut, location+sep+"digest="+digestOf(blob), token, "application/octet-stream", blob).StatusCode
}

func (c testClient) pushImage(repository, tag, token string) int {
	c.t.Helper()
	config, layer := []byte("{}"), []byte("hello")
	for _, blob := range [][]byte{config, layer} {
		if code := c.pushBlob(repository, token, blob); code != http.StatusCreated {
			return code
		}
	}
	manifest, err := json.Marshal(map[string]any{
		"schemaVersion": 2,
		"mediaType":     "application/vnd.oci.image.manifest.v1+json",
		"config":        map[string]any{"mediaType": "application/vnd.oci.empty.v1+json", "digest": digestOf(config), "size": len(config)},
		"layers":        []map[string]any{{"mediaType": "application/vnd.oci.image.layer.v1.tar", "digest": digestOf(layer), "size": len(layer)}},
	})
	require.NoError(c.t, err)
	return c.do(http.MethodPut, "/v2/"+repository+"/manifests/"+tag, token, "application/vnd.oci.image.manifest.v1+json", manifest).StatusCode
}

func TestRegistryEnforcesTokenScope(t *testing.T) {
	c := testClient{t: t, server: newTestRegistry(t)}
	pullPush := testToken(t, "acme/app", ociregistrytoken.ActionPull, ociregistrytoken.ActionPush)
	require.Equal(t, http.StatusCreated, c.pushImage("acme/app", "v1", pullPush))

	pull := testToken(t, "acme/app", ociregistrytoken.ActionPull)
	otherApp := testToken(t, "acme/other", ociregistrytoken.ActionPull, ociregistrytoken.ActionPush, ociregistrytoken.ActionDelete)

	tests := map[string]struct {
		run  func() int
		want int
	}{
		"pull with a pull token": {
			run:  func() int { return c.do(http.MethodGet, "/v2/acme/app/manifests/v1", pull, "", nil).StatusCode },
			want: http.StatusOK,
		},
		"pull without a token": {
			run:  func() int { return c.do(http.MethodGet, "/v2/acme/app/manifests/v1", "", "", nil).StatusCode },
			want: http.StatusUnauthorized,
		},
		"pull with another app's token": {
			run:  func() int { return c.do(http.MethodGet, "/v2/acme/app/manifests/v1", otherApp, "", nil).StatusCode },
			want: http.StatusUnauthorized,
		},
		"push with a pull token": {
			run:  func() int { return c.pushImage("acme/app", "v2", pull) },
			want: http.StatusUnauthorized,
		},
		"push to another app's repository": {
			run:  func() int { return c.pushImage("acme/other", "v1", pullPush) },
			want: http.StatusUnauthorized,
		},
		"delete without the delete action": {
			run: func() int {
				return c.do(http.MethodDelete, "/v2/acme/app/manifests/"+digestOf([]byte("missing")), pullPush, "", nil).StatusCode
			},
			want: http.StatusUnauthorized,
		},
		"list every repository": {
			run:  func() int { return c.do(http.MethodGet, "/v2/_catalog", pullPush, "", nil).StatusCode },
			want: http.StatusUnauthorized,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.run())
		})
	}
}
