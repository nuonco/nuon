package orgs

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/bins/cli/internal/config"
	"github.com/nuonco/nuon/bins/cli/internal/services/roles"
	"github.com/nuonco/nuon/sdks/nuon-go"
)

func captureOrgOutput(t *testing.T, fn func() error) (stdout, stderr string, err error) {
	t.Helper()
	outFile, err := os.CreateTemp(t.TempDir(), "stdout")
	require.NoError(t, err)
	errFile, err := os.CreateTemp(t.TempDir(), "stderr")
	require.NoError(t, err)
	prevOut, prevErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outFile, errFile
	runErr := fn()
	os.Stdout, os.Stderr = prevOut, prevErr
	_, seekErr := outFile.Seek(0, io.SeekStart)
	require.NoError(t, seekErr)
	_, seekErr = errFile.Seek(0, io.SeekStart)
	require.NoError(t, seekErr)
	outBytes, readErr := io.ReadAll(outFile)
	require.NoError(t, readErr)
	errBytes, readErr := io.ReadAll(errFile)
	require.NoError(t, readErr)
	outFile.Close()
	errFile.Close()
	return string(outBytes), string(errBytes), runErr
}

func TestListMembersFormattingAndRequests(t *testing.T) {
	t.Run("active members only skips role-definitions lookup and passes search/pagination", func(t *testing.T) {
		roleDefCalls := 0
		var gotQuery, unexpectedPath string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/v1/orgs/current/members":
				gotQuery = r.URL.RawQuery
				fmt.Fprint(w, `[
					{
						"id": "act01k234567890abcdef1234561",
						"account_id": "act01k234567890abcdef1234561",
						"email": "alex@example.com",
						"name": "Alex",
						"status": "active",
						"role_bindings": [
							{"id": "rbd01k234567890abcdef1234561", "role_id": "rol01k234567890abcdef1234561", "scope_kind": "app", "scope_id": "app01k234567890abcdef1234561", "role": {"id": "rol01k234567890abcdef1234561", "system_key": "app_editor", "title": "App Editor"}},
							{"id": "rbd01k234567890abcdef1234562", "role_id": "rol01k234567890abcdef1234562", "scope_kind": "install", "scope_id": "*", "role": {"id": "rol01k234567890abcdef1234562", "system_key": "install_reader", "title": "Install Reader"}},
							{"id": "rbd01k234567890abcdef1234563", "role_id": "rol01k234567890abcdef1234563", "scope_kind": "org", "scope_id": "org01k234567890abcdef1234567", "role": {"id": "rol01k234567890abcdef1234563", "system_key": "org_reader", "title": "Org Reader"}}
						]
					}
				]`)
			case "/v1/role-definitions":
				roleDefCalls++
				w.WriteHeader(http.StatusInternalServerError)
			default:
				unexpectedPath = r.Method + " " + r.URL.Path
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer server.Close()

		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org01k234567890abcdef1234567"))
		require.NoError(t, err)
		svc := New(api, &config.Config{OrgID: "org01k234567890abcdef1234567"})

		out, stderr, err := captureOrgOutput(t, func() error {
			return svc.ListMembers(context.Background(), 10, 5, "alex", false)
		})
		require.NoError(t, err)
		require.Empty(t, unexpectedPath)
		require.Empty(t, stderr)
		require.Zero(t, roleDefCalls, "active members carry preloaded role bindings")
		require.Contains(t, gotQuery, "q=alex")
		require.Contains(t, gotQuery, "offset=10")
		require.Contains(t, gotQuery, "limit=5")
		require.Contains(t, out, "ROLE BINDINGS")
		require.Contains(t, out, "act01k234567890abcdef1234561")
		require.Contains(t, out, "3 bindings · org, +1 broad, 1 scoped")
	})

	t.Run("pending scoped invites resolve role keys once and handle catalog errors appropriately", func(t *testing.T) {
		for name, tc := range map[string]struct {
			roleDefStatus int
			wantWarn      bool
			wantSubstr    []string
		}{
			"role definitions allowed": {
				roleDefStatus: http.StatusOK,
				wantSubstr:    []string{"app_editor (1 app)", "app_editor (all apps)"},
			},
			"role definitions forbidden": {
				roleDefStatus: http.StatusForbidden,
				wantSubstr:    []string{"rol01k234567890abcdef1234561 (1 app)", "rol01k234567890abcdef1234561 (all apps)"},
			},
			"role definitions server error warns": {
				roleDefStatus: http.StatusInternalServerError,
				wantWarn:      true,
				wantSubstr:    []string{"rol01k234567890abcdef1234561 (1 app)", "rol01k234567890abcdef1234561 (all apps)"},
			},
		} {
			t.Run(name, func(t *testing.T) {
				roleDefCalls := 0
				var unexpectedPath string
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					switch r.URL.Path {
					case "/v1/orgs/current/members":
						fmt.Fprint(w, `[
							{
								"id": "inv01k234567890abcdef1234561",
								"invite_id": "inv01k234567890abcdef1234561",
								"email": "one@example.com",
								"status": "invited",
								"invite_bindings": [{"role_id": "rol01k234567890abcdef1234561", "scope": {"kind": "app", "id": "app01k234567890abcdef1234561"}}]
							},
							{
								"id": "inv01k234567890abcdef1234562",
								"invite_id": "inv01k234567890abcdef1234562",
								"email": "two@example.com",
								"status": "invited",
								"invite_bindings": [{"role_id": "rol01k234567890abcdef1234561", "scope": {"kind": "app", "id": "*"}}]
							}
						]`)
					case "/v1/role-definitions":
						roleDefCalls++
						w.WriteHeader(tc.roleDefStatus)
						if tc.roleDefStatus == http.StatusOK {
							fmt.Fprint(w, `[{"id":"rol01k234567890abcdef1234561","system_key":"app_editor","title":"App Editor"}]`)
						} else {
							fmt.Fprint(w, `{"error":"unavailable"}`)
						}
					default:
						unexpectedPath = r.Method + " " + r.URL.Path
						w.WriteHeader(http.StatusNotFound)
					}
				}))
				defer server.Close()

				api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org01k234567890abcdef1234567"))
				require.NoError(t, err)
				svc := New(api, &config.Config{OrgID: "org01k234567890abcdef1234567"})

				out, stderr, err := captureOrgOutput(t, func() error {
					return svc.ListMembers(context.Background(), 0, 20, "", false)
				})
				require.NoError(t, err)
				require.Empty(t, unexpectedPath)
				require.Equal(t, 1, roleDefCalls, "expected at most one role-definitions lookup per page")
				if tc.wantWarn {
					require.Contains(t, stderr, "Warning: could not load role definitions")
				} else {
					require.Empty(t, stderr)
				}
				for _, sub := range tc.wantSubstr {
					require.Contains(t, out, sub)
				}
			})
		}
	})
}

