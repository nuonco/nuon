package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/fang"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/bins/cli/internal/agentmode"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
)

func TestFangErrorHandlerMachineOutputRouting(t *testing.T) {
	oldOutput, oldJSON, oldResolved, oldAgent := Output, PrintJSON, outputResolved, agentmode.Enabled()
	t.Cleanup(func() {
		Output, PrintJSON, outputResolved = oldOutput, oldJSON, oldResolved
		agentmode.SetEnabled(oldAgent)
		agentmode.SetMachineOutput(oldOutput == OutputJSON)
		ui.SetJSONOutput(oldOutput == OutputJSON)
		ui.ResetMachineErrorEmitted()
	})

	newTestRoot := func() *cobra.Command {
		c := &cli{}
		root := &cobra.Command{Use: "nuon"}
		root.PersistentFlags().StringVar(&Output, "output", OutputTable, "output format")
		root.PersistentFlags().BoolVarP(&PrintJSON, "json", "j", false, "print output as json")

		var target, name, optA, optB string
		var limit int
		checkCmd := &cobra.Command{
			Use:               "check",
			Args:              cobra.NoArgs,
			PersistentPreRunE: func(cmd *cobra.Command, _ []string) error { return c.resolveOutput(cmd) },
			RunE:              func(*cobra.Command, []string) error { return nil },
		}
		checkCmd.Flags().StringVar(&target, "target", "", "required target")
		_ = checkCmd.MarkFlagRequired("target")
		checkCmd.Flags().StringVar(&name, "name", "", "optional name")
		checkCmd.Flags().IntVar(&limit, "limit", 0, "optional limit")
		checkCmd.Flags().StringVar(&optA, "opt-a", "", "option A")
		checkCmd.Flags().StringVar(&optB, "opt-b", "", "option B")
		checkCmd.MarkFlagsOneRequired("opt-a", "opt-b")
		checkCmd.MarkFlagsMutuallyExclusive("opt-a", "opt-b")
		root.AddCommand(checkCmd)

		failOnceCmd := &cobra.Command{
			Use:               "fail-once",
			Args:              cobra.NoArgs,
			PersistentPreRunE: func(cmd *cobra.Command, _ []string) error { return c.resolveOutput(cmd) },
			RunE: func(*cobra.Command, []string) error {
				return ui.PrintError(&ui.CLIUserError{Msg: "already printed"})
			},
		}
		root.AddCommand(failOnceCmd)
		return root
	}

	run := func(t *testing.T, envOutput string, args []string) (stdout, stderr string, err error) {
		t.Helper()
		t.Setenv("NUON_OUTPUT", envOutput)
		t.Setenv("NUON_AGENT", "")
		Output, PrintJSON, outputResolved = OutputTable, false, false
		agentmode.SetEnabled(false)
		agentmode.SetMachineOutput(false)
		ui.SetJSONOutput(false)
		ui.ResetMachineErrorEmitted()

		root := newTestRoot()
		var errBuf bytes.Buffer
		root.SetErr(&errBuf)
		root.SetArgs(args)

		file, createErr := os.CreateTemp(t.TempDir(), "stdout")
		require.NoError(t, createErr)
		prevStdout := os.Stdout
		os.Stdout = file
		execErr := fang.Execute(
			context.Background(),
			root,
			fang.WithoutVersion(),
			fang.WithErrorHandler(newFangErrorHandler(root, args)),
		)
		os.Stdout = prevStdout
		_, seekErr := file.Seek(0, io.SeekStart)
		require.NoError(t, seekErr)
		outBytes, readErr := io.ReadAll(file)
		require.NoError(t, readErr)
		require.NoError(t, file.Close())

		return string(outBytes), errBuf.String(), execErr
	}

	decodeSingleJSON := func(t *testing.T, raw string, dst any) {
		t.Helper()
		dec := json.NewDecoder(strings.NewReader(raw))
		require.NoError(t, dec.Decode(dst), "stdout must be valid JSON: %q", raw)
		require.Equal(t, io.EOF, dec.Decode(new(any)), "stdout must contain exactly one JSON value: %q", raw)
	}

	t.Run("missing required flag emits JSON error for --output json", func(t *testing.T) {
		stdout, stderr, err := run(t, "", []string{"check", "--opt-a", "1", "--output", "json"})
		require.Error(t, err)
		require.Empty(t, stderr)
		var got struct {
			Error string `json:"error"`
		}
		decodeSingleJSON(t, stdout, &got)
		require.Contains(t, got.Error, `"target"`)
	})

	t.Run("missing required flag group emits JSON error for --output json", func(t *testing.T) {
		stdout, stderr, err := run(t, "", []string{"check", "--target", "t1", "--output", "json"})
		require.Error(t, err)
		require.Empty(t, stderr)
		var got struct {
			Error string `json:"error"`
		}
		decodeSingleJSON(t, stdout, &got)
		require.Contains(t, got.Error, "opt-a opt-b")
	})

	t.Run("mutually exclusive flags emit JSON error for -j", func(t *testing.T) {
		stdout, stderr, err := run(t, "", []string{"check", "--target", "t1", "--opt-a", "1", "--opt-b", "2", "-j"})
		require.Error(t, err)
		require.Empty(t, stderr)
		var got struct {
			Error string `json:"error"`
		}
		decodeSingleJSON(t, stdout, &got)
		require.Contains(t, got.Error, "none of the others can be")
	})

	t.Run("explicit --output json beats NUON_OUTPUT=agent on positional error", func(t *testing.T) {
		stdout, stderr, err := run(t, "agent", []string{"check", "extra", "--target", "t1", "--opt-a", "1", "--output", "json"})
		require.Error(t, err)
		require.Empty(t, stderr)
		var got map[string]any
		decodeSingleJSON(t, stdout, &got)
		require.NotContains(t, got, "ok", "explicit --output json must not emit an agent envelope")
		require.Contains(t, got["error"], "unknown command")
	})

	t.Run("unknown flag before --output agent still emits agent envelope", func(t *testing.T) {
		stdout, stderr, err := run(t, "", []string{"check", "--wrong", "--output", "agent"})
		require.Error(t, err)
		require.Empty(t, stderr)
		var got struct {
			OK    bool `json:"ok"`
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		decodeSingleJSON(t, stdout, &got)
		require.False(t, got.OK)
		require.Equal(t, "user_error", got.Error.Code)
		require.Contains(t, got.Error.Message, "unknown flag: --wrong")
	})

	t.Run("unknown flag before --output json emits JSON error", func(t *testing.T) {
		stdout, stderr, err := run(t, "", []string{"check", "--wrong", "--output=json"})
		require.Error(t, err)
		require.Empty(t, stderr)
		var got struct {
			Error string `json:"error"`
		}
		decodeSingleJSON(t, stdout, &got)
		require.Contains(t, got.Error, "unknown flag: --wrong")
	})

	t.Run("explicit --output table beats NUON_OUTPUT=agent on early error", func(t *testing.T) {
		stdout, stderr, err := run(t, "agent", []string{"check", "--wrong", "--output", "table"})
		require.Error(t, err)
		require.Empty(t, stdout)
		require.Contains(t, strings.ToLower(stderr), "unknown flag: --wrong")
	})

	t.Run("double dash stops output flag scanning", func(t *testing.T) {
		stdout, stderr, err := run(t, "", []string{"check", "--wrong", "--", "--output", "agent"})
		require.Error(t, err)
		require.Empty(t, stdout)
		require.Contains(t, strings.ToLower(stderr), "unknown flag: --wrong")
	})

	t.Run("value of another flag is not treated as --output=json", func(t *testing.T) {
		stdout, stderr, err := run(t, "", []string{"check", "--name", "--output=json", "--wrong"})
		require.Error(t, err)
		require.Empty(t, stdout)
		require.Contains(t, strings.ToLower(stderr), "unknown flag: --wrong")
	})

	t.Run("pflag boolean variants --json=1 and -j=true emit JSON error", func(t *testing.T) {
		for _, flag := range []string{"--json=1", "-j=true"} {
			stdout, stderr, err := run(t, "", []string{"check", "--wrong", flag})
			require.Error(t, err)
			require.Empty(t, stderr)
			var got struct {
				Error string `json:"error"`
			}
			decodeSingleJSON(t, stdout, &got)
			require.Contains(t, got.Error, "unknown flag: --wrong")
		}
	})

	t.Run("pflag boolean false variants do not enable JSON error output", func(t *testing.T) {
		for _, flag := range []string{"--json=0", "-j=false"} {
			stdout, stderr, err := run(t, "", []string{"check", "--wrong", flag})
			require.Error(t, err)
			require.Empty(t, stdout)
			require.Contains(t, strings.ToLower(stderr), "unknown flag: --wrong")
		}
	})

	t.Run("invalid typed flag before --output json still emits JSON error", func(t *testing.T) {
		stdout, stderr, err := run(t, "", []string{"check", "--limit", "notanint", "--output", "json"})
		require.Error(t, err)
		require.Empty(t, stderr)
		var got struct {
			Error string `json:"error"`
		}
		decodeSingleJSON(t, stdout, &got)
		require.Contains(t, got.Error, "invalid argument")
	})

	t.Run("already emitted JSON error is not emitted twice by fangErrorHandler", func(t *testing.T) {
		stdout, stderr, err := run(t, "", []string{"fail-once", "--output", "json"})
		require.Error(t, err)
		require.Empty(t, stderr)
		var got struct {
			Error string `json:"error"`
		}
		decodeSingleJSON(t, stdout, &got)
		require.Equal(t, "already printed", got.Error)
	})

	t.Run("already emitted agent error is not emitted twice by fangErrorHandler", func(t *testing.T) {
		stdout, stderr, err := run(t, "", []string{"fail-once", "--output", "agent"})
		require.Error(t, err)
		require.Empty(t, stderr)
		var got struct {
			OK    bool `json:"ok"`
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		decodeSingleJSON(t, stdout, &got)
		require.False(t, got.OK)
		require.Equal(t, "already printed", got.Error.Message)
	})

	t.Run("wrapCommandError preserves API and exit errors", func(t *testing.T) {
		exitErr := &ui.ErrExitCode{Err: errors.New("boom"), Code: "conflict", Exit: 1}
		require.Same(t, exitErr, wrapCommandError(exitErr))
	})
}
