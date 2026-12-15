package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/nuon-local/internal/config"
)

var (
	// Version is set at build time via:
	//   -ldflags "-X github.com/nuonco/nuon/bins/nuon-local/cmd.Version=<version>"
	Version = "development"

	flagStateDir    string
	flagComposeFile string
	flagVersion     string
)

var rootCmd = &cobra.Command{
	Use:          "nuon-local",
	Short:        "Run a local Nuon control plane with a demo app",
	Version:      Version,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return initCmd.RunE(cmd, args)
	},
}

func init() {
	rootCmd.PersistentFlags().StringVar(&flagStateDir, "state-dir", "", "directory for local state and generated config (default ~/.nuon-local)")
	rootCmd.PersistentFlags().StringVar(&flagComposeFile, "compose-file", "", "path to compose.yaml (default: $NUON_LOCAL_COMPOSE_FILE or ~/.nuon-local/compose.yaml)")
	rootCmd.PersistentFlags().StringVar(&flagVersion, "image-version", "", "control-plane release version to run (default: $NUON_LOCAL_IMAGE_VERSION, then the binary version; dev builds run :main)")

	rootCmd.AddCommand(
		initCmd,
		startCmd,
		updateCmd,
		inputSettingsCmd,
		stopCmd,
		statusCmd,
		logsCmd,
		resetCmd,
		versionCmd,
		oidcCmd,
	)
}

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print the nuon-local version",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println(Version)
	},
}

func imageVersion() string {
	if flagVersion != "" {
		return flagVersion
	}
	if v := os.Getenv(config.EnvImageVersion); v != "" {
		return v
	}
	if Version != "development" {
		return Version
	}
	return ""
}

func resolvePaths() (config.Paths, error) {
	return config.ResolvePaths(config.PathOptions{
		StateDir:    flagStateDir,
		ComposeFile: flagComposeFile,
	})
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