func TestListInvitesReadableAccess(t *testing.T) {
	roleDefCalls := 0
	var unexpectedPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/orgs/current/invites":
			fmt.Fprint(w, `[
				{"id": "inv01k234567890abcdef1234561", "email": "a@example.com", "status": "pending", "role_type": "org_read_only"},
				{"id": "inv01k234567890abcdef1234562", "email": "b@example.com", "status": "pending", "bindings": [
					{"role_id": "rol01k234567890abcdef1234561", "scope": {"kind": "app", "id": "app01k234567890abcdef1234561"}},
					{"role_id": "rol01k234567890abcdef1234562", "scope": {"kind": "install", "id": "*"}}
				]},
				{"id": "inv01k234567890abcdef1234563", "email": "c@example.com", "status": "pending", "bindings": [
					{"role_id": "rol01k234567890abcdef1234561", "scope": {"kind": "app", "id": "app01k234567890abcdef1234562"}}
				]}
			]`)
		case "/v1/role-definitions":
			roleDefCalls++
			fmt.Fprint(w, `[
				{"id":"rol01k234567890abcdef1234561","system_key":"app_editor","title":"App Editor"},
				{"id":"rol01k234567890abcdef1234562","system_key":"install_reader","title":"Install Reader"}
			]`)
		default:
			unexpectedPath = r.Method + " " + r.URL.Path
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org01k234567890abcdef1234567"))
	require.NoError(t, err)
	svc := New(api, &config.Config{OrgID: "org01k234567890abcdef1234567"})

	out, stderr, err := captureOrgOutput(t, func() error {
		return svc.ListInvites(context.Background(), 0, 20, false)
	})
	require.NoError(t, err)
	require.Empty(t, unexpectedPath)
	require.Empty(t, stderr)
	require.Equal(t, 1, roleDefCalls, "role definitions must be fetched at most once for all invites")
	require.Contains(t, out, "ROLE BINDINGS")
	require.Contains(t, out, "org_read_only")
	require.Contains(t, out, "2 bindings · all installs + 1 scoped")
	require.Contains(t, out, "app_editor (1 app)")

	// JSON mode makes zero role-definition requests.
	roleDefCalls = 0
	_, _, err = captureOrgOutput(t, func() error {
		return svc.ListInvites(context.Background(), 0, 20, true)
	})
	require.NoError(t, err)
	require.Zero(t, roleDefCalls)
}

