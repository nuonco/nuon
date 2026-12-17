package orgs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/bins/cli/internal/config"
	"github.com/nuonco/nuon/bins/cli/internal/services/roles"
	"github.com/nuonco/nuon/sdks/nuon-go"
)

func TestCreateInviteResolvesRole(t *testing.T) {
	for name, tc := range map[string]struct {
		role, roleID string
		scope        roles.ScopeInput
		want         string
		oldServer    bool
	}{
		"legacy preset":               {role: "org_read_only", want: `{"email":"dev@example.com","role_type":"org_read_only"}`},
		"standard key":                {role: "app_editor", scope: roles.ScopeInput{ScopeKind: "app", ScopeID: "app-acme"}, want: `{"email":"dev@example.com","bindings":[{"role_id":"role-app-editor","scope":{"kind":"app","id":"app-acme"}}]}`},
		"app-id shortcut":             {role: "app_editor", scope: roles.ScopeInput{AppID: "app-acme"}, want: `{"email":"dev@example.com","bindings":[{"role_id":"role-app-editor","scope":{"kind":"app","id":"app-acme"}}]}`},
		"install-id shortcut":         {role: "install_editor", scope: roles.ScopeInput{InstallID: "inst-acme"}, want: `{"email":"dev@example.com","bindings":[{"role_id":"role-install-editor","scope":{"kind":"install","id":"inst-acme"}}]}`},
		"org shortcut":                {role: "org_editor", scope: roles.ScopeInput{Org: true}, want: `{"email":"dev@example.com","bindings":[{"role_id":"role-org-editor","scope":{"kind":"org","id":"org-acme"}}]}`},
		"all-apps shortcut":           {role: "app_editor", scope: roles.ScopeInput{AllApps: true}, want: `{"email":"dev@example.com","bindings":[{"role_id":"role-app-editor","scope":{"kind":"app","id":"*"}}]}`},
		"all-installs shortcut":       {role: "install_editor", scope: roles.ScopeInput{AllInstalls: true}, want: `{"email":"dev@example.com","bindings":[{"role_id":"role-install-editor","scope":{"kind":"install","id":"*"}}]}`},
		"explicitly empty app-id":     {scope: roles.ScopeInput{AppIDSet: true}},
		"wildcard app-id shortcut":    {role: "app_editor", scope: roles.ScopeInput{AppID: "*", AppIDSet: true}},
		"conflicting scopes":          {role: "app_editor", scope: roles.ScopeInput{Org: true, AppID: "app-acme"}},
		"org scope defaults to org":   {role: "org_editor", scope: roles.ScopeInput{ScopeKind: "org"}, want: `{"email":"dev@example.com","bindings":[{"role_id":"role-org-editor","scope":{"kind":"org","id":"org-acme"}}]}`},
		"role id":                     {roleID: "role-custom", scope: roles.ScopeInput{ScopeKind: "install", ScopeID: "*"}, want: `{"email":"dev@example.com","bindings":[{"role_id":"role-custom","scope":{"kind":"install","id":"*"}}]}`},
		"unknown key":                 {role: "app_owner", scope: roles.ScopeInput{ScopeKind: "app", ScopeID: "app-acme"}},
		"workload key":                {role: "runner", scope: roles.ScopeInput{ScopeKind: "runner", ScopeID: "runner-acme"}},
		"standard key without scope":  {role: "app_editor"},
		"legacy key with scope":       {role: "org_admin", scope: roles.ScopeInput{ScopeKind: "org"}, want: `{"email":"dev@example.com","bindings":[{"role_id":"role-org-admin","scope":{"kind":"org","id":"org-acme"}}]}`},
		"legacy-only key with scope":  {role: "org_read_only", scope: roles.ScopeInput{ScopeKind: "org"}},
		"role key against old server": {role: "app_editor", scope: roles.ScopeInput{ScopeKind: "app", ScopeID: "app-acme"}, oldServer: true},
		"role ID against old server":  {roleID: "role-app-editor", scope: roles.ScopeInput{ScopeKind: "app", ScopeID: "*"}, oldServer: true},
		"legacy against old server":   {role: "org_read_only", oldServer: true, want: `{"email":"dev@example.com","role_type":"org_read_only"}`},
		"default against old server":  {oldServer: true, want: `{"email":"dev@example.com"}`},
	} {
		t.Run(name, func(t *testing.T) {
			var sent, sentPath string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/v1/role-definitions":
					fmt.Fprint(w, `[{"id":"role-org-admin","system_key":"org_admin"},{"id":"role-app-editor","system_key":"app_editor"},{"id":"role-install-editor","system_key":"install_editor"},{"id":"role-org-editor","system_key":"org_editor"},{"id":"role-runner","system_key":"runner","workload_only":true}]`)
				case "/v1/orgs/current/invites", "/v1/orgs/current/invites/scoped":
					if tc.oldServer && r.URL.Path == "/v1/orgs/current/invites/scoped" {
						w.WriteHeader(http.StatusNotFound)
						fmt.Fprint(w, `{"error":"not found"}`)
						return
					}
					sentPath = r.URL.Path
					var body json.RawMessage
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					sent = string(body)
					w.WriteHeader(http.StatusCreated)
					fmt.Fprint(w, `{"id":"inv-acme","email":"dev@example.com","status":"pending"}`)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			api, err := nuon.New(nuon.WithURL(server.URL))
			require.NoError(t, err)
			svc := New(api, &config.Config{OrgID: "org-acme"})
			err = svc.CreateInvite(context.Background(), "dev@example.com", tc.role, tc.roleID, tc.scope, true)
			if tc.want == "" {
				require.Error(t, err)
				require.Empty(t, sent)
				return
			}
			require.NoError(t, err)
			require.JSONEq(t, tc.want, sent)
			path := "/v1/orgs/current/invites"
			if tc.scope.Any() {
				path += "/scoped"
			}
			require.Equal(t, path, sentPath)
		})
	}
}
