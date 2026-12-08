package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/nuon-local/internal/compose"
)

var resetCmd = &cobra.Command{
	Use:   "reset",
	Short: "Delete local volumes and generated state under ~/.nuon-local",
	RunE: func(cmd *cobra.Command, args []string) error {
		paths, err := resolvePaths()
		if err != nil {
			return err
		}
		stopOIDC(paths.StateDir)
		runner := compose.Runner{Paths: paths}
		if err := runner.Reset(cmd.Context()); err != nil {
			return err
		}
		if err := os.RemoveAll(paths.StateDir); err != nil {
			return fmt.Errorf("remove state dir %s: %w", paths.StateDir, err)
		}
		fmt.Printf("Removed volumes and %s\n", paths.StateDir)
		return nil
	},
}