func TestUpdateUserRoleDisplaysAllBindings(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{
			"id": "act01k234567890abcdef1234561",
			"email": "alex@example.com",
			"role_bindings": [
				{"id": "rbd01k234567890abcdef1234561", "role_id": "rol01k234567890abcdef1234561", "scope_kind": "org", "scope_id": "org01k234567890abcdef1234567", "role": {"system_key": "org_reader"}},
				{"id": "rbd01k234567890abcdef1234562", "role_id": "rol01k234567890abcdef1234562", "scope_kind": "install", "scope_id": "ins01k234567890abcdef1234567", "role": {"system_key": "install_editor"}}
			]
		}`)
	}))
	defer server.Close()

	api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org01k234567890abcdef1234567"))
	require.NoError(t, err)
	svc := New(api, &config.Config{OrgID: "org01k234567890abcdef1234567"})

	out, _, err := captureOrgOutput(t, func() error {
		return svc.UpdateUserRole(context.Background(), "act01k234567890abcdef1234561", "org_read_only", false)
	})
	require.NoError(t, err)
	for _, want := range []string{"org_reader", "rbd01k234567890abcdef1234561", "install_editor", "ins01k234567890abcdef1234567"} {
		require.Contains(t, out, want)
	}
}

func TestCreateInviteTablePreservesRealisticIDsAndDegradesOnLookupFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/orgs/current/invites/scoped":
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{
				"id": "inv01k234567890abcdef1234567",
				"email": "dev@example.com",
				"status": "pending",
				"bindings": [
					{"role_id": "rol01k234567890abcdef1234561", "scope": {"kind": "install", "id": "ins01k234567890abcdef1234567"}}
				]
			}`)
		case "/v1/role-definitions":
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `{"error":"catalog offline"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org01k234567890abcdef1234567"))
	require.NoError(t, err)
	svc := New(api, &config.Config{OrgID: "org01k234567890abcdef1234567"})

	out, stderr, err := captureOrgOutput(t, func() error {
		return svc.CreateInvite(context.Background(), "dev@example.com", "", "rol01k234567890abcdef1234561", roles.ScopeInput{InstallID: "ins01k234567890abcdef1234567", InstallIDSet: true}, false)
	})
	require.NoError(t, err, "created invite must still report success when role-label lookup fails")
	require.Contains(t, stderr, "Warning: could not load role definitions")
	require.Contains(t, out, "inv01k234567890abcdef1234567")
	require.Contains(t, out, "rol01k234567890abcdef1234561")
	require.Contains(t, out, "ins01k234567890abcdef1234567")
}
