package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/fang"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/bins/cli/internal/agentmode"
	"github.com/nuonco/nuon/bins/cli/internal/config"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
)

func TestOperationRoleFlagAcceptsDeprecatedAliases(t *testing.T) {
	tests := map[string]struct {
		args    []string
		want    string
		wantErr bool
	}{
		"primary flag":      {args: []string{"--operation-role", "acme-maint"}, want: "acme-maint"},
		"deprecated role":   {args: []string{"--role", "acme-deploy"}, want: "acme-deploy"},
		"deprecated name":   {args: []string{"--role-name", "acme-teardown"}, want: "acme-teardown"},
		"omitted":           {args: []string{}, want: ""},
		"primary and alias": {args: []string{"--operation-role", "a", "--role", "b"}, wantErr: true},
		"both deprecated":   {args: []string{"--role", "a", "--role-name", "b"}, wantErr: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var got string
			cmd := &cobra.Command{Use: "run", RunE: func(*cobra.Command, []string) error { return nil }}
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			addOperationRoleFlag(cmd, &got)
			cmd.SetArgs(tc.args)
			err := cmd.Execute()
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestOperationRoleFlagHidesAliasesFromHelp(t *testing.T) {
	cmd := &cobra.Command{Use: "run"}
	var role string
	addOperationRoleFlag(cmd, &role)
	require.False(t, cmd.Flags().Lookup("operation-role").Hidden)
	for _, alias := range []string{"role", "role-name"} {
		require.NotEmpty(t, cmd.Flags().Lookup(alias).Deprecated, alias)
	}
}

func TestOperationRoleFlagIgnoresAmbientAliasWhenExplicitlySet(t *testing.T) {
	t.Setenv("NUON_ROLE", "acme-default")
	cfgPath := filepath.Join(t.TempDir(), "nuon.yml")
	require.NoError(t, os.WriteFile(cfgPath, []byte("api_url: https://api.nuon.co\n"), 0o600))
	cfg, err := config.NewConfig(cfgPath)
	require.NoError(t, err)

	var got string
	cmd := &cobra.Command{
		Use: "run",
		PreRun: func(cmd *cobra.Command, _ []string) {
			cfg.BindCobraFlags(cmd)
		},
		RunE: func(*cobra.Command, []string) error { return nil },
	}
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	addOperationRoleFlag(cmd, &got)
	cmd.SetArgs([]string{"--operation-role", "acme-deploy"})

	require.NoError(t, cmd.Execute())
	require.Equal(t, "acme-deploy", got)
}

func TestOperationRoleConflictEmitsAgentEnvelope(t *testing.T) {
	oldOutput, oldJSON, oldResolved, oldAgent := Output, PrintJSON, outputResolved, agentmode.Enabled()
	t.Cleanup(func() {
		Output, PrintJSON, outputResolved = oldOutput, oldJSON, oldResolved
		agentmode.SetEnabled(oldAgent)
		ui.SetJSONOutput(oldOutput == OutputJSON)
		ui.ResetMachineErrorEmitted()
	})
	t.Setenv("NUON_OUTPUT", "")
	t.Setenv("NUON_AGENT", "")

	for name, args := range map[string][]string{
		"primary and alias": {"run", "--output", "agent", "--operation-role", "a", "--role", "b"},
		"both deprecated":   {"run", "--output", "agent", "--role", "a", "--role-name", "b"},
	} {
		t.Run(name, func(t *testing.T) {
			Output, PrintJSON, outputResolved = OutputTable, false, false
			agentmode.SetEnabled(false)
			ui.SetJSONOutput(false)
			ui.ResetMachineErrorEmitted()

			c := &cli{}
			root := &cobra.Command{Use: "nuon"}
			root.PersistentFlags().StringVar(&Output, "output", OutputTable, "output format")
			var role string
			runCmd := &cobra.Command{
				Use:               "run",
				PersistentPreRunE: func(cmd *cobra.Command, _ []string) error { return c.resolveOutput(cmd) },
				RunE:              func(*cobra.Command, []string) error { return nil },
			}
			addOperationRoleFlag(runCmd, &role)
			root.AddCommand(runCmd)

			var stderr bytes.Buffer
			root.SetErr(&stderr)
			root.SetArgs(args)

			file, err := os.CreateTemp(t.TempDir(), "stdout")
			require.NoError(t, err)
			prevStdout := os.Stdout
			os.Stdout = file
			execErr := fang.Execute(
				context.Background(),
				root,
				fang.WithoutVersion(),
				fang.WithErrorHandler(fangErrorHandler),
			)
			os.Stdout = prevStdout
			_, seekErr := file.Seek(0, io.SeekStart)
			require.NoError(t, seekErr)
			stdoutBytes, readErr := io.ReadAll(file)
			require.NoError(t, readErr)
			file.Close()

			require.Error(t, execErr)
			decoder := json.NewDecoder(strings.NewReader(string(stdoutBytes)))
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
			require.Contains(t, envelope.Error.Message, "none of the others can be")
		})
	}
}
