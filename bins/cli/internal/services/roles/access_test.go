package roles

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/bins/cli/internal/agentmode"
	"github.com/nuonco/nuon/bins/cli/internal/config"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func captureStdout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "stdout")
	require.NoError(t, err)
	prev := os.Stdout
	os.Stdout = file
	runErr := fn()
	os.Stdout = prev
	_, seekErr := file.Seek(0, io.SeekStart)
	require.NoError(t, seekErr)
	out, readErr := io.ReadAll(file)
	require.NoError(t, readErr)
	file.Close()
	return string(out), runErr
}

func TestAtomicGrantReplaceRevoke(t *testing.T) {
	const (
		snapshotETag = `"rev-1"`
		catalogRev   = "cat-1"
		beforeJSON   = `{
			"org_id": "org-acme",
			"account_id": "acct-acme",
			"catalog_revision": "cat-1",
			"revision": "rev-1",
			"manage": {"allowed": true},
			"bindings": [
				{"id": "bind-keep-custom", "org_id": "org-acme", "principal_id": "acct-acme", "role_id": "role-custom-historical", "scope_kind": "app", "scope_id": "app-deleted", "source": "customer", "status": "stale", "editable": true},
				{"id": "bind-existing", "org_id": "org-acme", "principal_id": "acct-acme", "role_id": "role-app-reader", "scope_kind": "app", "scope_id": "app-1", "source": "customer", "status": "valid", "editable": true, "role": {"id": "role-app-reader", "system_key": "app_reader", "title": "App Reader"}}
			],
			"protected_bindings": [
				{"id": "bind-protected", "org_id": "org-acme", "principal_id": "acct-acme", "role_id": "role-runner", "scope_kind": "runner", "scope_id": "run-1", "source": "system", "status": "valid", "editable": false}
			]
		}`
	)

	t.Run("grant retains unrelated stale binding, omits protected, preserves wildcard", func(t *testing.T) {
		var gotIfMatch, gotPutBody string
		var gets, puts int
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/v1/role-definitions":
				fmt.Fprint(w, `[{"id":"role-install-editor","system_key":"install_editor","title":"Install Editor","scopes":["org","app","install"],"managed":true,"workload_only":false}]`)
			case r.Method == http.MethodGet && r.URL.Path == "/v1/accounts/acct-acme/access":
				gets++
				w.Header().Set("ETag", snapshotETag)
				fmt.Fprint(w, beforeJSON)
			case r.Method == http.MethodPut && r.URL.Path == "/v1/accounts/acct-acme/access":
				puts++
				gotIfMatch = r.Header.Get("If-Match")
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				gotPutBody = string(body)
				w.Header().Set("ETag", `"rev-2"`)
				fmt.Fprint(w, `{
					"org_id":"org-acme","account_id":"acct-acme","catalog_revision":"cat-1","revision":"rev-2",
					"bindings":[
						{"id":"bind-keep-custom","role_id":"role-custom-historical","scope_kind":"app","scope_id":"app-deleted","editable":true},
						{"id":"bind-existing","role_id":"role-app-reader","scope_kind":"app","scope_id":"app-1","editable":true},
						{"id":"bind-new","principal_id":"acct-acme","role_id":"role-install-editor","scope_kind":"install","scope_id":"*","source":"customer","editable":true}
					],
					"protected_bindings":[]
				}`)
			default:
				t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
			}
		}))
		defer server.Close()

		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
		require.NoError(t, err)
		svc := New(api, &config.Config{OrgID: "org-acme"})

		out, err := captureStdout(t, func() error {
			return svc.GrantBinding(context.Background(), "acct-acme", "install_editor", "", ScopeInput{AllInstalls: true}, true)
		})
		require.NoError(t, err)
		require.Equal(t, 1, gets)
		require.Equal(t, 1, puts)
		require.Equal(t, snapshotETag, gotIfMatch)
		require.JSONEq(t, `{
			"catalog_revision": "cat-1",
			"bindings": [
				{"binding_id": "bind-keep-custom"},
				{"binding_id": "bind-existing"},
				{"role_id": "role-install-editor", "scope": {"kind": "install", "id": "*"}}
			]
		}`, gotPutBody)
		var committed models.AccountAccessBinding
		require.NoError(t, json.Unmarshal([]byte(out), &committed))
		require.Equal(t, "bind-new", committed.ID)
		require.Equal(t, "*", committed.ScopeID)
	})

	t.Run("grant duplicate reuses existing binding ID (no-op)", func(t *testing.T) {
		var gotPutBody string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.Method {
			case http.MethodGet:
				w.Header().Set("ETag", snapshotETag)
				fmt.Fprint(w, beforeJSON)
			case http.MethodPut:
				body, _ := io.ReadAll(r.Body)
				gotPutBody = string(body)
				w.Header().Set("ETag", snapshotETag)
				fmt.Fprint(w, beforeJSON)
			}
		}))
		defer server.Close()

		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
		require.NoError(t, err)
		svc := New(api, &config.Config{OrgID: "org-acme"})

		out, err := captureStdout(t, func() error {
			return svc.GrantBinding(context.Background(), "acct-acme", "", "role-app-reader", ScopeInput{AppID: "app-1", AppIDSet: true}, true)
		})
		require.NoError(t, err)
		require.JSONEq(t, `{"catalog_revision":"cat-1","bindings":[{"binding_id":"bind-keep-custom"},{"binding_id":"bind-existing"}]}`, gotPutBody)
		var committed models.AccountAccessBinding
		require.NoError(t, json.Unmarshal([]byte(out), &committed))
		require.Equal(t, "bind-existing", committed.ID)
	})

	t.Run("replace omits old ID and submits replacement while retaining unrelated IDs", func(t *testing.T) {
		var gotPutBody string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.Method {
			case http.MethodGet:
				w.Header().Set("ETag", snapshotETag)
				fmt.Fprint(w, beforeJSON)
			case http.MethodPut:
				body, _ := io.ReadAll(r.Body)
				gotPutBody = string(body)
				w.Header().Set("ETag", `"rev-2"`)
				fmt.Fprint(w, `{
					"org_id":"org-acme","account_id":"acct-acme","catalog_revision":"cat-1","revision":"rev-2",
					"bindings":[
						{"id":"bind-keep-custom","role_id":"role-custom-historical","scope_kind":"app","scope_id":"app-deleted","editable":true},
						{"id":"bind-replaced","principal_id":"acct-acme","role_id":"role-app-editor","scope_kind":"app","scope_id":"app-2","source":"customer","editable":true}
					],
					"protected_bindings":[]
				}`)
			}
		}))
		defer server.Close()

		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
		require.NoError(t, err)
		svc := New(api, &config.Config{OrgID: "org-acme"})

		out, err := captureStdout(t, func() error {
			return svc.ReplaceBinding(context.Background(), "acct-acme", "bind-existing", "", "role-app-editor", ScopeInput{AppID: "app-2", AppIDSet: true}, true)
		})
		require.NoError(t, err)
		require.JSONEq(t, `{
			"catalog_revision":"cat-1",
			"bindings":[
				{"binding_id":"bind-keep-custom"},
				{"role_id":"role-app-editor","scope":{"kind":"app","id":"app-2"}}
			]
		}`, gotPutBody)
		var committed models.AccountAccessBinding
		require.NoError(t, json.Unmarshal([]byte(out), &committed))
		require.Equal(t, "bind-replaced", committed.ID)
	})

	t.Run("replace unchanged retains existing ID", func(t *testing.T) {
		var gotPutBody string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.Method {
			case http.MethodGet:
				w.Header().Set("ETag", snapshotETag)
				fmt.Fprint(w, beforeJSON)
			case http.MethodPut:
				body, _ := io.ReadAll(r.Body)
				gotPutBody = string(body)
				w.Header().Set("ETag", snapshotETag)
				fmt.Fprint(w, beforeJSON)
			}
		}))
		defer server.Close()

		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
		require.NoError(t, err)
		svc := New(api, &config.Config{OrgID: "org-acme"})

		_, err = captureStdout(t, func() error {
			return svc.ReplaceBinding(context.Background(), "acct-acme", "bind-existing", "", "role-app-reader", ScopeInput{AppID: "app-1", AppIDSet: true}, true)
		})
		require.NoError(t, err)
		require.JSONEq(t, `{"catalog_revision":"cat-1","bindings":[{"binding_id":"bind-keep-custom"},{"binding_id":"bind-existing"}]}`, gotPutBody)
	})

	t.Run("replace and revoke reject missing or protected binding before PUT", func(t *testing.T) {
		puts := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPut {
				puts++
			}
			w.Header().Set("ETag", snapshotETag)
			fmt.Fprint(w, beforeJSON)
		}))
		defer server.Close()

		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
		require.NoError(t, err)
		svc := New(api, &config.Config{OrgID: "org-acme"})

		_, err = captureStdout(t, func() error {
			return svc.ReplaceBinding(context.Background(), "acct-acme", "bind-protected", "", "role-app-editor", ScopeInput{AppID: "app-1", AppIDSet: true}, true)
		})
		require.ErrorContains(t, err, "protected")

		_, err = captureStdout(t, func() error {
			return svc.RevokeBinding(context.Background(), "acct-acme", "bind-protected", true)
		})
		require.ErrorContains(t, err, "protected")

		_, err = captureStdout(t, func() error {
			return svc.RevokeBinding(context.Background(), "acct-acme", "bind-missing", true)
		})
		require.ErrorContains(t, err, "not found")
		require.Zero(t, puts, "must not send PUT for missing or protected bindings")
	})

	t.Run("revoke last editable binding sends explicit empty array []", func(t *testing.T) {
		var gotPutBody string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet {
				w.Header().Set("ETag", snapshotETag)
				fmt.Fprint(w, `{"org_id":"org-acme","account_id":"acct-acme","catalog_revision":"cat-1","revision":"rev-1","bindings":[{"id":"bind-only","role_id":"role-1","scope_kind":"app","scope_id":"app-1","editable":true}],"protected_bindings":[]}`)
				return
			}
			body, _ := io.ReadAll(r.Body)
			gotPutBody = string(body)
			w.Header().Set("ETag", `"rev-2"`)
			fmt.Fprint(w, `{"org_id":"org-acme","account_id":"acct-acme","catalog_revision":"cat-1","revision":"rev-2","bindings":[],"protected_bindings":[]}`)
		}))
		defer server.Close()

		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
		require.NoError(t, err)
		svc := New(api, &config.Config{OrgID: "org-acme"})

		out, err := captureStdout(t, func() error {
			return svc.RevokeBinding(context.Background(), "acct-acme", "bind-only", true)
		})
		require.NoError(t, err)
		require.JSONEq(t, `{"catalog_revision":"cat-1","bindings":[]}`, gotPutBody)
		require.JSONEq(t, `{"id":"bind-only","account_id":"acct-acme","status":"revoked"}`, out)
	})

	t.Run("grant and replace do not short-circuit an invalid matching binding", func(t *testing.T) {
		const staleSnapshot = `{
			"org_id": "org-acme",
			"account_id": "acct-acme",
			"catalog_revision": "cat-1",
			"revision": "rev-1",
			"manage": {"allowed": true},
			"bindings": [
				{"id": "bind-stale", "org_id": "org-acme", "principal_id": "acct-acme", "role_id": "role-app-reader", "scope_kind": "app", "scope_id": "app-deleted", "source": "customer", "status": "missing_scope", "editable": true},
				{"id": "bind-valid", "org_id": "org-acme", "principal_id": "acct-acme", "role_id": "role-app-reader", "scope_kind": "app", "scope_id": "app-1", "source": "customer", "status": "valid", "editable": true}
			],
			"protected_bindings": []
		}`

		for name, tc := range map[string]struct {
			run      func(svc *Service) error
			wantBody string
		}{
			"grant matching stale tuple submits assignment for validation": {
				run: func(svc *Service) error {
					return svc.GrantBinding(context.Background(), "acct-acme", "", "role-app-reader", ScopeInput{AppID: "app-deleted", AppIDSet: true}, true)
				},
				wantBody: `{
					"catalog_revision": "cat-1",
					"bindings": [
						{"binding_id": "bind-stale"},
						{"binding_id": "bind-valid"},
						{"role_id": "role-app-reader", "scope": {"kind": "app", "id": "app-deleted"}}
					]
				}`,
			},
			"replace valid binding with stale tuple submits assignment for validation": {
				run: func(svc *Service) error {
					return svc.ReplaceBinding(context.Background(), "acct-acme", "bind-valid", "", "role-app-reader", ScopeInput{AppID: "app-deleted", AppIDSet: true}, true)
				},
				wantBody: `{
					"catalog_revision": "cat-1",
					"bindings": [
						{"binding_id": "bind-stale"},
						{"role_id": "role-app-reader", "scope": {"kind": "app", "id": "app-deleted"}}
					]
				}`,
			},
			"replace stale binding with its own tuple submits assignment for validation": {
				run: func(svc *Service) error {
					return svc.ReplaceBinding(context.Background(), "acct-acme", "bind-stale", "", "role-app-reader", ScopeInput{AppID: "app-deleted", AppIDSet: true}, true)
				},
				wantBody: `{
					"catalog_revision": "cat-1",
					"bindings": [
						{"binding_id": "bind-valid"},
						{"role_id": "role-app-reader", "scope": {"kind": "app", "id": "app-deleted"}}
					]
				}`,
			},
		} {
			t.Run(name, func(t *testing.T) {
				var gotPutBody string
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					if r.Method == http.MethodGet {
						w.Header().Set("ETag", snapshotETag)
						fmt.Fprint(w, staleSnapshot)
						return
					}
					body, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					gotPutBody = string(body)
					w.WriteHeader(http.StatusNotFound)
					fmt.Fprint(w, `{"error":"scope_not_found","code":"scope_not_found","description":"scope resource is not in this org","binding_index":1,"user_error":true}`)
				}))
				defer server.Close()

				api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
				require.NoError(t, err)
				svc := New(api, &config.Config{OrgID: "org-acme"})

				_, err = captureStdout(t, func() error { return tc.run(svc) })
				require.ErrorContains(t, err, "scope resource is not in this org")
				require.NotContains(t, err.Error(), "binding[", "the index refers to the CLI-built binding list, not user input")
				require.JSONEq(t, tc.wantBody, gotPutBody)
			})
		}
	})
}

