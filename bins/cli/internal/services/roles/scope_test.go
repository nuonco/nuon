package roles

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/bins/cli/internal/config"
	"github.com/nuonco/nuon/sdks/nuon-go"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func TestScopeInputResolve(t *testing.T) {
	for name, tc := range map[string]struct {
		input   ScopeInput
		orgID   string
		want    *models.PermissionsBindingScope
		wantErr string
	}{
		"none":              {input: ScopeInput{}, orgID: "org-acme", want: nil},
		"org":               {input: ScopeInput{Org: true}, orgID: "org-acme", want: &models.PermissionsBindingScope{Kind: "org", ID: "org-acme"}},
		"org without cfg":   {input: ScopeInput{Org: true}, orgID: "", wantErr: "current org is not set"},
		"app-id":            {input: ScopeInput{AppID: "app-acme"}, orgID: "org-acme", want: &models.PermissionsBindingScope{Kind: "app", ID: "app-acme"}},
		"install-id":        {input: ScopeInput{InstallID: "inl-acme"}, orgID: "org-acme", want: &models.PermissionsBindingScope{Kind: "install", ID: "inl-acme"}},
		"all-apps":          {input: ScopeInput{AllApps: true}, orgID: "org-acme", want: &models.PermissionsBindingScope{Kind: "app", ID: "*"}},
		"all-installs":      {input: ScopeInput{AllInstalls: true}, orgID: "org-acme", want: &models.PermissionsBindingScope{Kind: "install", ID: "*"}},
		"explicit":          {input: ScopeInput{ScopeKind: "app", ScopeID: "app-acme"}, orgID: "org-acme", want: &models.PermissionsBindingScope{Kind: "app", ID: "app-acme"}},
		"explicit wildcard": {input: ScopeInput{ScopeKind: "install", ScopeID: "*"}, orgID: "org-acme", want: &models.PermissionsBindingScope{Kind: "install", ID: "*"}},
		"explicit org default": {
			input: ScopeInput{ScopeKind: "org"},
			orgID: "org-acme",
			want:  &models.PermissionsBindingScope{Kind: "org", ID: "org-acme"},
		},
		"missing scope-id":           {input: ScopeInput{ScopeKind: "app"}, orgID: "org-acme", wantErr: "both required"},
		"missing scope-kind":         {input: ScopeInput{ScopeID: "app-acme"}, orgID: "org-acme", wantErr: "both required"},
		"org and all-apps":           {input: ScopeInput{Org: true, AllApps: true}, orgID: "org-acme", wantErr: "only one scope"},
		"app and explicit":           {input: ScopeInput{AppID: "app-acme", ScopeKind: "app", ScopeID: "app-acme"}, orgID: "org-acme", wantErr: "only one scope"},
		"whitespace app-id":          {input: ScopeInput{AppID: "   "}, orgID: "org-acme", wantErr: "--app-id cannot be empty"},
		"explicitly empty app-id":    {input: ScopeInput{AppIDSet: true}, orgID: "org-acme", wantErr: "--app-id cannot be empty"},
		"explicitly empty install":   {input: ScopeInput{InstallIDSet: true}, orgID: "org-acme", wantErr: "--install-id cannot be empty"},
		"explicitly empty scope-id":  {input: ScopeInput{ScopeKind: "org", ScopeKindSet: true, ScopeIDSet: true}, orgID: "org-acme", wantErr: "--scope-id cannot be empty"},
		"wildcard app-id shortcut":   {input: ScopeInput{AppID: "*", AppIDSet: true}, orgID: "org-acme", wantErr: "use --all-apps"},
		"wildcard install shortcut":  {input: ScopeInput{InstallID: " * ", InstallIDSet: true}, orgID: "org-acme", wantErr: "use --all-installs"},
		"explicit app wildcard kept": {input: ScopeInput{ScopeKind: "app", ScopeID: "*"}, orgID: "org-acme", want: &models.PermissionsBindingScope{Kind: "app", ID: "*"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := tc.input.Resolve(tc.orgID)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestListAndGetRoles(t *testing.T) {
	const payload = `[
		{
			"id": "role-install-reader",
			"system_key": "install_reader",
			"title": "Install Reader",
			"description": "Read installs",
			"scopes": ["org", "app", "install"],
			"managed": true,
			"workload_only": false,
			"assignment": {
				"supported_scopes": ["org", "app", "install"],
				"eligible": true,
				"presentation": {"grid": {"row": "install", "column": "reader"}, "summary": "Inspect installs."}
			}
		},
		{
			"id": "role-runner",
			"system_key": "runner",
			"title": "Runner",
			"scopes": ["runner"],
			"managed": true,
			"workload_only": true,
			"assignment": {"supported_scopes": ["runner"], "eligible": false, "reason": "workload_only"}
		},
		{
			"id": "role-org-admin",
			"system_key": "org_admin",
			"title": "Org Admin",
			"description": "Administer org",
			"scopes": ["org"],
			"managed": true,
			"workload_only": false,
			"assignment": {
				"supported_scopes": ["org"],
				"eligible": true,
				"presentation": {
					"grid": {"row": "org", "column": "admin"},
					"summary": "Manage the org.",
					"exclusions": ["Workload protocol operations"]
				},
				"permission_details": {
					"operations": [
						{
							"id": "install.execute",
							"title": "Run install operations",
							"cautions": [{"code": "infrastructure_teardown", "description": "Can tear down infrastructure."}]
						}
					]
				}
			}
		}
	]`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/role-definitions", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, payload)
	}))
	defer server.Close()

	api, err := nuon.New(nuon.WithURL(server.URL))
	require.NoError(t, err)
	svc := New(api, &config.Config{OrgID: "org-acme"})

	capture := func(fn func() error) (string, error) {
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

	t.Run("list filters workload roles and sorts by grid", func(t *testing.T) {
		out, err := capture(func() error { return svc.ListRoles(context.Background(), false, true) })
		require.NoError(t, err)
		var got []*models.AuthzRoleDefinitionView
		require.NoError(t, json.Unmarshal([]byte(out), &got))
		require.Len(t, got, 2)
		require.Equal(t, models.RolesKey("org_admin"), got[0].SystemKey)
		require.Equal(t, models.RolesKey("install_reader"), got[1].SystemKey)
	})

	t.Run("list --all includes workload roles last", func(t *testing.T) {
		out, err := capture(func() error { return svc.ListRoles(context.Background(), true, true) })
		require.NoError(t, err)
		var got []*models.AuthzRoleDefinitionView
		require.NoError(t, json.Unmarshal([]byte(out), &got))
		require.Len(t, got, 3)
		require.Equal(t, models.RolesKey("runner"), got[2].SystemKey)
	})

	t.Run("get by key renders detail with exclusions and cautions", func(t *testing.T) {
		out, err := capture(func() error { return svc.GetRole(context.Background(), "org_admin", false) })
		require.NoError(t, err)
		require.Contains(t, out, "Org Admin")
		require.Contains(t, out, "role-org-admin")
		require.Contains(t, out, "Workload protocol operations")
		require.Contains(t, out, "install.execute")
		require.Contains(t, out, "Can tear down infrastructure.")
	})

	t.Run("get by ID returns JSON view", func(t *testing.T) {
		out, err := capture(func() error { return svc.GetRole(context.Background(), "role-install-reader", true) })
		require.NoError(t, err)
		var got models.AuthzRoleDefinitionView
		require.NoError(t, json.Unmarshal([]byte(out), &got))
		require.Equal(t, "role-install-reader", got.ID)
	})

	t.Run("get unknown role errors", func(t *testing.T) {
		_, err := capture(func() error { return svc.GetRole(context.Background(), "nonexistent", true) })
		require.ErrorContains(t, err, `role "nonexistent" not found`)
	})

	t.Run("resolve role rejects workload key", func(t *testing.T) {
		_, err := ResolveRoleID(context.Background(), api, "runner", "")
		require.ErrorContains(t, err, `unknown role "runner"`)
	})
}
