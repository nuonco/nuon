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
	cfg := &config.Config{OrgID: "org-acme"}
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
	for _, group := range []*cobra.Command{c.orgsCmd(), c.rolesCmd(), c.serviceAccountsCmd()} {
		// Keep the real output and safety hooks, but inject the local client
		// rather than loading user configuration or performing authentication.
		group.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
			if err := c.resolveOutput(cmd); err != nil {
				return err
			}
			return guardReadOnly(cmd)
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
	const binding = `{"id":"binding-acme","org_id":"org-acme","principal_type":"account","principal_id":"account-acme","role_id":"role-acme","scope_kind":"app","scope_id":"app-acme","source":"explicit","role":` + definition + `}`
	for name, tc := range map[string]struct {
		args                                    []string
		method, path, body, response, tableText string
		status                                  int
	}{
		"catalog":            {[]string{"roles", "catalog"}, "GET", "/v1/role-definitions", "", "[" + definition + "]", "App reader", 200},
		"list":               {[]string{"roles", "bindings", "list", "--account-id", "account-acme"}, "GET", "/v1/accounts/account-acme/bindings", "", "[" + binding + "]", "binding-acme", 200},
		"grant":              {[]string{"roles", "bindings", "grant", "--account-id", "account-acme", "--role-id", "role-acme", "--scope-kind", "app", "--scope-id", "app-acme"}, "POST", "/v1/accounts/account-acme/bindings", assignment, binding, "binding-acme", 201},
		"replace":            {[]string{"roles", "bindings", "replace", "--account-id", "account-acme", "--binding-id", "binding-acme", "--role-id", "role-acme", "--scope-kind", "app", "--scope-id", "app-acme"}, "PATCH", "/v1/accounts/account-acme/bindings/binding-acme", assignment, binding, "binding-acme", 200},
		"revoke":             {[]string{"roles", "bindings", "revoke", "--account-id", "account-acme", "--binding-id", "binding-acme"}, "DELETE", "/v1/accounts/account-acme/bindings/binding-acme", "", "", "revoked", 204},
		"scoped create":      {[]string{"service-accounts", "create", "--name", "acme automation"}, "POST", "/v1/service-accounts", `{"name":"acme automation","bindings":[` + assignment + `]}`, `{"id":"account-acme","name":"acme automation","role_bindings":[` + binding + `]}`, "app-acme", 201},
		"convenience create": {[]string{"service-accounts", "create", "--name", "acme automation", "--role", "org_admin"}, "POST", "/v1/service-accounts", `{"name":"acme automation","role":"org_admin","bindings":null}`, `{"id":"account-acme","name":"acme automation"}`, "account-acme", 201},
	} {
		for _, format := range []string{OutputTable, OutputJSON, OutputAgent} {
			t.Run(name+"/"+format, func(t *testing.T) {
				calls := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					if r.Method != tc.method || r.URL.Path != tc.path {
						t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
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
					w.Header().Set("Content-Type", "application/json")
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
				args = append(args, "--output", format)
				output, err := bindingCommandOutput(t, root, args...)
				require.NoError(t, err)
				require.Equal(t, 1, calls, "no temporary preset or follow-up binding write")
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
				case "catalog":
					var got, want []*models.AppRoleDefinition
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
					require.NoError(t, json.Unmarshal([]byte(tc.response), &want))
					require.Equal(t, want, got)
				}
			})
		}
	}
}

func TestRoleBindingCommandsReadOnly(t *testing.T) {
	for _, env := range []bool{false, true} {
		for _, args := range [][]string{
			{"roles", "list"}, {"roles", "get", "app_reader"}, {"roles", "catalog"},
			{"roles", "bindings", "list", "--account-id", "account-acme"},
			{"roles", "bindings", "grant"}, {"roles", "bindings", "replace"}, {"roles", "bindings", "revoke"},
			{"service-accounts", "create", "--name", "acme", "--bindings-file", "missing.json"},
		} {
			t.Run(fmt.Sprintf("env=%t/%s", env, strings.Join(args, " ")), func(t *testing.T) {
				calls := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					w.Header().Set("Content-Type", "application/json")
					if r.URL.Path == "/v1/role-definitions" {
						fmt.Fprint(w, `[{"id":"role-acme","system_key":"app_reader","title":"App Reader","scopes":["app"],"managed":true,"workload_only":false}]`)
						return
					}
					fmt.Fprint(w, "[]")
				}))
				defer server.Close()
				root := bindingTestCommand(t, server.URL)
				if env {
					t.Setenv("NUON_READ_ONLY", "1")
				} else {
					args = append(args, "--read-only")
				}
				output, err := bindingCommandOutput(t, root, append(args, "--output", "agent")...)
				read := args[1] == "list" || args[1] == "get" || args[1] == "catalog" || (args[1] == "bindings" && args[2] == "list")
				if read {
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
	const binding = `{"id":"binding-acme","org_id":"org-acme","principal_type":"account","principal_id":"account-acme","role_id":"role-app-editor","scope_kind":"app","scope_id":"app-acme","source":"explicit"}`

	for name, tc := range map[string]struct {
		args       []string
		wantMethod string
		wantPath   string
		wantBody   string
		status     int
		response   string
	}{
		"grant with role key and --app-id": {
			args:       []string{"roles", "bindings", "grant", "--account-id", "account-acme", "--role", "app_editor", "--app-id", "app-acme"},
			wantMethod: "POST",
			wantPath:   "/v1/accounts/account-acme/bindings",
			wantBody:   `{"role_id":"role-app-editor","scope":{"kind":"app","id":"app-acme"}}`,
			status:     201,
			response:   binding,
		},
		"replace with role key and --all-apps": {
			args:       []string{"roles", "bindings", "replace", "--account-id", "account-acme", "--binding-id", "binding-acme", "--role", "app_editor", "--all-apps"},
			wantMethod: "PATCH",
			wantPath:   "/v1/accounts/account-acme/bindings/binding-acme",
			wantBody:   `{"role_id":"role-app-editor","scope":{"kind":"app","id":"*"}}`,
			status:     200,
			response:   binding,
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
			args:       []string{"roles", "bindings", "grant", "--account-id", "account-acme", "--role", "app_editor", "--scope-kind", "app", "--scope-id", "*"},
			wantMethod: "POST",
			wantPath:   "/v1/accounts/account-acme/bindings",
			wantBody:   `{"role_id":"role-app-editor","scope":{"kind":"app","id":"*"}}`,
			status:     201,
			response:   binding,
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
				mutCalls++
				require.Equal(t, tc.wantMethod, r.Method)
				require.Equal(t, tc.wantPath, r.URL.Path)
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				gotBody = string(body)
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
