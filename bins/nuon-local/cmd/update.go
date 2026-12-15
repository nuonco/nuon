package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/nuon-local/internal/compose"
	"github.com/nuonco/nuon/bins/nuon-local/internal/config"
)

var updateServices = []string{
	"ctl-api",
	"dashboard-ui",
	"runner",
}

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "Pull Nuon container images (main for development builds, pinned version for releases)",
	RunE: func(cmd *cobra.Command, args []string) error {
		tag := targetImageTag()
		fmt.Printf("Pulling Nuon images for tag %s...\n", tag)
		for _, svc := range updateServices {
			img := config.PublicImage(svc, tag)
			if err := compose.PullImage(cmd.Context(), img); err != nil {
				return fmt.Errorf("pull %s: %w", img, err)
			}
		}
		fmt.Printf("\nImages updated to %s. Run `nuon-local start` to apply.\n", tag)
		return nil
	},
}

func targetImageTag() string {
	if v := imageVersion(); v != "" {
		return v
	}
	return "main"
}
