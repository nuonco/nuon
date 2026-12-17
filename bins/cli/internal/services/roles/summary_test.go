package roles

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/bins/cli/internal/ui/bubbles"
	"github.com/nuonco/nuon/sdks/nuon-go"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func captureStderr(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "stderr")
	require.NoError(t, err)
	prev := os.Stderr
	os.Stderr = file
	runErr := fn()
	os.Stderr = prev
	_, seekErr := file.Seek(0, io.SeekStart)
	require.NoError(t, seekErr)
	out, readErr := io.ReadAll(file)
	require.NoError(t, readErr)
	file.Close()
	return string(out), runErr
}

func TestFormatScopeAndResourceID(t *testing.T) {
	require.Equal(t, "org", FormatScope("org", "org01k234567890abcdef1234567"))
	require.Equal(t, "all apps", FormatScope("app", "*"))
	require.Equal(t, "all installs", FormatScope("install", "*"))
	require.Equal(t, "app/app-1", FormatScope("app", "app-1"))
	require.Equal(t, "install/ins-1", FormatScope("install", "ins-1"))

	require.Equal(t, "* (all apps)", FormatResourceID("app", "*"))
	require.Equal(t, "* (all installs)", FormatResourceID("install", "*"))
	require.Equal(t, "ins01k234567890abcdef1234567", FormatResourceID("install", "ins01k234567890abcdef1234567"))
}

func TestFormatRoleBindingsPreservesBroadScopesAndColumnWidth(t *testing.T) {
	specificApp := &models.AppRoleBinding{
		ID:        "rbd01k234567890abcdef1234561",
		RoleID:    "rol01k234567890abcdef1234561",
		ScopeKind: "app",
		ScopeID:   "app01k234567890abcdef1234561",
		Role:      &models.AppRoleDefinition{SystemKey: "app_editor", Title: "App Editor"},
	}
	specificInstall := &models.AppRoleBinding{
		ID:        "rbd01k234567890abcdef1234562",
		RoleID:    "rol01k234567890abcdef1234562",
		ScopeKind: "install",
		ScopeID:   "ins01k234567890abcdef1234561",
		Role:      &models.AppRoleDefinition{SystemKey: "install_reader", Title: "Install Reader"},
	}
	allApps := &models.AppRoleBinding{
		ID:        "rbd01k234567890abcdef1234563",
		RoleID:    "rol01k234567890abcdef1234561",
		ScopeKind: "app",
		ScopeID:   "*",
		Role:      &models.AppRoleDefinition{SystemKey: "app_editor", Title: "App Editor"},
	}
	allInstalls := &models.AppRoleBinding{
		ID:        "rbd01k234567890abcdef1234564",
		RoleID:    "rol01k234567890abcdef1234562",
		ScopeKind: "install",
		ScopeID:   "*",
		Role:      &models.AppRoleDefinition{SystemKey: "install_reader", Title: "Install Reader"},
	}
	orgBinding := &models.AppRoleBinding{
		ID:        "rbd01k234567890abcdef1234565",
		RoleID:    "rol01k234567890abcdef1234563",
		ScopeKind: "org",
		ScopeID:   "org01k234567890abcdef1234567",
		Role:      &models.AppRoleDefinition{SystemKey: "org_reader", Title: "Org Reader"},
	}
	longRoleWildcard := &models.AppRoleBinding{
		ID:        "rbd01k234567890abcdef1234566",
		RoleID:    "rol01k234567890abcdef1234567",
		ScopeKind: "install",
		ScopeID:   "*",
	}

	cases := map[string]struct {
		bindings []*models.AppRoleBinding
		legacy   []*models.AppRole
		want     string
	}{
		"single org binding": {
			bindings: []*models.AppRoleBinding{orgBinding},
			want:     "org_reader (org)",
		},
		"single wildcard binding": {
			bindings: []*models.AppRoleBinding{allApps},
			want:     "app_editor (all apps)",
		},
		"single realistic nuon app ID avoids clipping": {
			bindings: []*models.AppRoleBinding{specificApp},
			want:     "app_editor (1 app)",
		},
		"single realistic nuon install ID avoids clipping": {
			bindings: []*models.AppRoleBinding{specificInstall},
			want:     "install_reader (1 install)",
		},
		"single long role ID with wildcard preserves wildcard": {
			bindings: []*models.AppRoleBinding{longRoleWildcard},
			want:     "1 binding · all installs",
		},
		"specific app + specific install": {
			bindings: []*models.AppRoleBinding{specificApp, specificInstall},
			want:     "2 bindings · specific resources",
		},
		"wildcard app + wildcard install distinct from specific": {
			bindings: []*models.AppRoleBinding{allApps, allInstalls},
			want:     "2 bindings · all apps, all installs",
		},
		"specific apps only": {
			bindings: []*models.AppRoleBinding{specificApp, {RoleID: "r2", ScopeKind: "app", ScopeID: "app01k234567890abcdef1234562", Role: &models.AppRoleDefinition{SystemKey: "app_reader"}}},
			want:     "2 bindings · specific apps",
		},
		"org plus two scoped": {
			bindings: []*models.AppRoleBinding{orgBinding, specificApp, specificInstall},
			want:     "3 bindings · org + 2 scoped",
		},
		"org plus wildcards plus scoped fits column width": {
			bindings: []*models.AppRoleBinding{orgBinding, allApps, allInstalls, specificApp},
			want:     "4 bindings · org, +2 broad, 1 scoped",
		},
		"legacy fallback deduplicates": {
			legacy: []*models.AppRole{{RoleType: "org_read_only"}, {RoleType: "org_read_only"}},
			want:   "org_read_only",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := FormatRoleBindings(tc.bindings, tc.legacy)
			require.Equal(t, tc.want, got)
			require.LessOrEqual(t, utf8.RuneCountInString(got), bubbles.MaxTableColumnWidth)
		})
	}
}

