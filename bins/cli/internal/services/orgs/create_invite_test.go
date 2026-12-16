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
	"github.com/nuonco/nuon/sdks/nuon-go"
)

func TestCreateInviteResolvesRole(t *testing.T) {
	for name, tc := range map[string]struct {
		role, roleID, scopeKind, scopeID string
		want                             string
		oldServer                        bool
	}{
		"legacy preset":               {role: "org_read_only", want: `{"email":"dev@example.com","role_type":"org_read_only"}`},
		"standard key":                {role: "app_editor", scopeKind: "app", scopeID: "app-acme", want: `{"email":"dev@example.com","bindings":[{"role_id":"role-app-editor","scope":{"kind":"app","id":"app-acme"}}]}`},
		"org scope defaults to org":   {role: "org_editor", scopeKind: "org", want: `{"email":"dev@example.com","bindings":[{"role_id":"role-org-editor","scope":{"kind":"org","id":"org-acme"}}]}`},
		"role id":                     {roleID: "role-custom", scopeKind: "install", scopeID: "*", want: `{"email":"dev@example.com","bindings":[{"role_id":"role-custom","scope":{"kind":"install","id":"*"}}]}`},
		"unknown key":                 {role: "app_owner", scopeKind: "app", scopeID: "app-acme"},
		"workload key":                {role: "runner", scopeKind: "runner", scopeID: "runner-acme"},
		"standard key without scope":  {role: "app_editor"},
		"legacy key with scope":       {role: "org_admin", scopeKind: "org", want: `{"email":"dev@example.com","bindings":[{"role_id":"role-org-admin","scope":{"kind":"org","id":"org-acme"}}]}`},
		"legacy-only key with scope":  {role: "org_read_only", scopeKind: "org"},
		"role key against old server": {role: "app_editor", scopeKind: "app", scopeID: "app-acme", oldServer: true},
		"role ID against old server":  {roleID: "role-app-editor", scopeKind: "app", scopeID: "*", oldServer: true},
		"legacy against old server":   {role: "org_read_only", oldServer: true, want: `{"email":"dev@example.com","role_type":"org_read_only"}`},
		"default against old server":  {oldServer: true, want: `{"email":"dev@example.com"}`},
	} {
		t.Run(name, func(t *testing.T) {
			var sent, sentPath string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/v1/role-definitions":
					fmt.Fprint(w, `[{"id":"role-org-admin","system_key":"org_admin"},{"id":"role-app-editor","system_key":"app_editor"},{"id":"role-org-editor","system_key":"org_editor"},{"id":"role-runner","system_key":"runner","workload_only":true}]`)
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
			err = svc.CreateInvite(context.Background(), "dev@example.com", tc.role, tc.roleID, tc.scopeKind, tc.scopeID, true)
			if tc.want == "" {
				require.Error(t, err)
				require.Empty(t, sent)
				return
			}
			require.NoError(t, err)
			require.JSONEq(t, tc.want, sent)
			path := "/v1/orgs/current/invites"
			if tc.scopeKind != "" || tc.scopeID != "" {
				path += "/scoped"
			}
			require.Equal(t, path, sentPath)
		})
	}
}