func TestAccessGetAndSetFileWorkflow(t *testing.T) {
	t.Run("get exports versioned file and set round-trips with one PUT", func(t *testing.T) {
		var putCalls int
		var gotIfMatch, gotBody string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.Method {
			case http.MethodGet:
				w.Header().Set("ETag", `"etag-1"`)
				fmt.Fprint(w, `{
					"org_id":"org-acme","account_id":"acct-acme","catalog_revision":"cat-1","revision":"etag-1",
					"manage":{"allowed":true},
					"bindings":[{"id":"bind-1","role_id":"role-1","scope_kind":"app","scope_id":"app-1","scope_label":"checkout","status":"valid","editable":true,"role":{"id":"role-1","system_key":"app_reader","title":"App Reader"}}],
					"protected_bindings":[{"id":"bind-sys","role_id":"role-runner","scope_kind":"runner","scope_id":"run-1","source":"system","status":"valid","editable":false}]
				}`)
			case http.MethodPut:
				putCalls++
				gotIfMatch = r.Header.Get("If-Match")
				body, _ := io.ReadAll(r.Body)
				gotBody = string(body)
				w.Header().Set("ETag", `"etag-2"`)
				fmt.Fprint(w, `{
					"org_id":"org-acme","account_id":"acct-acme","catalog_revision":"cat-1","revision":"etag-2",
					"manage":{"allowed":true},
					"bindings":[
						{"id":"bind-1","role_id":"role-1","scope_kind":"app","scope_id":"app-1","editable":true},
						{"id":"bind-2","role_id":"role-2","scope_kind":"install","scope_id":"inl-1","editable":true}
					],
					"protected_bindings":[]
				}`)
			}
		}))
		defer server.Close()

		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
		require.NoError(t, err)
		svc := New(api, &config.Config{OrgID: "org-acme"})

		// Table output shows editable and protected separately
		tableOut, err := captureStdout(t, func() error {
			return svc.GetAccess(context.Background(), "acct-acme", false)
		})
		require.NoError(t, err)
		require.Contains(t, tableOut, "Editable bindings:")
		require.Contains(t, tableOut, "Protected bindings:")
		require.Contains(t, tableOut, "checkout")
		require.Contains(t, tableOut, "bind-sys")

		// JSON export
		exported, err := captureStdout(t, func() error {
			return svc.GetAccess(context.Background(), "acct-acme", true)
		})
		require.NoError(t, err)
		var file AccessFile
		require.NoError(t, json.Unmarshal([]byte(exported), &file))
		require.Equal(t, `"etag-1"`, file.ETag)
		require.Equal(t, "cat-1", file.CatalogRevision)
		require.Len(t, file.Bindings, 1)
		require.True(t, file.Manage.Allowed)
		require.Len(t, file.ProtectedBindings, 1)
		require.Equal(t, "bind-sys", file.ProtectedBindings[0].ID)

		// Add a new binding and apply with --yes; the protected bindings in the
		// file must not reach the PUT body.
		file.Bindings = append(file.Bindings, AccessFileBinding{
			RoleID: "role-2",
			Scope:  &models.PermissionsBindingScope{Kind: "install", ID: "inl-1"},
		})
		path := filepath.Join(t.TempDir(), "access.json")
		raw, err := json.Marshal(file)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, raw, 0600))

		out, err := captureStdout(t, func() error {
			return svc.SetAccessFromFile(context.Background(), "acct-acme", path, true, true)
		})
		require.NoError(t, err)
		require.Equal(t, 1, putCalls)
		require.Equal(t, `"etag-1"`, gotIfMatch)
		require.JSONEq(t, `{
			"catalog_revision":"cat-1",
			"bindings":[
				{"binding_id":"bind-1","role_id":"role-1","scope":{"kind":"app","id":"app-1"}},
				{"role_id":"role-2","scope":{"kind":"install","id":"inl-1"}}
			]
		}`, gotBody)
		var committed AccessFile
		require.NoError(t, json.Unmarshal([]byte(out), &committed))
		require.Equal(t, `"etag-2"`, committed.ETag)
		require.Len(t, committed.Bindings, 2)
	})

	t.Run("set resolves standard role key in new file entry", func(t *testing.T) {
		var gotBody string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/v1/role-definitions" {
				fmt.Fprint(w, `[{"id":"role-app-editor","system_key":"app_editor","title":"App Editor","managed":true,"workload_only":false}]`)
				return
			}
			body, _ := io.ReadAll(r.Body)
			gotBody = string(body)
			w.Header().Set("ETag", `"etag-2"`)
			fmt.Fprint(w, `{"org_id":"org-acme","account_id":"acct-acme","catalog_revision":"cat-1","bindings":[{"id":"bind-new","role_id":"role-app-editor","scope_kind":"app","scope_id":"app-1","editable":true}]}`)
		}))
		defer server.Close()

		path := filepath.Join(t.TempDir(), "access.json")
		require.NoError(t, os.WriteFile(path, []byte(`{"org_id":"org-acme","account_id":"acct-acme","etag":"\"etag-1\"","catalog_revision":"cat-1","bindings":[{"role":"app_editor","scope":{"kind":"app","id":"app-1"}}]}`), 0600))

		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
		require.NoError(t, err)
		svc := New(api, &config.Config{OrgID: "org-acme"})

		_, err = captureStdout(t, func() error {
			return svc.SetAccessFromFile(context.Background(), "acct-acme", path, true, true)
		})
		require.NoError(t, err)
		require.JSONEq(t, `{"catalog_revision":"cat-1","bindings":[{"role_id":"role-app-editor","scope":{"kind":"app","id":"app-1"}}]}`, gotBody)
	})

	t.Run("set rejects malformed files, wrong targets, wildcards, and missing --yes with zero requests", func(t *testing.T) {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer server.Close()

		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
		require.NoError(t, err)
		svc := New(api, &config.Config{OrgID: "org-acme", Interactive: false})

		validFile := `{"org_id":"org-acme","account_id":"acct-acme","etag":"\"etag-1\"","catalog_revision":"cat-1","bindings":[]}`
		for name, tc := range map[string]struct {
			body    string
			yes     bool
			wantErr string
		}{
			"missing --yes non-interactive": {validFile, false, "requires --yes"},
			"unknown field":                 {`{"org_id":"org-acme","account_id":"acct-acme","etag":"\"e\"","catalog_revision":"c","bindings":[],"extra":1}`, true, "unknown field"},
			"trailing tokens":               {validFile + ` {}`, true, "exactly one JSON object"},
			"wrong org_id":                  {`{"org_id":"org-other","account_id":"acct-acme","etag":"\"e\"","catalog_revision":"c","bindings":[]}`, true, "targets org"},
			"wrong account_id":              {`{"org_id":"org-acme","account_id":"acct-other","etag":"\"e\"","catalog_revision":"c","bindings":[]}`, true, "targets account"},
			"missing etag":                  {`{"org_id":"org-acme","account_id":"acct-acme","catalog_revision":"c","bindings":[]}`, true, "missing etag"},
			"wildcard etag":                 {`{"org_id":"org-acme","account_id":"acct-acme","etag":"*","catalog_revision":"c","bindings":[]}`, true, "wildcard"},
			"missing catalog_revision":      {`{"org_id":"org-acme","account_id":"acct-acme","etag":"\"e\"","bindings":[]}`, true, "missing catalog_revision"},
			"missing bindings":              {`{"org_id":"org-acme","account_id":"acct-acme","etag":"\"e\"","catalog_revision":"c"}`, true, "bindings array"},
			"null bindings":                 {`{"org_id":"org-acme","account_id":"acct-acme","etag":"\"e\"","catalog_revision":"c","bindings":null}`, true, "bindings array"},
			"role and role_id together":     {`{"org_id":"org-acme","account_id":"acct-acme","etag":"\"e\"","catalog_revision":"c","bindings":[{"role":"app_editor","role_id":"r1","scope":{"kind":"app","id":"a1"}}]}`, true, "not both"},
		} {
			t.Run(name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "access.json")
				require.NoError(t, os.WriteFile(path, []byte(tc.body), 0600))
				_, err := captureStdout(t, func() error {
					return svc.SetAccessFromFile(context.Background(), "acct-acme", path, tc.yes, false)
				})
				require.ErrorContains(t, err, tc.wantErr)
				require.Zero(t, calls)
			})
		}
	})
}

