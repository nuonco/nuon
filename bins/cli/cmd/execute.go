package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/fang"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/nuonco/nuon/bins/cli/internal/agentmode"
	"github.com/nuonco/nuon/bins/cli/internal/httpdebug"
	"github.com/nuonco/nuon/bins/cli/internal/telemetry"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go"
)

var outputResolved bool

// Building the description calls the API, so only do it when root help will
// actually render it. Flags are parsed first so --config is respected.
func populateRootLongDescription(c *cli, rootCmd *cobra.Command, args []string) {
	rootCmd.InitDefaultHelpFlag()
	if err := rootCmd.ParseFlags(args); err != nil {
		return
	}

	positional := rootCmd.Flags().Args()
	switch {
	case len(positional) == 0:
	case len(positional) == 1 && positional[0] == "help":
	default:
		return
	}

	// rootCmd already loaded config from the default path.
	_ = c.initConfig()

	rootCmd.Long = c.getLongDescription()
}

// Execute is essentially the init method of the CLI. It initializes all the components and composes them together.
func Execute() {
	start := time.Now()

	c, err := NewCLI()
	if err != nil {
		os.Exit(2)
	}
	c.start = start

	// Kill CLI immediately when user types Ctrl-C.
	// Including SIGTERM to ensure consistent behavior.
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigChan
		os.Exit(1)
	}()

	outputResolved = false
	ui.ResetMachineErrorEmitted()

	rootCmd := c.rootCmd()
	populateRootLongDescription(c, rootCmd, os.Args[1:])

	err = fang.Execute(
		context.Background(),
		rootCmd,
		fang.WithColorSchemeFunc(fang.AnsiColorScheme),
		fang.WithoutVersion(),
		fang.WithErrorHandler(newFangErrorHandler(os.Args[1:])),
	)

	telemetry.Send(c.cfg, err == nil, time.Since(start))

	if Debug {
		httpdebug.PrintSummary(os.Stderr, time.Since(start))
	}

	if err != nil {
		os.Exit(2)
	}
}

// fangErrorHandler matches fang's default box without the period fang appends
// to every error.
func fangErrorHandler(w io.Writer, styles fang.Styles, err error) {
	newFangErrorHandler(nil)(w, styles, err)
}

func newFangErrorHandler(args []string) func(io.Writer, fang.Styles, error) {
	return func(w io.Writer, styles fang.Styles, err error) {
		switch errorOutputMode(args) {
		case OutputAgent:
			agentmode.SetEnabled(true)
			if !ui.MachineErrorEmitted() {
				_ = ui.PrintError(wrapCommandError(err))
			}
			return
		case OutputJSON:
			ui.SetJSONOutput(true)
			agentmode.SetMachineOutput(true)
			if !ui.MachineErrorEmitted() {
				_ = ui.PrintError(wrapCommandError(err))
			}
			return
		}
		if f, ok := w.(interface{ Fd() uintptr }); ok && !term.IsTerminal(int(f.Fd())) {
			fmt.Fprintln(w, err.Error())
			return
		}
		fmt.Fprintln(w, styles.ErrorHeader.String())
		fmt.Fprintln(w, styles.ErrorText.Render(err.Error()))
		fmt.Fprintln(w)
		if fangUsageError(err) {
			fmt.Fprintln(w, lipgloss.JoinHorizontal(
				lipgloss.Left,
				styles.ErrorText.UnsetWidth().Render("Try"),
				styles.Program.Flag.Render(" --help "),
				styles.ErrorText.UnsetWidth().UnsetMargins().UnsetTransform().Render("for usage."),
			))
			fmt.Fprintln(w)
		}
	}
}

func errorOutputMode(args []string) string {
	if outputResolved {
		return Output
	}
	if agentmode.Enabled() {
		return OutputAgent
	}
	outputChanged, outputFlag, jsonEnabled := parseOutputFlagsFromArgs(args)
	if !outputChanged && strings.TrimSpace(Output) != "" && !strings.EqualFold(strings.TrimSpace(Output), OutputTable) {
		outputChanged = true
		outputFlag = Output
	}
	if !jsonEnabled && PrintJSON {
		jsonEnabled = true
	}
	return resolveOutputFormat(outputChanged, outputFlag, jsonEnabled)
}

// parseOutputFlagsFromArgs scans raw CLI arguments before `--` so early Cobra
// flag-parsing errors (such as an unknown flag appearing before `--output`)
// still respect explicit output selection over environment variables.
func parseOutputFlagsFromArgs(args []string) (outputChanged bool, outputFlag string, jsonEnabled bool) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		switch {
		case strings.HasPrefix(arg, "--output="):
			outputChanged = true
			outputFlag = strings.TrimPrefix(arg, "--output=")
		case arg == "--output" && i+1 < len(args):
			outputChanged = true
			outputFlag = args[i+1]
			i++
		case arg == "--json" || arg == "-j" || arg == "--json=true":
			jsonEnabled = true
		case arg == "--json=false":
			jsonEnabled = false
		}
	}
	return outputChanged, outputFlag, jsonEnabled
}

func wrapCommandError(err error) error {
	var exitErr *ui.ErrExitCode
	var userErr *ui.CLIUserError
	if errors.As(err, &exitErr) || errors.As(err, &userErr) {
		return err
	}
	if _, ok := nuon.ToAPIError(err); ok || nuon.IsNotFound(err) || nuon.IsUnauthorized(err) || nuon.IsForbidden(err) || nuon.IsBadRequest(err) || nuon.IsServerError(err) {
		return err
	}
	msg := err.Error()
	if fangUsageError(err) ||
		strings.HasPrefix(msg, "if any flags in the group ") ||
		strings.HasPrefix(msg, "at least one of the flags in the group ") ||
		strings.HasPrefix(msg, "required flag(s)") ||
		strings.HasPrefix(msg, "accepts ") ||
		strings.HasPrefix(msg, "requires at least ") ||
		strings.HasPrefix(msg, "requires at most ") {
		return &ui.CLIUserError{Msg: msg}
	}
	return err
}

func fangUsageError(err error) bool {
	message := err.Error()
	for _, prefix := range []string{
		"flag needs an argument:",
		"unknown flag:",
		"unknown shorthand flag:",
		"unknown command",
		"invalid argument",
	} {
		if strings.HasPrefix(message, prefix) {
			return true
		}
	}
	return false
}