func TestFormatInviteBindings(t *testing.T) {
	labels := map[string]string{
		"rol01k234567890abcdef1234561": "app_editor",
		"rol01k234567890abcdef1234562": "install_reader",
	}
	bindings := []*models.AppOrgInviteBinding{
		{RoleID: "rol01k234567890abcdef1234561", Scope: &models.PermissionsBindingScope{Kind: "app", ID: "app01k234567890abcdef1234561"}},
		{RoleID: "rol01k234567890abcdef1234562", Scope: &models.PermissionsBindingScope{Kind: "install", ID: "*"}},
		{RoleID: "rol01k234567890abcdef1234563", Scope: &models.PermissionsBindingScope{Kind: "org", ID: "org01k234567890abcdef1234567"}},
	}

	require.Equal(t, "org_admin", FormatInviteBindings(nil, "org_admin", labels))
	require.Equal(t, "2 bindings · all installs + 1 scoped", FormatInviteBindings(bindings[:2], "", labels))
	require.Equal(t, "3 bindings · org, +1 broad, 1 scoped", FormatInviteBindings(bindings, "", labels))
}

func TestRenderBindingTablePreservesRealisticNuonIDs(t *testing.T) {
	entries := []BindingDisplay{
		{
			BindingID: "rbd01k234567890abcdef1234561",
			Role:      "install_editor",
			ScopeKind: "install",
			ScopeID:   "ins01k234567890abcdef1234567",
		},
		{
			BindingID: "rbd01k234567890abcdef1234562",
			Role:      "app_reader",
			ScopeKind: "app",
			ScopeID:   "*",
		},
	}

	out, err := captureStdout(t, func() error {
		RenderBindingTable(entries, true)
		return nil
	})
	require.NoError(t, err)
	require.Contains(t, out, "BINDING ID")
	require.Contains(t, out, "RESOURCE ID")
	require.Contains(t, out, "rbd01k234567890abcdef1234561")
	require.Contains(t, out, "install_editor")
	require.Contains(t, out, "ins01k234567890abcdef1234567")
	require.Contains(t, out, "rbd01k234567890abcdef1234562")
	require.Contains(t, out, "* (all apps)")
}

func TestLoadRoleLabelMapErrorHandling(t *testing.T) {
	t.Run("403 and 404 degrade silently", func(t *testing.T) {
		for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				fmt.Fprint(w, `{"error":"denied"}`)
			}))
			api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
			require.NoError(t, err)

			var labels map[string]string
			stderr, err := captureStderr(t, func() error {
				var loadErr error
				labels, loadErr = LoadRoleLabelMap(context.Background(), api)
				return loadErr
			})
			server.Close()
			require.NoError(t, err)
			require.Nil(t, labels)
			require.Empty(t, stderr)
		}
	})

	t.Run("500 warns on stderr and degrades to role IDs", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `{"error":"boom"}`)
		}))
		defer server.Close()
		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
		require.NoError(t, err)

		var labels map[string]string
		stderr, err := captureStderr(t, func() error {
			var loadErr error
			labels, loadErr = LoadRoleLabelMap(context.Background(), api)
			return loadErr
		})
		require.NoError(t, err)
		require.Nil(t, labels)
		require.Contains(t, stderr, "Warning: could not load role definitions")
	})

	t.Run("context cancellation is propagated", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[]`)
		}))
		defer server.Close()
		api, err := nuon.New(nuon.WithURL(server.URL), nuon.WithOrgID("org-acme"))
		require.NoError(t, err)

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		labels, err := LoadRoleLabelMap(ctx, api)
		require.ErrorIs(t, err, context.Canceled)
		require.Nil(t, labels)
	})
}