func TestAccessErrorsPreserveDetailsWithoutRetry(t *testing.T) {
	for name, tc := range map[string]struct {
		status     int
		payload    string
		wantCode   string
		wantSubstr []string
	}{
		"412 stale etag": {
			status:     http.StatusPreconditionFailed,
			payload:    `{"error":"access_changed","code":"access_changed","description":"account access has changed; review it again before saving","user_error":true}`,
			wantCode:   "conflict",
			wantSubstr: []string{"account access has changed", "nuon access get --account-id acct-acme"},
		},
		"409 catalog changed": {
			status:     http.StatusConflict,
			payload:    `{"error":"role_catalog_changed","code":"role_catalog_changed","description":"role definitions have changed; review the current roles before saving","user_error":true}`,
			wantCode:   "conflict",
			wantSubstr: []string{"role definitions have changed", "nuon roles list", "nuon access get --account-id acct-acme"},
		},
		"403 binding_index 0 and required_permission": {
			status:     http.StatusForbidden,
			payload:    `{"error":"role_exceeds_caller_authority","code":"role_exceeds_caller_authority","description":"caller lacks grant authority","binding_index":0,"required_permission":"install.execute","user_error":true}`,
			wantCode:   "forbidden",
			wantSubstr: []string{"binding[0]:", "caller lacks grant authority", "required permission: install.execute"},
		},
		"400 final_org_admin_required": {
			status:     http.StatusBadRequest,
			payload:    `{"error":"final_org_admin_required","code":"final_org_admin_required","description":"org must keep at least one admin","user_error":true}`,
			wantCode:   "invalid_request",
			wantSubstr: []string{"org must keep at least one admin"},
		},
		"403 self_edit_forbidden": {
			status:     http.StatusForbidden,
			payload:    `{"error":"self_edit_forbidden","code":"self_edit_forbidden","description":"access cannot be edited: self_edit_forbidden","user_error":true}`,
			wantCode:   "forbidden",
			wantSubstr: []string{"self_edit_forbidden"},
		},
		"404 scope_not_found at binding_index 0": {
			status:     http.StatusNotFound,
			payload:    `{"error":"scope_not_found","code":"scope_not_found","description":"scope resource is not in this org","binding_index":0,"user_error":true}`,
			wantCode:   "not_found",
			wantSubstr: []string{"binding[0]:", "scope resource is not in this org"},
		},
	} {
		for _, mode := range []string{"table", "json", "agent"} {
			t.Run(name+"/"+mode, func(t *testing.T) {
				prevAgent := agentmode.Enabled()
				t.Cleanup(func() {
					agentmode.SetEnabled(prevAgent)
					ui.SetJSONOutput(false)
				})
				agentmode.SetEnabled(mode == "agent")
				ui.SetJSONOutput(mode == "json")

				puts := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					require.Equal(t, http.MethodPut, r.Method)
					puts++
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.payload)
				}))
				defer server.Close()

				path := filepath.Join(t.TempDir(), "access.json")
				require.NoError(t, os.WriteFile(path, []byte(`{"org_id":"org-acme","account_id":"acct-acme","etag":"\"stale-etag\"","catalog_revision":"cat-1","bindings":[]}`), 0600))

				api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
				require.NoError(t, err)
				svc := New(api, &config.Config{OrgID: "org-acme"})

				out, err := captureStdout(t, func() error {
					return svc.SetAccessFromFile(context.Background(), "acct-acme", path, true, mode != "table")
				})
				require.Error(t, err)
				require.Equal(t, 1, puts, "conflicts and errors must never retry")

				switch mode {
				case "agent":
					decoder := json.NewDecoder(strings.NewReader(out))
					var env struct {
						OK    bool `json:"ok"`
						Error struct {
							Code    string `json:"code"`
							Message string `json:"message"`
						} `json:"error"`
					}
					require.NoError(t, decoder.Decode(&env))
					require.Equal(t, io.EOF, decoder.Decode(new(any)))
					require.False(t, env.OK)
					require.Equal(t, tc.wantCode, env.Error.Code)
					for _, sub := range tc.wantSubstr {
						require.Contains(t, env.Error.Message, sub)
					}
				case "json":
					var jerr struct {
						Error string `json:"error"`
					}
					require.NoError(t, json.Unmarshal([]byte(out), &jerr))
					for _, sub := range tc.wantSubstr {
						require.Contains(t, jerr.Error, sub)
					}
				default:
					for _, sub := range tc.wantSubstr {
						require.Contains(t, out, sub)
					}
				}
			})
		}
	}
}

