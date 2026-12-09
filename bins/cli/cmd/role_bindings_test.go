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
	"github.com/nuonco/nuon/bins/cli/internal/services/roles"
	"github.com/nuonco/nuon/bins/cli/internal/services/serviceaccounts"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func bindingTestCommand(t *testing.T, apiURL string) *cobra.Command {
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
	c := &cli{cfg: cfg, roles: roles.New(api, cfg), serviceAccounts: serviceaccounts.New(api, cfg)}
	root := &cobra.Command{Use: "nuon", SilenceUsage: true, SilenceErrors: true}
	root.AddGroup(&AdditionalGroup)
	root.PersistentFlags().StringVar(&Output, "output", OutputTable, "Output format")
	root.PersistentFlags().BoolVar(&ReadOnly, "read-only", false, "Read-only mode")
	for _, group := range []*cobra.Command{c.rolesCmd(), c.serviceAccountsCmd()} {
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
	return root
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
	const definition = `{"id":"role-acme","org_id":"org-acme","system_key":"app-reader","title":"App reader","description":"Read app","permissions":["app.inspect"],"scopes":["app"],"managed":true,"workload_only":false}`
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
		"convenience create": {[]string{"service-accounts", "create", "--name", "acme automation", "--role", "org-admin"}, "POST", "/v1/service-accounts", `{"name":"acme automation","role":"org-admin","bindings":null}`, `{"id":"account-acme","name":"acme automation"}`, "account-acme", 201},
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
			{"roles", "catalog"}, {"roles", "bindings", "list", "--account-id", "account-acme"},
			{"roles", "bindings", "grant"}, {"roles", "bindings", "replace"}, {"roles", "bindings", "revoke"},
			{"service-accounts", "create", "--name", "acme", "--bindings-file", "missing.json"},
		} {
			t.Run(fmt.Sprintf("env=%t/%s", env, strings.Join(args, " ")), func(t *testing.T) {
				calls := 0
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					w.Header().Set("Content-Type", "application/json")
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
				read := args[1] == "catalog" || (args[1] == "bindings" && args[2] == "list")
				if read {
					require.NoError(t, err)
					require.Equal(t, 1, calls)
					require.JSONEq(t, `{"ok":true,"data":[]}`, output)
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
		if name == "grant" || name == "replace" {
			required = append(required, "role-id", "scope-kind", "scope-id")
		}
		for _, flag := range required {
			require.Equal(t, []string{"true"}, cmd.Flags().Lookup(flag).Annotations[cobra.BashCompOneRequiredFlag], "%s --%s", name, flag)
		}
	}
	for name, args := range map[string][]string{
		"neither": {"--name", "acme"},
		"both":    {"--name", "acme", "--role", "org-admin", "--bindings-file", "bindings.json"},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := commandByName(c.serviceAccountsCmd(), "create")
			require.NoError(t, cmd.ParseFlags(args))
			require.Error(t, cmd.ValidateFlagGroups())
		})
	}
}
