package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/bins/cli/internal/agentmode"
	"github.com/nuonco/nuon/bins/cli/internal/config"
	"github.com/nuonco/nuon/bins/cli/internal/services/orgs"
	"github.com/nuonco/nuon/bins/cli/internal/services/roles"
	"github.com/nuonco/nuon/bins/cli/internal/services/serviceaccounts"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func bindingTestCommand(t *testing.T, apiURL string) *cobra.Command {
	root, _ := bindingTestCommandWithExit(t, apiURL)
	return root
}

func bindingTestCommandWithExit(t *testing.T, apiURL string) (*cobra.Command, *int) {
	return bindingTestCommandWithConfig(t, apiURL, &config.Config{OrgID: "org-acme"})
}

func bindingTestCommandWithConfig(t *testing.T, apiURL string, cfg *config.Config) (*cobra.Command, *int) {
	t.Helper()
	oldOutput, oldJSON, oldReadOnly, oldAgent := Output, PrintJSON, ReadOnly, agentmode.Enabled()
	t.Cleanup(func() {
		Output, PrintJSON, ReadOnly = oldOutput, oldJSON, oldReadOnly
		agentmode.SetEnabled(oldAgent)
		ui.SetJSONOutput(oldOutput == OutputJSON)
	})
	Output, PrintJSON, ReadOnly = OutputTable, false, false
	agentmode.SetEnabled(false)
	ui.SetJSONOutput(false)
	t.Setenv("NUON_READ_ONLY", "")
	t.Setenv("NUON_OUTPUT", "")
	t.Setenv("NUON_AGENT", "")
	api, err := nuon.New(nuon.WithURL(apiURL), nuon.WithOrgID("org-acme"), nuon.WithAuthToken("token-acme"))
	require.NoError(t, err)
	if cfg == nil {
		cfg = &config.Config{OrgID: "org-acme"}
	}
	if cfg.OrgID == "" {
		cfg.OrgID = "org-acme"
	}
	exitCode := 0
	c := &cli{
		cfg:             cfg,
		orgs:            orgs.New(api, cfg),
		roles:           roles.New(api, cfg),
		serviceAccounts: serviceaccounts.New(api, cfg),
		exitFunc:        func(code int) { exitCode = code },
	}
	root := &cobra.Command{Use: "nuon", SilenceUsage: true, SilenceErrors: true}
	root.AddGroup(&AdditionalGroup)
	root.PersistentFlags().StringVar(&Output, "output", OutputTable, "Output format")
	root.PersistentFlags().BoolVar(&ReadOnly, "read-only", false, "Read-only mode")
	for _, group := range []*cobra.Command{c.orgsCmd(), c.rolesCmd(), c.accessCmd(), c.serviceAccountsCmd()} {
		// Keep the real output, config-flag binding, and safety hooks, but
		// inject the local client rather than performing authentication.
		group.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
			if err := c.resolveOutput(cmd); err != nil {
				return err
			}
			if err := guardReadOnly(cmd); err != nil {
				return err
			}
			c.cfg.BindCobraFlags(cmd)
			return nil
		}
		root.AddCommand(group)
	}
	return root, &exitCode
}

func bindingCommandOutput(t *testing.T, root *cobra.Command, args ...string) (string, error) {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "stdout")
	require.NoError(t, err)
	previous := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = previous; file.Close() }()
	root.SetArgs(args)
	execErr := root.Execute()
	_, err = file.Seek(0, io.SeekStart)
	require.NoError(t, err)
	output, err := io.ReadAll(file)
	require.NoError(t, err)
	return string(output), execErr
}

