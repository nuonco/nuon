package ociregistry

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/distribution/distribution/v3/registry/auth"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/ociregistrytoken"
)

const testSecret = "test-registry-secret-0000000000000000"

func testSigner(t *testing.T) *ociregistrytoken.Signer {
	t.Helper()
	s, err := ociregistrytoken.New(testSecret)
	require.NoError(t, err)
	return s
}

func testToken(t *testing.T, repository string, actions ...string) string {
	t.Helper()
	token, err := testSigner(t).Issue(repository, time.Hour, actions...)
	require.NoError(t, err)
	return token
}

func repoAccess(name, action string) auth.Access {
	return auth.Access{Resource: auth.Resource{Type: "repository", Name: name}, Action: action}
}

func TestAccessControllerAuthorized(t *testing.T) {
	pullPush := testToken(t, "acme/app", ociregistrytoken.ActionPull, ociregistrytoken.ActionPush)

	tests := map[string]struct {
		username string
		password string
		noAuth   bool
		access   []auth.Access
		wantErr  bool
	}{
		"pull own repository": {
			username: ociregistrytoken.Username, password: pullPush,
			access: []auth.Access{repoAccess("acme/app", "pull")},
		},
		"pull and push own repository": {
			username: ociregistrytoken.Username, password: pullPush,
			access: []auth.Access{repoAccess("acme/app", "pull"), repoAccess("acme/app", "push")},
		},
		"base endpoint with a valid token": {
			username: ociregistrytoken.Username, password: pullPush,
		},
		"no credentials": {
			noAuth: true, access: []auth.Access{repoAccess("acme/app", "pull")}, wantErr: true,
		},
		"invalid token": {
			username: ociregistrytoken.Username, password: "not-a-token",
			access: []auth.Access{repoAccess("acme/app", "pull")}, wantErr: true,
		},
		"other repository": {
			username: ociregistrytoken.Username, password: pullPush,
			access: []auth.Access{repoAccess("acme/other", "pull")}, wantErr: true,
		},
		"one of two repositories not covered": {
			username: ociregistrytoken.Username, password: pullPush,
			access: []auth.Access{repoAccess("acme/app", "pull"), repoAccess("acme/other", "pull")}, wantErr: true,
		},
		"action not granted": {
			username: ociregistrytoken.Username, password: pullPush,
			access: []auth.Access{repoAccess("acme/app", "delete")}, wantErr: true,
		},
		"registry catalog": {
			username: ociregistrytoken.Username, password: pullPush,
			access: []auth.Access{{Resource: auth.Resource{Type: "registry", Name: "catalog"}, Action: "*"}}, wantErr: true,
		},
	}
	controller := &accessController{signer: testSigner(t)}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/v2/", nil)
			if !tc.noAuth {
				r.SetBasicAuth(tc.username, tc.password)
			}

			grant, err := controller.Authorized(r, tc.access...)
			if tc.wantErr {
				require.Error(t, err)
				var ch auth.Challenge
				require.ErrorAs(t, err, &ch)
				w := httptest.NewRecorder()
				ch.SetHeaders(r, w)
				require.Equal(t, `Basic realm="nuon"`, w.Header().Get("WWW-Authenticate"))
				return
			}
			require.NoError(t, err)
			require.Len(t, grant.Resources, len(tc.access))
		})
	}
}