func TestRenderAccessDiff(t *testing.T) {
	current := &models.AccountAccountAccess{
		OrgID:           "org-acme",
		AccountID:       "acct-acme",
		CatalogRevision: "cat-1",
		Bindings: []*models.AccountAccessBinding{
			{
				ID:        "bind-1",
				RoleID:    "role-app-reader",
				ScopeKind: "app",
				ScopeID:   "app-1",
				Status:    "valid",
				Role:      &models.AppRoleDefinition{SystemKey: "app_reader", Title: "App Reader"},
			},
		},
	}

	t.Run("matching tuple without binding_id counts as unchanged and duplicate new entries deduplicate", func(t *testing.T) {
		file := &AccessFile{
			OrgID:           "org-acme",
			AccountID:       "acct-acme",
			ETag:            `"rev-1"`,
			CatalogRevision: "cat-1",
			Bindings: []AccessFileBinding{
				{Role: "app_reader", Scope: &models.PermissionsBindingScope{Kind: "app", ID: "app-1"}},
				{Role: "app_editor", Scope: &models.PermissionsBindingScope{Kind: "app", ID: "app-2"}},
				{RoleID: "role-app-editor", Scope: &models.PermissionsBindingScope{Kind: "app", ID: "app-2"}},
			},
		}
		desired := []*models.AccountAccessAssignment{
			{RoleID: "role-app-reader", Scope: &models.PermissionsBindingScope{Kind: "app", ID: "app-1"}},
			{RoleID: "role-app-editor", Scope: &models.PermissionsBindingScope{Kind: "app", ID: "app-2"}},
			{RoleID: "role-app-editor", Scope: &models.PermissionsBindingScope{Kind: "app", ID: "app-2"}},
		}

		out, err := captureStdout(t, func() error {
			renderAccessDiff(current, file, desired, `"rev-1"`)
			return nil
		})
		require.NoError(t, err)
		require.Contains(t, out, "1 added, 0 removed, 1 unchanged.")
		require.Contains(t, out, "unchanged (bind-1)")
		require.Equal(t, 1, strings.Count(out, "+ app_editor"))
	})

	t.Run("clearing final effective editable access warns about server restriction", func(t *testing.T) {
		file := &AccessFile{OrgID: "org-acme", AccountID: "acct-acme", ETag: `"rev-1"`, CatalogRevision: "cat-1", Bindings: []AccessFileBinding{}}
		out, err := captureStdout(t, func() error {
			renderAccessDiff(current, file, nil, `"rev-1"`)
			return nil
		})
		require.NoError(t, err)
		require.Contains(t, out, "0 added, 1 removed, 0 unchanged.")
		require.Contains(t, out, "no valid editable or protected bindings will remain")
	})

	t.Run("removing final valid binding while keeping stale binding still warns", func(t *testing.T) {
		withStale := &models.AccountAccountAccess{
			OrgID:           "org-acme",
			AccountID:       "acct-acme",
			CatalogRevision: "cat-1",
			Bindings: []*models.AccountAccessBinding{
				{
					ID:        "bind-valid",
					RoleID:    "role-app-reader",
					ScopeKind: "app",
					ScopeID:   "app-1",
					Status:    "valid",
					Role:      &models.AppRoleDefinition{SystemKey: "app_reader", Title: "App Reader"},
				},
				{
					ID:        "bind-stale",
					RoleID:    "role-old",
					ScopeKind: "app",
					ScopeID:   "app-deleted",
					Status:    "stale",
				},
			},
		}
		file := &AccessFile{
			OrgID:           "org-acme",
			AccountID:       "acct-acme",
			ETag:            `"rev-1"`,
			CatalogRevision: "cat-1",
			Bindings:        []AccessFileBinding{{BindingID: "bind-stale"}},
		}
		desired := []*models.AccountAccessAssignment{{BindingID: "bind-stale"}}
		out, err := captureStdout(t, func() error {
			renderAccessDiff(withStale, file, desired, `"rev-1"`)
			return nil
		})
		require.NoError(t, err)
		require.Contains(t, out, "0 added, 1 removed, 1 unchanged.")
		require.Contains(t, out, "no valid editable or protected bindings will remain")
	})

	t.Run("clearing editable access when valid protected binding remains prints note", func(t *testing.T) {
		withProtected := *current
		withProtected.ProtectedBindings = []*models.AccountAccessBinding{
			{ID: "bind-sys", RoleID: "role-runner", ScopeKind: "runner", ScopeID: "run-1", Status: "valid"},
		}
		file := &AccessFile{OrgID: "org-acme", AccountID: "acct-acme", ETag: `"rev-1"`, CatalogRevision: "cat-1", Bindings: []AccessFileBinding{}}
		out, err := captureStdout(t, func() error {
			renderAccessDiff(&withProtected, file, nil, `"rev-1"`)
			return nil
		})
		require.NoError(t, err)
		require.Contains(t, out, "clearing editable bindings does not remove the member or delete the service account")
	})

	t.Run("altered retained bindings and unknown or protected binding IDs are flagged invalid", func(t *testing.T) {
		withProtected := &models.AccountAccountAccess{
			OrgID:           "org-acme",
			AccountID:       "act01k234567890abcdef1234567",
			CatalogRevision: "cat-1",
			Bindings: []*models.AccountAccessBinding{
				{
					ID:         "rbd01k234567890abcdef1234561",
					RoleID:     "rol01k234567890abcdef1234561",
					ScopeKind:  "install",
					ScopeID:    "ins01k234567890abcdef1234561",
					ScopeLabel: "acme-prod",
					Status:     "valid",
					Role:       &models.AppRoleDefinition{SystemKey: "install_reader", Title: "Install Reader"},
				},
				{
					ID:         "rbd01k234567890abcdef1234562",
					RoleID:     "rol01k234567890abcdef1234561",
					ScopeKind:  "install",
					ScopeID:    "ins01k234567890abcdef1234562",
					ScopeLabel: "acme-prod",
					Status:     "valid",
					Role:       &models.AppRoleDefinition{SystemKey: "install_reader", Title: "Install Reader"},
				},
			},
			ProtectedBindings: []*models.AccountAccessBinding{
				{ID: "rbd01k234567890abcdef1234569", RoleID: "rol-runner", ScopeKind: "runner", ScopeID: "run-1", Status: "valid"},
			},
		}
		file := &AccessFile{
			OrgID:           "org-acme",
			AccountID:       "act01k234567890abcdef1234567",
			ETag:            `"rev-1"`,
			CatalogRevision: "cat-1",
			Bindings: []AccessFileBinding{
				// Role modified while keeping binding_id.
				{BindingID: "rbd01k234567890abcdef1234561", RoleID: "rol01k234567890abcdef1234562", Scope: &models.PermissionsBindingScope{Kind: "install", ID: "ins01k234567890abcdef1234561"}},
				// Scope modified while keeping binding_id.
				{BindingID: "rbd01k234567890abcdef1234562", RoleID: "rol01k234567890abcdef1234561", Scope: &models.PermissionsBindingScope{Kind: "install", ID: "*"}},
				// Unknown binding_id.
				{BindingID: "rbd01k234567890abcdef0000000"},
				// Protected binding_id.
				{BindingID: "rbd01k234567890abcdef1234569"},
			},
		}
		desired := []*models.AccountAccessAssignment{
			{BindingID: "rbd01k234567890abcdef1234561", RoleID: "rol01k234567890abcdef1234562", Scope: &models.PermissionsBindingScope{Kind: "install", ID: "ins01k234567890abcdef1234561"}},
			{BindingID: "rbd01k234567890abcdef1234562", RoleID: "rol01k234567890abcdef1234561", Scope: &models.PermissionsBindingScope{Kind: "install", ID: "*"}},
			{BindingID: "rbd01k234567890abcdef0000000"},
			{BindingID: "rbd01k234567890abcdef1234569"},
		}

		out, err := captureStdout(t, func() error {
			return renderAccessDiff(withProtected, file, desired, `"rev-1"`)
		})
		require.EqualError(t, err, "fix the 4 problems marked ! above before applying")
		require.NotContains(t, out, "unchanged (rbd01k234567890abcdef1234561)")
		require.NotContains(t, out, "unchanged (rbd01k234567890abcdef1234562)")
		require.Contains(t, out, "! binding[0]: rbd01k234567890abcdef1234561 was modified")
		require.Contains(t, out, "! binding[1]: rbd01k234567890abcdef1234562 was modified")
		require.Contains(t, out, "! binding[2]: rbd01k234567890abcdef0000000 is not an editable binding")
		require.Contains(t, out, "! binding[3]: rbd01k234567890abcdef1234569 is a protected binding")
		require.Contains(t, out, "0 added, 0 removed, 0 unchanged.")
	})

	t.Run("stops before the prompt when the server would reject the file", func(t *testing.T) {
		file := &AccessFile{OrgID: "org-acme", AccountID: "acct-acme", ETag: `"rev-1"`, CatalogRevision: "cat-1", Bindings: []AccessFileBinding{{BindingID: "bind-1"}}}
		desired := []*models.AccountAccessAssignment{{BindingID: "bind-1"}}
		staleCatalog := *current
		staleCatalog.CatalogRevision = "cat-2"
		locked := *current
		locked.Manage = &models.AccountAccessCapability{Allowed: false, Reason: "self_edit_forbidden"}

		for name, tc := range map[string]struct {
			snapshot *models.AccountAccountAccess
			etag     string
			wantErr  string
		}{
			"file matches current access": {current, `"rev-1"`, ""},
			"access changed since export": {current, `"rev-2"`, "account access changed since this file was exported"},
			"role catalog changed":        {&staleCatalog, `"rev-1"`, "role definitions changed since this file was exported"},
			"account cannot be edited":    {&locked, `"rev-1"`, "access cannot be edited: self_edit_forbidden"},
		} {
			t.Run(name, func(t *testing.T) {
				_, err := captureStdout(t, func() error {
					return renderAccessDiff(tc.snapshot, file, desired, tc.etag)
				})
				if tc.wantErr == "" {
					require.NoError(t, err)
					return
				}
				require.ErrorContains(t, err, tc.wantErr)
			})
		}
	})

	t.Run("snapshot and diff distinguish duplicate resource labels by showing IDs and conspicuous wildcards", func(t *testing.T) {
		snapshot := &models.AccountAccountAccess{
			OrgID:           "org01k234567890abcdef1234567",
			AccountID:       "act01k234567890abcdef1234567",
			CatalogRevision: "cat-1",
			Bindings: []*models.AccountAccessBinding{
				{
					ID:         "rbd01k234567890abcdef1234561",
					RoleID:     "rol01k234567890abcdef1234561",
					ScopeKind:  "install",
					ScopeID:    "ins01k234567890abcdef1234561",
					ScopeLabel: "acme-prod",
					Status:     "valid",
					Role:       &models.AppRoleDefinition{SystemKey: "install_reader", Title: "Install Reader"},
				},
				{
					ID:         "rbd01k234567890abcdef1234562",
					RoleID:     "rol01k234567890abcdef1234561",
					ScopeKind:  "install",
					ScopeID:    "ins01k234567890abcdef1234562",
					ScopeLabel: "acme-prod",
					Status:     "valid",
					Role:       &models.AppRoleDefinition{SystemKey: "install_reader", Title: "Install Reader"},
				},
				{
					ID:         "rbd01k234567890abcdef1234563",
					RoleID:     "rol01k234567890abcdef1234562",
					ScopeKind:  "app",
					ScopeID:    "*",
					ScopeLabel: "All resources (including future resources)",
					Status:     "valid",
					Role:       &models.AppRoleDefinition{SystemKey: "app_editor", Title: "App Editor"},
				},
			},
		}

		snapOut, err := captureStdout(t, func() error {
			renderAccessSnapshot(snapshot)
			return nil
		})
		require.NoError(t, err)
		require.Contains(t, snapOut, "RESOURCE ID")
		require.Contains(t, snapOut, "ins01k234567890abcdef1234561")
		require.Contains(t, snapOut, "ins01k234567890abcdef1234562")
		require.Contains(t, snapOut, "acme-prod")
		require.Contains(t, snapOut, "all apps")

		file := &AccessFile{OrgID: snapshot.OrgID, AccountID: snapshot.AccountID, ETag: `"rev-1"`, CatalogRevision: "cat-1", Bindings: []AccessFileBinding{}}
		diffOut, err := captureStdout(t, func() error {
			renderAccessDiff(snapshot, file, nil, `"rev-1"`)
			return nil
		})
		require.NoError(t, err)
		require.Contains(t, diffOut, "install/ins01k234567890abcdef1234561 (acme-prod)")
		require.Contains(t, diffOut, "install/ins01k234567890abcdef1234562 (acme-prod)")
		require.Contains(t, diffOut, "app/* (all apps)")
	})
}