func TestRoleBindingCommandsHTTPAndOutput(t *testing.T) {
	const assignment = `{"role_id":"role-acme","scope":{"kind":"app","id":"app-acme"}}`
	const definition = `{"id":"role-acme","org_id":"org-acme","system_key":"app-reader","title":"App reader","description":"Read app","permissions":["app.read"],"scopes":["app"],"managed":true,"workload_only":false}`
	const binding = `{"id":"binding-acme","org_id":"org-acme","principal_type":"account","principal_id":"account-acme","role_id":"role-acme","scope_kind":"app","scope_id":"app-acme","source":"explicit","editable":true,"status":"valid","role":` + definition + `}`
	const snapshotEmpty = `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-acme","revision":"rev-1","manage":{"allowed":true},"bindings":[],"protected_bindings":[]}`
	const snapshotWithBinding = `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-acme","revision":"rev-1","manage":{"allowed":true},"bindings":[` + binding + `],"protected_bindings":[]}`
	for name, tc := range map[string]struct {
		args                                    []string
		method, path, body, response, tableText string
		getSnapshot                             string
		status                                  int
	}{
		"catalog":            {args: []string{"roles", "catalog"}, method: "GET", path: "/v1/role-definitions", response: "[" + definition + "]", tableText: "App reader", status: 200},
		"list-members":       {args: []string{"orgs", "list-members"}, method: "GET", path: "/v1/orgs/current/members", response: `[{"id":"account-acme","account_id":"account-acme","email":"alex@example.com","name":"Alex","status":"active","role_bindings":[` + binding + `]}]`, tableText: "account-acme", status: 200},
		"list":               {args: []string{"roles", "bindings", "list", "--account-id", "account-acme"}, method: "GET", path: "/v1/accounts/account-acme/bindings", response: "[" + binding + "]", tableText: "binding-acme", status: 200},
		"access get":         {args: []string{"access", "get", "--account-id", "account-acme"}, method: "GET", path: "/v1/accounts/account-acme/access", response: snapshotWithBinding, tableText: "binding-acme", status: 200},
		"grant":              {args: []string{"roles", "bindings", "grant", "--account-id", "account-acme", "--role-id", "role-acme", "--scope-kind", "app", "--scope-id", "app-acme"}, getSnapshot: snapshotEmpty, method: "PUT", path: "/v1/accounts/account-acme/access", body: `{"catalog_revision":"cat-acme","bindings":[` + assignment + `]}`, response: snapshotWithBinding, tableText: "binding-acme", status: 200},
		"access grant":       {args: []string{"access", "grant", "--account-id", "account-acme", "--role-id", "role-acme", "--scope-kind", "app", "--scope-id", "app-acme"}, getSnapshot: snapshotEmpty, method: "PUT", path: "/v1/accounts/account-acme/access", body: `{"catalog_revision":"cat-acme","bindings":[` + assignment + `]}`, response: snapshotWithBinding, tableText: "binding-acme", status: 200},
		"replace":            {args: []string{"roles", "bindings", "replace", "--account-id", "account-acme", "--binding-id", "binding-acme", "--role-id", "role-acme", "--scope-kind", "app", "--scope-id", "app-acme"}, getSnapshot: snapshotWithBinding, method: "PUT", path: "/v1/accounts/account-acme/access", body: `{"catalog_revision":"cat-acme","bindings":[{"binding_id":"binding-acme"}]}`, response: snapshotWithBinding, tableText: "binding-acme", status: 200},
		"revoke":             {args: []string{"roles", "bindings", "revoke", "--account-id", "account-acme", "--binding-id", "binding-acme"}, getSnapshot: snapshotWithBinding, method: "PUT", path: "/v1/accounts/account-acme/access", body: `{"catalog_revision":"cat-acme","bindings":[]}`, response: snapshotEmpty, tableText: "revoked", status: 200},
		"access set":         {args: []string{"access", "set", "--account-id", "account-acme", "--yes"}, method: "PUT", path: "/v1/accounts/account-acme/access", body: `{"catalog_revision":"cat-acme","bindings":[{"binding_id":"binding-acme","role_id":"role-acme","scope":{"kind":"app","id":"app-acme"}}]}`, response: snapshotWithBinding, tableText: "binding-acme", status: 200},
		"scoped create":      {args: []string{"service-accounts", "create", "--name", "acme automation"}, method: "POST", path: "/v1/service-accounts", body: `{"name":"acme automation","bindings":[` + assignment + `]}`, response: `{"id":"account-acme","name":"acme automation","role_bindings":[` + binding + `]}`, tableText: "app-acme", status: 201},
		"convenience create": {args: []string{"service-accounts", "create", "--name", "acme automation", "--role", "org_admin"}, method: "POST", path: "/v1/service-accounts", body: `{"name":"acme automation","role":"org_admin","bindings":null}`, response: `{"id":"account-acme","name":"acme automation"}`, tableText: "account-acme", status: 201},
	} {
		for _, format := range []string{OutputTable, OutputJSON, OutputAgent} {
			t.Run(name+"/"+format, func(t *testing.T) {
				calls := 0
				mutCalls := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					w.Header().Set("Content-Type", "application/json")
					if tc.getSnapshot != "" && r.Method == http.MethodGet && r.URL.Path == tc.path {
						w.Header().Set("ETag", `"rev-1"`)
						fmt.Fprint(w, tc.getSnapshot)
						return
					}
					mutCalls++
					if r.Method != tc.method || r.URL.Path != tc.path {
						t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					}
					if tc.method == http.MethodPut {
						assert.Equal(t, `"rev-1"`, r.Header.Get("If-Match"))
					}
					body, err := io.ReadAll(r.Body)
					if err != nil {
						t.Error(err)
					}
					if tc.body == "" {
						assert.Empty(t, string(body))
					} else {
						assert.JSONEq(t, tc.body, string(body))
					}
					if r.URL.Path == "/v1/accounts/account-acme/access" {
						w.Header().Set("ETag", `"rev-2"`)
					}
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.response)
				}))
				defer server.Close()
				root := bindingTestCommand(t, server.URL)
				args := append([]string{}, tc.args...)
				if name == "scoped create" {
					path := filepath.Join(t.TempDir(), "bindings.json")
					require.NoError(t, os.WriteFile(path, []byte("["+assignment+"]"), 0600))
					args = append(args, "--bindings-file", path)
				}
				if name == "access set" {
					path := filepath.Join(t.TempDir(), "access.json")
					require.NoError(t, os.WriteFile(path, []byte(`{"org_id":"org-acme","account_id":"account-acme","etag":"\"rev-1\"","catalog_revision":"cat-acme","bindings":[{"binding_id":"binding-acme","role_id":"role-acme","scope":{"kind":"app","id":"app-acme"}}]}`), 0600))
					args = append(args, "--file", path)
				}
				args = append(args, "--output", format)
				output, err := bindingCommandOutput(t, root, args...)
				require.NoError(t, err)
				wantCalls := 1
				if tc.getSnapshot != "" {
					wantCalls = 2
				}
				require.Equal(t, wantCalls, calls, "expected exact total HTTP request count")
				require.Equal(t, 1, mutCalls, "expected exactly one primary request")
				if format == OutputTable {
					require.Contains(t, output, tc.tableText)
					return
				}
				decoder := json.NewDecoder(strings.NewReader(output))
				var data json.RawMessage
				require.NoError(t, decoder.Decode(&data))
				require.Equal(t, io.EOF, decoder.Decode(new(any)), "stdout must contain exactly one JSON value")
				if format == OutputAgent {
					var envelope struct {
						OK    bool            `json:"ok"`
						Data  json.RawMessage `json:"data"`
						Error any             `json:"error"`
					}
					require.NoError(t, json.Unmarshal(data, &envelope))
					require.True(t, envelope.OK)
					require.Nil(t, envelope.Error)
					data = envelope.Data
				}
				switch name {
				case "scoped create":
					var account models.AppAccount
					require.NoError(t, json.Unmarshal(data, &account))
					require.Equal(t, "account-acme", account.ID)
					require.Len(t, account.RoleBindings, 1)
					require.Equal(t, "app-acme", account.RoleBindings[0].ScopeID)
				case "convenience create":
					require.Contains(t, string(data), `"id":"account-acme"`)
				case "revoke":
					require.JSONEq(t, `{"id":"binding-acme","account_id":"account-acme","status":"revoked"}`, string(data))
				case "access get", "access set":
					var af roles.AccessFile
					require.NoError(t, json.Unmarshal(data, &af))
					require.Equal(t, "org-acme", af.OrgID)
					require.Equal(t, "account-acme", af.AccountID)
					require.Equal(t, `"rev-2"`, af.ETag)
					require.Equal(t, "cat-acme", af.CatalogRevision)
					require.Len(t, af.Bindings, 1)
				case "catalog":
					var got, want []*models.AppRoleDefinition
					require.NoError(t, json.Unmarshal(data, &got))
					require.NoError(t, json.Unmarshal([]byte(tc.response), &want))
					require.Equal(t, want, got)
				case "list-members":
					var got, want []*models.AppOrgMember
					require.NoError(t, json.Unmarshal(data, &got))
					require.NoError(t, json.Unmarshal([]byte(tc.response), &want))
					require.Equal(t, want, got)
				case "list":
					var got, want []*models.AppRoleBinding
					require.NoError(t, json.Unmarshal(data, &got))
					require.NoError(t, json.Unmarshal([]byte(tc.response), &want))
					require.Equal(t, want, got)
				default:
					var got, want models.AppRoleBinding
					require.NoError(t, json.Unmarshal(data, &got))
					require.NoError(t, json.Unmarshal([]byte(binding), &want))
					require.Equal(t, want, got)
				}
			})
		}
	}
}

