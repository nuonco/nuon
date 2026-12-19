package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/cli/internal/ui"
)

const readOnlyEnvVar = "NUON_READ_ONLY"

// readOnlyCommands are leaf commands allowed in read-only mode: anything that
// does not mutate remote state (local config selection and scaffolding are
// allowed). Default-deny: new read commands must be added here explicitly.
var readOnlyCommands = map[string]struct{}{
	"noop":                 {},
	"noop-init":            {},
	"noop-auth":            {},
	"list":                 {},
	"catalog":              {},
	"get":                  {},
	"health":               {},
	"paths":                {},
	"test":                 {},
	"tail":                 {},
	"current":              {},
	"current-inputs":       {},
	"latest":               {},
	"latest-config":        {},
	"configs":              {},
	"sandbox-config":       {},
	"input-config":         {},
	"runner-config":        {},
	"list-deploys":         {},
	"list-invites":         {},
	"list-members":         {},
	"list-vcs-connections": {},
	"get-deploy":           {},
	"get-run":              {},
	"recent-runs":          {},
	"runs":                 {},
	"deploys":              {},
	"sandbox":              {},
	"plan":                 {},
	"contents":             {},
	"diff":                 {},
	"api-token":            {},
	"logs":                 {},
	"deploy-logs":          {},
	"sandbox-run-logs":     {},
	"sandbox-runs":         {},
	"sandbox-outputs":      {},
	"outputs":              {},
	"inputs":               {},
	"steps":                {},
	"components":           {},
	"workflows":            {},
	"watch":                {},
	"validate":             {},
	"print-config":         {},
	"generate-config":      {},
	"id":                   {},
	"browse":               {},
	"docs":                 {},
	"exit-codes":           {},
	"version":              {},
	"help":                 {},
	"completion":           {},
	"select":               {},
	"deselect":             {},
	"exchange-token":       {},
	"unset-current":        {},
	"init":                 {},
	"mcp":                  {},
	"agents":               {},
}

func readOnlyFromEnv() bool {
	v := os.Getenv(readOnlyEnvVar)
	return v == "true" || v == "1"
}

// guardReadOnly blocks commands that mutate remote state when read-only mode
// is on.
func guardReadOnly(cmd *cobra.Command) error {
	if !ReadOnly && !readOnlyFromEnv() {
		return nil
	}
	ReadOnly = true

	if _, ok := readOnlyCommands[cmd.Name()]; ok {
		return nil
	}
	switch cmd.CommandPath() {
	case "nuon apps bundles wait", "nuon apps bundles download", "nuon marketplace listing status", "nuon marketplace change-set", "nuon marketplace package", "nuon marketplace check":
		return nil
	}

	return ui.PrintError(&ui.CLIUserError{
		Msg: fmt.Sprintf("read-only mode: `%s` is disabled because it may modify state. Unset %s or drop --read-only to run it.", cmd.CommandPath(), readOnlyEnvVar),
	})
}