func TestSetAccessPreservesCatalogAPIErrorClassification(t *testing.T) {
	for name, tc := range map[string]struct {
		status     int
		body       string
		roleKey    string
		wantCode   string
		wantSubstr string
	}{
		"403 forbidden": {
			status:     http.StatusForbidden,
			body:       `{"error":"forbidden","description":"missing permission"}`,
			roleKey:    "app_editor",
			wantCode:   "forbidden",
			wantSubstr: "missing permission",
		},
		"500 server error": {
			status:     http.StatusInternalServerError,
			body:       `{"error":"internal_error","description":"db offline"}`,
			roleKey:    "app_editor",
			wantCode:   "server_error",
			wantSubstr: "server error",
		},
		"unknown role key stays user_error with binding index": {
			status:     http.StatusOK,
			body:       `[{"id":"role-app-editor","system_key":"app_editor","title":"App Editor","managed":true,"workload_only":false}]`,
			roleKey:    "nonexistent_role",
			wantCode:   "user_error",
			wantSubstr: "binding[0]: unknown role",
		},
	} {
		t.Run(name, func(t *testing.T) {
			prevAgent := agentmode.Enabled()
			t.Cleanup(func() {
				agentmode.SetEnabled(prevAgent)
				ui.SetJSONOutput(false)
			})
			agentmode.SetEnabled(true)
			ui.SetJSONOutput(false)

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "/v1/role-definitions", r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()

			path := filepath.Join(t.TempDir(), "access.json")
			require.NoError(t, os.WriteFile(path, []byte(fmt.Sprintf(`{"org_id":"org-acme","account_id":"acct-acme","etag":"\"e1\"","catalog_revision":"cat-1","bindings":[{"role":%q,"scope":{"kind":"app","id":"app-1"}}]}`, tc.roleKey)), 0o600))

			api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
			require.NoError(t, err)
			svc := New(api, &config.Config{OrgID: "org-acme"})

			out, err := captureStdout(t, func() error {
				return svc.SetAccessFromFile(context.Background(), "acct-acme", path, true, true)
			})
			require.Error(t, err)
			var env struct {
				OK    bool `json:"ok"`
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal([]byte(out), &env))
			require.False(t, env.OK)
			require.Equal(t, tc.wantCode, env.Error.Code)
			require.Contains(t, env.Error.Message, tc.wantSubstr)
		})
	}
}