func TestRoleBindingCommandsReadOnly(t *testing.T) {
	for _, env := range []bool{false, true} {
		for _, tc := range []struct {
			args []string
			read bool
		}{
			{[]string{"roles", "list"}, true},
			{[]string{"roles", "get", "app_reader"}, true},
			{[]string{"roles", "catalog"}, true},
			{[]string{"orgs", "list-members"}, true},
			{[]string{"orgs", "list-invites"}, true},
			{[]string{"roles", "bindings", "list", "--account-id", "account-acme"}, true},
			{[]string{"roles", "bindings", "get", "--account-id", "account-acme"}, true},
			{[]string{"access", "get", "--account-id", "account-acme"}, true},
			{[]string{"roles", "bindings", "grant"}, false},
			{[]string{"roles", "bindings", "replace"}, false},
			{[]string{"roles", "bindings", "revoke"}, false},
			{[]string{"roles", "bindings", "set", "--account-id", "account-acme", "--file", "missing.json"}, false},
			{[]string{"access", "grant"}, false},
			{[]string{"access", "replace"}, false},
			{[]string{"access", "revoke"}, false},
			{[]string{"access", "set", "--account-id", "account-acme", "--file", "missing.json"}, false},
			{[]string{"service-accounts", "create", "--name", "acme", "--bindings-file", "missing.json"}, false},
		} {
			t.Run(fmt.Sprintf("env=%t/%s", env, strings.Join(tc.args, " ")), func(t *testing.T) {
				calls := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					w.Header().Set("Content-Type", "application/json")
					switch r.URL.Path {
					case "/v1/role-definitions":
						fmt.Fprint(w, `[{"id":"role-acme","system_key":"app_reader","title":"App Reader","scopes":["app"],"managed":true,"workload_only":false}]`)
					case "/v1/accounts/account-acme/access":
						w.Header().Set("ETag", `"rev-1"`)
						fmt.Fprint(w, `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-1","bindings":[],"protected_bindings":[]}`)
					default:
						fmt.Fprint(w, "[]")
					}
				}))
				defer server.Close()
				root := bindingTestCommand(t, server.URL)
				args := append([]string{}, tc.args...)
				if env {
					t.Setenv("NUON_READ_ONLY", "1")
				} else {
					args = append(args, "--read-only")
				}
				output, err := bindingCommandOutput(t, root, append(args, "--output", "agent")...)
				if tc.read {
					require.NoError(t, err)
					require.Equal(t, 1, calls)
					var envelope struct {
						OK bool `json:"ok"`
					}
					require.NoError(t, json.Unmarshal([]byte(output), &envelope))
					require.True(t, envelope.OK)
				} else {
					require.ErrorContains(t, err, "read-only mode")
					require.Zero(t, calls)
					var envelope struct {
						OK    bool `json:"ok"`
						Error struct {
							Code string `json:"code"`
						} `json:"error"`
					}
					require.NoError(t, json.Unmarshal([]byte(output), &envelope))
					require.False(t, envelope.OK)
					require.Equal(t, "user_error", envelope.Error.Code)
				}
			})
		}
	}
}

