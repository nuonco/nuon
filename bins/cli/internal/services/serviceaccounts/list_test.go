package serviceaccounts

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

func captureSAStdout(t *testing.T, fn func() error) (string, error) {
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

func TestListServiceAccountsSummarizesBindingsWithoutExtraRequests(t *testing.T) {
	calls := 0
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `[
			{
				"id": "act01k234567890abcdef1234561",
				"name": "deploy-bot",
				"email": "deploy-bot@service.nuon.co",
				"roles": [],
				"role_bindings": [
					{"id": "rbd01k234567890abcdef1234561", "role_id": "rol01k234567890abcdef1234561", "scope_kind": "app", "scope_id": "app01k234567890abcdef1234561", "role": {"id": "rol01k234567890abcdef1234561", "system_key": "app_editor"}},
					{"id": "rbd01k234567890abcdef1234562", "role_id": "rol01k234567890abcdef1234562", "scope_kind": "install", "scope_id": "*", "role": {"id": "rol01k234567890abcdef1234562", "system_key": "install_reader"}},
					{"id": "rbd01k234567890abcdef1234563", "role_id": "rol01k234567890abcdef1234563", "scope_kind": "app", "scope_id": "app01k234567890abcdef1234562", "role": {"id": "rol01k234567890abcdef1234563", "system_key": "app_reader"}}
				]
			},
			{
				"id": "act01k234567890abcdef1234562",
				"name": "legacy-bot",
				"email": "legacy-bot@service.nuon.co",
				"roles": [{"role_type": "org_read_only"}],
				"role_bindings": []
			}
		]`)
	}))
	defer server.Close()

	api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org01k234567890abcdef1234567"))
	require.NoError(t, err)
	svc := New(api, &config.Config{OrgID: "org01k234567890abcdef1234567"})

	out, err := captureSAStdout(t, func() error {
		return svc.ListServiceAccounts(context.Background(), false, false, 0, 20, false)
	})
	require.NoError(t, err)
	require.Equal(t, 1, calls, "list must not issue per-row access requests")
	require.Equal(t, "/v1/service-accounts", gotPath)
	require.Contains(t, out, "ROLE BINDINGS")
	require.Contains(t, out, "3 bindings · all installs + 2 scoped")
	require.Contains(t, out, "org_read_only")
}

func TestScopedCreateAndUpdateRolePreserveRealisticNuonIDs(t *testing.T) {
	t.Run("scoped create renders binding ID, role, scope, and resource ID without truncation", func(t *testing.T) {
		var gotMethod, gotPath string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod, gotPath = r.Method, r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{
				"id": "act01k234567890abcdef1234561",
				"name": "deploy-bot",
				"email": "deploy-bot@service.nuon.co",
				"role_bindings": [
					{"id": "rbd01k234567890abcdef1234561", "role_id": "rol01k234567890abcdef1234561", "scope_kind": "install", "scope_id": "ins01k234567890abcdef1234567", "role": {"id": "rol01k234567890abcdef1234561", "system_key": "install_editor"}}
				]
			}`)
		}))
		defer server.Close()

		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org01k234567890abcdef1234567"))
		require.NoError(t, err)
		svc := New(api, &config.Config{OrgID: "org01k234567890abcdef1234567"})

		out, err := captureSAStdout(t, func() error {
			return svc.CreateScopedServiceAccountWithBinding(
				context.Background(),
				"deploy-bot",
				"",
				"rol01k234567890abcdef1234561",
				roles.ScopeInput{InstallID: "ins01k234567890abcdef1234567", InstallIDSet: true},
				false,
			)
		})
		require.NoError(t, err)
		require.Equal(t, http.MethodPost, gotMethod)
		require.Equal(t, "/v1/service-accounts", gotPath)
		require.Contains(t, out, "act01k234567890abcdef1234561")
		require.Contains(t, out, "rbd01k234567890abcdef1234561")
		require.Contains(t, out, "install_editor")
		require.Contains(t, out, "ins01k234567890abcdef1234567")
	})

	t.Run("update-role displays all bindings in untruncated columns", func(t *testing.T) {
		var gotMethod, gotPath string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod, gotPath = r.Method, r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{
				"id": "act01k234567890abcdef1234561",
				"email": "ci@service.nuon.co",
				"roles": [{"role_type": "org_read_only"}],
				"role_bindings": [
					{"id": "rbd01k234567890abcdef1234561", "role_id": "rol01k234567890abcdef1234561", "scope_kind": "org", "scope_id": "org01k234567890abcdef1234567", "role": {"id": "rol01k234567890abcdef1234561", "system_key": "org_reader"}},
					{"id": "rbd01k234567890abcdef1234562", "role_id": "rol01k234567890abcdef1234562", "scope_kind": "app", "scope_id": "app01k234567890abcdef1234567", "role": {"id": "rol01k234567890abcdef1234562", "system_key": "app_editor"}}
				]
			}`)
		}))
		defer server.Close()

		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org01k234567890abcdef1234567"))
		require.NoError(t, err)
		svc := New(api, &config.Config{OrgID: "org01k234567890abcdef1234567"})

		out, err := captureSAStdout(t, func() error {
			return svc.UpdateServiceAccountRole(context.Background(), "act01k234567890abcdef1234561", "org_read_only", false)
		})
		require.NoError(t, err)
		require.Equal(t, http.MethodPatch, gotMethod)
		require.Equal(t, "/v1/service-accounts/act01k234567890abcdef1234561/role", gotPath)
		require.Contains(t, out, "rbd01k234567890abcdef1234561")
		require.Contains(t, out, "org_reader")
		require.Contains(t, out, "org01k234567890abcdef1234567")
		require.Contains(t, out, "rbd01k234567890abcdef1234562")
		require.Contains(t, out, "app_editor")
		require.Contains(t, out, "app01k234567890abcdef1234567")
	})
}