func TestRoleBindingCommandsResolveKeyAndScopeShortcuts(t *testing.T) {
	const definition = `{"id":"role-app-editor","org_id":"org-acme","system_key":"app_editor","title":"App Editor","scopes":["org","app"],"managed":true,"workload_only":false}`
	const binding = `{"id":"binding-acme","org_id":"org-acme","principal_type":"account","principal_id":"account-acme","role_id":"role-app-editor","scope_kind":"app","scope_id":"app-acme","source":"explicit","editable":true}`
	const bindingWild = `{"id":"binding-wild","org_id":"org-acme","principal_type":"account","principal_id":"account-acme","role_id":"role-app-editor","scope_kind":"app","scope_id":"*","source":"explicit","editable":true}`

	for name, tc := range map[string]struct {
		args        []string
		getSnapshot string
		wantMethod  string
		wantPath    string
		wantBody    string
		status      int
		response    string
	}{
		"grant with role key and --app-id": {
			args:        []string{"access", "grant", "--account-id", "account-acme", "--role", "app_editor", "--app-id", "app-acme"},
			getSnapshot: `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-1","bindings":[],"protected_bindings":[]}`,
			wantMethod:  "PUT",
			wantPath:    "/v1/accounts/account-acme/access",
			wantBody:    `{"catalog_revision":"cat-1","bindings":[{"role_id":"role-app-editor","scope":{"kind":"app","id":"app-acme"}}]}`,
			status:      200,
			response:    `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-1","bindings":[` + binding + `],"protected_bindings":[]}`,
		},
		"replace with role key and --all-apps": {
			args:        []string{"roles", "bindings", "replace", "--account-id", "account-acme", "--binding-id", "binding-acme", "--role", "app_editor", "--all-apps"},
			getSnapshot: `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-1","bindings":[` + binding + `],"protected_bindings":[]}`,
			wantMethod:  "PUT",
			wantPath:    "/v1/accounts/account-acme/access",
			wantBody:    `{"catalog_revision":"cat-1","bindings":[{"role_id":"role-app-editor","scope":{"kind":"app","id":"*"}}]}`,
			status:      200,
			response:    `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-1","bindings":[` + bindingWild + `],"protected_bindings":[]}`,
		},
		"service-accounts create with role key and --app-id": {
			args:       []string{"service-accounts", "create", "--name", "acme ci", "--role", "app_editor", "--app-id", "app-acme"},
			wantMethod: "POST",
			wantPath:   "/v1/service-accounts",
			wantBody:   `{"name":"acme ci","bindings":[{"role_id":"role-app-editor","scope":{"kind":"app","id":"app-acme"}}]}`,
			status:     201,
			response:   `{"id":"account-acme","name":"acme ci","role_bindings":[` + binding + `]}`,
		},
		"service-accounts create with --role-id and --org": {
			args:       []string{"service-accounts", "create", "--name", "acme org", "--role-id", "role-app-editor", "--org"},
			wantMethod: "POST",
			wantPath:   "/v1/service-accounts",
			wantBody:   `{"name":"acme org","bindings":[{"role_id":"role-app-editor","scope":{"kind":"org","id":"org-acme"}}]}`,
			status:     201,
			response:   `{"id":"account-acme","name":"acme org","role_bindings":[` + binding + `]}`,
		},
		"grant keeps explicit wildcard scope": {
			args:        []string{"roles", "bindings", "grant", "--account-id", "account-acme", "--role", "app_editor", "--scope-kind", "app", "--scope-id", "*"},
			getSnapshot: `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-1","bindings":[],"protected_bindings":[]}`,
			wantMethod:  "PUT",
			wantPath:    "/v1/accounts/account-acme/access",
			wantBody:    `{"catalog_revision":"cat-1","bindings":[{"role_id":"role-app-editor","scope":{"kind":"app","id":"*"}}]}`,
			status:      200,
			response:    `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-1","bindings":[` + bindingWild + `],"protected_bindings":[]}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			var gotBody string
			var mutCalls int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == "GET" && r.URL.Path == "/v1/role-definitions" {
					fmt.Fprint(w, "["+definition+"]")
					return
				}
				if tc.getSnapshot != "" && r.Method == "GET" && r.URL.Path == tc.wantPath {
					w.Header().Set("ETag", `"rev-1"`)
					fmt.Fprint(w, tc.getSnapshot)
					return
				}
				mutCalls++
				require.Equal(t, tc.wantMethod, r.Method)
				require.Equal(t, tc.wantPath, r.URL.Path)
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				gotBody = string(body)
				if tc.wantMethod == "PUT" {
					w.Header().Set("ETag", `"rev-2"`)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.response)
			}))
			defer server.Close()
			root := bindingTestCommand(t, server.URL)
			_, err := bindingCommandOutput(t, root, append(tc.args, "--output", OutputJSON)...)
			require.NoError(t, err)
			require.Equal(t, 1, mutCalls)
			require.JSONEq(t, tc.wantBody, gotBody)
		})
	}
}

func TestRoleBindingRequiredFlags(t *testing.T) {
	c := &cli{}
	for _, name := range []string{"list", "grant", "replace", "revoke"} {
		cmd := commandByName(c.roleBindingsCmd(), name)
		require.NotNil(t, cmd)
		require.Equal(t, []string{OutputTable, OutputJSON, OutputAgent}, supportedOutputs(cmd))
		required := []string{"account-id"}
		if name == "replace" || name == "revoke" {
			required = append(required, "binding-id")
		}
		for _, flag := range required {
			require.Equal(t, []string{"true"}, cmd.Flags().Lookup(flag).Annotations[cobra.BashCompOneRequiredFlag], "%s --%s", name, flag)
		}
	}
	for name, args := range map[string][]string{
		"grant missing role":  {"--account-id", "acct-acme", "--app-id", "app-acme"},
		"grant both roles":    {"--account-id", "acct-acme", "--role", "app_editor", "--role-id", "role-1", "--app-id", "app-acme"},
		"grant missing scope": {"--account-id", "acct-acme", "--role", "app_editor"},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := commandByName(c.roleBindingsCmd(), "grant")
			require.NoError(t, cmd.ParseFlags(args))
			require.Error(t, cmd.ValidateFlagGroups())
		})
	}
	for name, args := range map[string][]string{
		"neither":          {"--name", "acme"},
		"role and file":    {"--name", "acme", "--role", "org-admin", "--bindings-file", "bindings.json"},
		"role and role-id": {"--name", "acme", "--role", "app_editor", "--role-id", "role-1"},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := commandByName(c.serviceAccountsCmd(), "create")
			require.NoError(t, cmd.ParseFlags(args))
			require.Error(t, cmd.ValidateFlagGroups())
		})
	}
}

func TestScopeFlagsRejectEmptyAndWildcardShortcutsWithoutMutation(t *testing.T) {
	bindingsPath := filepath.Join(t.TempDir(), "bindings.json")
	require.NoError(t, os.WriteFile(bindingsPath, []byte(`[{"role_id":"role-1","scope":{"kind":"app","id":"app-1"}}]`), 0600))

	for name, tc := range map[string]struct {
		args    []string
		wantErr string
	}{
		"invite empty app-id without role":        {[]string{"orgs", "invite", "--email", "dev@example.com", "--app-id="}, "--app-id cannot be empty"},
		"invite empty install-id with org preset": {[]string{"orgs", "invite", "--email", "dev@example.com", "--role", "org_admin", "--install-id="}, "--install-id cannot be empty"},
		"sa create empty app-id with org preset":  {[]string{"service-accounts", "create", "--name", "acme", "--role", "org_admin", "--app-id="}, "--app-id cannot be empty"},
		"sa create empty install-id":              {[]string{"service-accounts", "create", "--name", "acme", "--role", "org_admin", "--install-id="}, "--install-id cannot be empty"},
		"sa create bindings-file + empty app-id":  {[]string{"service-accounts", "create", "--name", "acme", "--bindings-file", bindingsPath, "--app-id="}, "cannot be combined"},
		"grant wildcard app-id":                   {[]string{"roles", "bindings", "grant", "--account-id", "acct-acme", "--role", "app_editor", "--app-id=*"}, "use --all-apps"},
		"grant wildcard install-id":               {[]string{"roles", "bindings", "grant", "--account-id", "acct-acme", "--role", "install_editor", "--install-id=*"}, "use --all-installs"},
		"invite wildcard app-id":                  {[]string{"orgs", "invite", "--email", "dev@example.com", "--role", "app_editor", "--app-id=*"}, "use --all-apps"},
		"sa create wildcard install-id":           {[]string{"service-accounts", "create", "--name", "acme", "--role", "install_editor", "--install-id=*"}, "use --all-installs"},
		"sa create org_reader without scope":      {[]string{"service-accounts", "create", "--name", "acme", "--role", "org_reader"}, "org_reader needs a scope"},
		"sa create app_editor without scope":      {[]string{"service-accounts", "create", "--name", "acme", "--role", "app_editor"}, "app_editor needs a scope"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(http.StatusInternalServerError)
			}))
			defer server.Close()

			root, exitCode := bindingTestCommandWithExit(t, server.URL)
			output, err := bindingCommandOutput(t, root, append(tc.args, "--output", OutputAgent)...)
			require.NoError(t, err)
			require.Equal(t, 1, *exitCode)
			require.Zero(t, calls, "invalid scope flag must not send any API request")
			decoder := json.NewDecoder(strings.NewReader(output))
			var envelope struct {
				OK    bool `json:"ok"`
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			require.NoError(t, decoder.Decode(&envelope))
			require.Equal(t, io.EOF, decoder.Decode(new(any)), "stdout must contain exactly one JSON envelope")
			require.False(t, envelope.OK)
			require.Equal(t, "user_error", envelope.Error.Code)
			require.Contains(t, envelope.Error.Message, tc.wantErr)
		})
	}
}

func TestExplicitAccessFlagsIgnoreAmbientConfigAndEnv(t *testing.T) {
	newAmbientConfig := func(t *testing.T, yamlBody string) *config.Config {
		t.Helper()
		cfgPath := filepath.Join(t.TempDir(), "nuon.yml")
		require.NoError(t, os.WriteFile(cfgPath, []byte(yamlBody), 0o600))
		cfg, err := config.NewConfig(cfgPath)
		require.NoError(t, err)
		cfg.Interactive = false
		return cfg
	}

	t.Run("NUON_YES and config yes never bypass access set confirmation", func(t *testing.T) {
		t.Setenv("NUON_YES", "true")
		cfg := newAmbientConfig(t, "org_id: org-acme\nyes: true\n")
		accessPath := filepath.Join(t.TempDir(), "access.json")
		require.NoError(t, os.WriteFile(accessPath, []byte(`{"org_id":"org-acme","account_id":"account-acme","etag":"\"rev-1\"","catalog_revision":"cat-1","bindings":[]}`), 0o600))

		for _, args := range [][]string{
			{"access", "set", "--account-id", "account-acme", "--file", accessPath, "--output", OutputAgent},
			{"roles", "bindings", "set", "--account-id", "account-acme", "--file", accessPath, "--output", OutputAgent},
		} {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(http.StatusInternalServerError)
			}))
			defer server.Close()

			root, exitCode := bindingTestCommandWithConfig(t, server.URL, cfg)
			out, err := bindingCommandOutput(t, root, args...)
			require.NoError(t, err)
			require.Equal(t, 1, *exitCode)
			require.Zero(t, calls, "ambient yes must never issue PUT")
			require.Contains(t, out, "requires --yes")
		}
	})

	t.Run("selected app or install never supplies an omitted scope", func(t *testing.T) {
		t.Setenv("NUON_APP_ID", "app-env")
		cfg := newAmbientConfig(t, "org_id: org-acme\napp_id: app-selected\n")

		for _, args := range [][]string{
			{"access", "grant", "--account-id", "account-acme", "--role", "app_editor"},
			{"roles", "bindings", "grant", "--account-id", "account-acme", "--role", "app_editor"},
		} {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(http.StatusInternalServerError)
			}))
			defer server.Close()

			root, _ := bindingTestCommandWithConfig(t, server.URL, cfg)
			_, err := bindingCommandOutput(t, root, args...)
			require.Error(t, err)
			require.Zero(t, calls, "omitted scope must fail rather than binding selected app")
		}
	})

	t.Run("ambient account-id, binding-id, file, and bindings-file never satisfy explicit flags", func(t *testing.T) {
		accessPath := filepath.Join(t.TempDir(), "access.json")
		require.NoError(t, os.WriteFile(accessPath, []byte(`{"org_id":"org-acme","account_id":"account-env","etag":"\"rev-1\"","catalog_revision":"cat-1","bindings":[]}`), 0o600))
		bindingsPath := filepath.Join(t.TempDir(), "bindings.json")
		require.NoError(t, os.WriteFile(bindingsPath, []byte(`[{"role_id":"role-1","scope":{"kind":"app","id":"app-1"}}]`), 0o600))

		t.Setenv("NUON_ACCOUNT_ID", "account-env")
		t.Setenv("NUON_BINDING_ID", "binding-env")
		t.Setenv("NUON_FILE", accessPath)
		t.Setenv("NUON_BINDINGS_FILE", bindingsPath)
		cfg := newAmbientConfig(t, fmt.Sprintf("org_id: org-acme\naccount_id: account-cfg\nbinding_id: binding-cfg\nfile: %s\nbindings_file: %s\n", accessPath, bindingsPath))

		for name, args := range map[string][]string{
			"access get missing account-id":            {"access", "get"},
			"roles bindings list missing account-id":   {"roles", "bindings", "list"},
			"access grant missing account-id":          {"access", "grant", "--role-id", "role-1", "--app-id", "app-1"},
			"access replace missing binding-id":        {"access", "replace", "--account-id", "account-explicit", "--role-id", "role-1", "--app-id", "app-1"},
			"access revoke missing binding-id":         {"access", "revoke", "--account-id", "account-explicit"},
			"roles bindings revoke missing account-id": {"roles", "bindings", "revoke", "--binding-id", "bind-1"},
			"access set missing account-id":            {"access", "set", "--file", accessPath, "--yes"},
			"access set missing file":                  {"access", "set", "--account-id", "account-explicit", "--yes"},
			"roles bindings set missing file":          {"roles", "bindings", "set", "--account-id", "account-explicit", "--yes"},
			"sa create missing role/bindings-file":     {"service-accounts", "create", "--name", "acme"},
		} {
			t.Run(name, func(t *testing.T) {
				calls := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					w.WriteHeader(http.StatusInternalServerError)
				}))
				defer server.Close()

				root, _ := bindingTestCommandWithConfig(t, server.URL, cfg)
				_, err := bindingCommandOutput(t, root, args...)
				require.Error(t, err)
				require.Zero(t, calls, "ambient target or file config must never satisfy explicit flags")
			})
		}
	})

	t.Run("selected app and install do not interfere with explicit scopes or org presets", func(t *testing.T) {
		t.Setenv("NUON_APP_ID", "app-env")
		t.Setenv("NUON_INSTALL_ID", "inst-env")
		cfg := newAmbientConfig(t, "org_id: org-acme\napp_id: app-selected\ninstall_id: inst-selected\n")

		const defs = `[
			{"id":"role-install-reader","org_id":"org-acme","system_key":"install_reader","title":"Install Reader","scopes":["org","app","install"],"managed":true,"workload_only":false},
			{"id":"role-app-editor","org_id":"org-acme","system_key":"app_editor","title":"App Editor","scopes":["org","app"],"managed":true,"workload_only":false},
			{"id":"role-org-admin","org_id":"org-acme","system_key":"org_admin","title":"Org Admin","scopes":["org"],"managed":true,"workload_only":false}
		]`
		const existingBinding = `{"id":"bind-1","org_id":"org-acme","principal_id":"account-acme","role_id":"role-app-editor","scope_kind":"app","scope_id":"app-other","source":"customer","status":"valid","editable":true}`

		for name, tc := range map[string]struct {
			args       []string
			wantMethod string
			wantPath   string
			wantBody   string
			status     int
			response   string
		}{
			"access grant --install-id": {
				args:       []string{"access", "grant", "--account-id", "account-acme", "--role", "install_reader", "--install-id", "inst-explicit"},
				wantMethod: http.MethodPut,
				wantPath:   "/v1/accounts/account-acme/access",
				wantBody:   `{"catalog_revision":"cat-1","bindings":[{"binding_id":"bind-1"},{"role_id":"role-install-reader","scope":{"kind":"install","id":"inst-explicit"}}]}`,
				status:     http.StatusOK,
				response:   `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-1","bindings":[` + existingBinding + `,{"id":"bind-2","role_id":"role-install-reader","scope_kind":"install","scope_id":"inst-explicit","status":"valid","editable":true}],"protected_bindings":[]}`,
			},
			"roles bindings replace --install-id": {
				args:       []string{"roles", "bindings", "replace", "--account-id", "account-acme", "--binding-id", "bind-1", "--role", "install_reader", "--install-id", "inst-explicit"},
				wantMethod: http.MethodPut,
				wantPath:   "/v1/accounts/account-acme/access",
				wantBody:   `{"catalog_revision":"cat-1","bindings":[{"role_id":"role-install-reader","scope":{"kind":"install","id":"inst-explicit"}}]}`,
				status:     http.StatusOK,
				response:   `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-1","bindings":[{"id":"bind-2","role_id":"role-install-reader","scope_kind":"install","scope_id":"inst-explicit","status":"valid","editable":true}],"protected_bindings":[]}`,
			},
			"access grant --org": {
				args:       []string{"access", "grant", "--account-id", "account-acme", "--role", "org_admin", "--org"},
				wantMethod: http.MethodPut,
				wantPath:   "/v1/accounts/account-acme/access",
				wantBody:   `{"catalog_revision":"cat-1","bindings":[{"binding_id":"bind-1"},{"role_id":"role-org-admin","scope":{"kind":"org","id":"org-acme"}}]}`,
				status:     http.StatusOK,
				response:   `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-1","bindings":[` + existingBinding + `,{"id":"bind-2","role_id":"role-org-admin","scope_kind":"org","scope_id":"org-acme","status":"valid","editable":true}],"protected_bindings":[]}`,
			},
			"access grant --all-apps": {
				args:       []string{"access", "grant", "--account-id", "account-acme", "--role", "app_editor", "--all-apps"},
				wantMethod: http.MethodPut,
				wantPath:   "/v1/accounts/account-acme/access",
				wantBody:   `{"catalog_revision":"cat-1","bindings":[{"binding_id":"bind-1"},{"role_id":"role-app-editor","scope":{"kind":"app","id":"*"}}]}`,
				status:     http.StatusOK,
				response:   `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-1","bindings":[` + existingBinding + `,{"id":"bind-2","role_id":"role-app-editor","scope_kind":"app","scope_id":"*","status":"valid","editable":true}],"protected_bindings":[]}`,
			},
			"orgs invite keeps org preset when scope omitted": {
				args:       []string{"orgs", "invite", "--email", "dev@example.com"},
				wantMethod: http.MethodPost,
				wantPath:   "/v1/orgs/current/invites",
				wantBody:   `{"email":"dev@example.com"}`,
				status:     http.StatusCreated,
				response:   `{"id":"inv-1","email":"dev@example.com","role_type":"org_admin"}`,
			},
			"service-accounts create keeps org preset when scope omitted": {
				args:       []string{"service-accounts", "create", "--name", "acme ci", "--role", "org_admin"},
				wantMethod: http.MethodPost,
				wantPath:   "/v1/service-accounts",
				wantBody:   `{"name":"acme ci","role":"org_admin","bindings":null}`,
				status:     http.StatusCreated,
				response:   `{"id":"account-acme","name":"acme ci"}`,
			},
		} {
			t.Run(name, func(t *testing.T) {
				var gotBody string
				mutCalls := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					if r.Method == http.MethodGet && r.URL.Path == "/v1/role-definitions" {
						fmt.Fprint(w, defs)
						return
					}
					if r.Method == http.MethodGet && r.URL.Path == "/v1/accounts/account-acme/access" {
						w.Header().Set("ETag", `"rev-1"`)
						fmt.Fprint(w, `{"org_id":"org-acme","account_id":"account-acme","catalog_revision":"cat-1","bindings":[`+existingBinding+`],"protected_bindings":[]}`)
						return
					}
					mutCalls++
					require.Equal(t, tc.wantMethod, r.Method)
					require.Equal(t, tc.wantPath, r.URL.Path)
					body, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					gotBody = string(body)
					if tc.wantMethod == http.MethodPut {
						w.Header().Set("ETag", `"rev-2"`)
					}
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.response)
				}))
				defer server.Close()

				root, exitCode := bindingTestCommandWithConfig(t, server.URL, cfg)
				_, err := bindingCommandOutput(t, root, append(tc.args, "--output", OutputJSON)...)
				require.NoError(t, err)
				require.Equal(t, 0, *exitCode)
				require.Equal(t, 1, mutCalls)
				require.JSONEq(t, tc.wantBody, gotBody)
			})
		}
	})
}

func TestUpdateUserRoleAccountIDAndDeprecatedAlias(t *testing.T) {
	for name, tc := range map[string]struct {
		args      []string
		wantCalls int
	}{
		"account-id":            {args: []string{"--account-id", "acct-acme", "--role", "org_read_only"}, wantCalls: 1},
		"deprecated user-id":    {args: []string{"--user-id", "acct-acme", "--role", "org_read_only"}, wantCalls: 1},
		"both flags":            {args: []string{"--account-id", "acct-acme", "--user-id", "acct-other", "--role", "org_read_only"}},
		"neither flag":          {args: []string{"--role", "org_read_only"}},
		"positional account id": {args: []string{"acct-acme", "--role", "org_read_only"}},
	} {
		t.Run(name, func(t *testing.T) {
			var gotPath string
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				gotPath = r.URL.Path
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"id":"acct-acme","email":"alex@example.com"}`)
			}))
			defer server.Close()

			root := bindingTestCommand(t, server.URL)
			_, err := bindingCommandOutput(t, root, append([]string{"orgs", "update-user-role"}, tc.args...)...)
			require.Equal(t, tc.wantCalls, calls)
			if tc.wantCalls == 0 {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "/v1/orgs/current/accounts/acct-acme/role", gotPath)
		})
	}

	t.Run("ambient target and role values never satisfy explicit flags", func(t *testing.T) {
		// Each case sets one ambient key so the --account-id/--user-id
		// mutual-exclusion check cannot mask a missing explicit-only marking.
		for name, tc := range map[string]struct {
			ambient string
			args    []string
		}{
			"account_id supplies update-user-role target": {"account_id", []string{"orgs", "update-user-role", "--role", "org_read_only"}},
			"user_id supplies update-user-role target":    {"user_id", []string{"orgs", "update-user-role", "--role", "org_read_only"}},
			"role supplies update-user-role preset":       {"role", []string{"orgs", "update-user-role", "--account-id", "acct-acme"}},
			"id supplies service-account target":          {"id", []string{"service-accounts", "update-role", "--role", "org_read_only"}},
			"role supplies service-account preset":        {"role", []string{"service-accounts", "update-role", "--id", "acct-acme"}},
		} {
			t.Run(name, func(t *testing.T) {
				value := "acct-ambient"
				if tc.ambient == "role" {
					value = "org_admin"
				}
				t.Setenv("NUON_"+strings.ToUpper(tc.ambient), value)
				cfgPath := filepath.Join(t.TempDir(), "nuon.yml")
				require.NoError(t, os.WriteFile(cfgPath, []byte(fmt.Sprintf("org_id: org-acme\n%s: %s\n", tc.ambient, value)), 0o600))
				cfg, err := config.NewConfig(cfgPath)
				require.NoError(t, err)
				args := tc.args
				calls := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					w.WriteHeader(http.StatusInternalServerError)
				}))
				defer server.Close()

				root, _ := bindingTestCommandWithConfig(t, server.URL, cfg)
				_, err = bindingCommandOutput(t, root, args...)
				require.Error(t, err)
				require.Zero(t, calls)
			})
		}
	})
}

func TestAccessCommandsRejectPositionalArgs(t *testing.T) {
	accessPath := filepath.Join(t.TempDir(), "access.json")
	require.NoError(t, os.WriteFile(accessPath, []byte(`{"org_id":"org-acme","account_id":"account-acme","etag":"\"rev-1\"","catalog_revision":"cat-1","bindings":[]}`), 0o600))

	for name, args := range map[string][]string{
		"access get":             {"access", "get", "--account-id", "account-acme", "extra"},
		"access grant":           {"access", "grant", "--account-id", "account-acme", "--role-id", "role-1", "--app-id", "app-1", "extra"},
		"access replace":         {"access", "replace", "--account-id", "account-acme", "--binding-id", "bind-1", "--role-id", "role-1", "--app-id", "app-1", "extra"},
		"access revoke":          {"access", "revoke", "--account-id", "account-acme", "--binding-id", "bind-1", "extra"},
		"access set":             {"access", "set", "--account-id", "account-acme", "--file", accessPath, "--yes", "extra"},
		"roles bindings list":    {"roles", "bindings", "list", "--account-id", "account-acme", "extra"},
		"roles bindings get":     {"roles", "bindings", "get", "--account-id", "account-acme", "extra"},
		"roles bindings grant":   {"roles", "bindings", "grant", "--account-id", "account-acme", "--role-id", "role-1", "--app-id", "app-1", "extra"},
		"roles bindings replace": {"roles", "bindings", "replace", "--account-id", "account-acme", "--binding-id", "bind-1", "--role-id", "role-1", "--app-id", "app-1", "extra"},
		"roles bindings revoke":  {"roles", "bindings", "revoke", "--account-id", "account-acme", "--binding-id", "bind-1", "extra"},
		"roles bindings set":     {"roles", "bindings", "set", "--account-id", "account-acme", "--file", accessPath, "--yes", "extra"},
		"roles list":             {"roles", "list", "extra"},
		"roles catalog":          {"roles", "catalog", "extra"},
		"orgs list-members":      {"orgs", "list-members", "extra"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(http.StatusInternalServerError)
			}))
			defer server.Close()

			root := bindingTestCommand(t, server.URL)
			_, err := bindingCommandOutput(t, root, args...)
			require.Error(t, err)
			require.Zero(t, calls, "positional args must be rejected before issuing HTTP requests")
		})
	}
}

func TestOrgsInviteRejectsAmbientRoleAndEmptyRoleFlags(t *testing.T) {
	for name, tc := range map[string]struct {
		envRole   string
		envRoleID string
		cfgExtra  string
		args      []string
		wantCalls int
		wantBody  string
		wantErr   string
	}{
		"ambient NUON_ROLE refuses silent org_admin default": {
			envRole: "org_read_only",
			args:    []string{"orgs", "invite", "--email", "dev@example.com", "--output", "json"},
			wantErr: "ignores ambient role configuration",
		},
		"ambient config role refuses silent org_admin default": {
			cfgExtra: "role: org_read_only\n",
			args:     []string{"orgs", "invite", "--email", "dev@example.com", "--output", "json"},
			wantErr:  "ignores ambient role configuration",
		},
		"ambient NUON_ROLE_ID refuses silent org_admin default": {
			envRoleID: "role-custom",
			args:      []string{"orgs", "invite", "--email", "dev@example.com", "--output", "json"},
			wantErr:   "ignores ambient role configuration",
		},
		"explicit role overrides ambient NUON_ROLE": {
			envRole:   "org_admin",
			args:      []string{"orgs", "invite", "--email", "dev@example.com", "--role", "org_read_only"},
			wantCalls: 1,
			wantBody:  `{"email":"dev@example.com","role_type":"org_read_only"}`,
		},
		"explicitly empty --role rejected": {
			args:    []string{"orgs", "invite", "--email", "dev@example.com", "--role", "", "--output", "json"},
			wantErr: "--role cannot be empty",
		},
		"whitespace --role rejected": {
			args:    []string{"orgs", "invite", "--email", "dev@example.com", "--role", "   ", "--output", "json"},
			wantErr: "--role cannot be empty",
		},
		"explicitly empty --role-id rejected": {
			args:    []string{"orgs", "invite", "--email", "dev@example.com", "--role-id", "", "--output", "json"},
			wantErr: "--role-id cannot be empty",
		},
		"clean invocation keeps server default": {
			args:      []string{"orgs", "invite", "--email", "dev@example.com"},
			wantCalls: 1,
			wantBody:  `{"email":"dev@example.com"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("NUON_ROLE", tc.envRole)
			t.Setenv("NUON_ROLE_ID", tc.envRoleID)
			cfgPath := filepath.Join(t.TempDir(), "nuon.yml")
			require.NoError(t, os.WriteFile(cfgPath, []byte("org_id: org-acme\n"+tc.cfgExtra), 0o600))
			cfg, err := config.NewConfig(cfgPath)
			require.NoError(t, err)

			calls := 0
			var gotBody string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				body, readErr := io.ReadAll(r.Body)
				require.NoError(t, readErr)
				gotBody = string(body)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				fmt.Fprint(w, `{"id":"inv-acme","email":"dev@example.com","status":"pending","role_type":"org_admin"}`)
			}))
			defer server.Close()

			root, exitCode := bindingTestCommandWithConfig(t, server.URL, cfg)
			out, err := bindingCommandOutput(t, root, tc.args...)
			require.Equal(t, tc.wantCalls, calls)
			if tc.wantCalls == 0 {
				require.NoError(t, err)
				require.Equal(t, 1, *exitCode)
				require.Contains(t, out, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Zero(t, *exitCode)
			require.JSONEq(t, tc.wantBody, gotBody)
		})
	}
}
