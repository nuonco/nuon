package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/nuon-local/internal/compose"
)

var (
	flagResetYes bool
)

var resetCmd = &cobra.Command{
	Use:   "reset",
	Short: "Delete local volumes and generated state under ~/.nuon-local",
	RunE: func(cmd *cobra.Command, args []string) error {
		paths, err := resolvePaths()
		if err != nil {
			return err
		}

		managed, account, err := terraformManagedResources(terraformDir(paths))
		if err != nil {
			return err
		}
		if len(managed) > 0 {
			fmt.Fprintf(os.Stderr, "WARNING: Terraform still tracks %d resource(s) in AWS account %s:\n", len(managed), account)
			for _, r := range managed {
				fmt.Fprintf(os.Stderr, "  - %s\n", r)
			}
			fmt.Fprintf(os.Stderr, "Resetting deletes %s, so these resources would be left in AWS.\n", filepath.Join(paths.StateDir, "terraform", "terraform.tfstate"))
			fmt.Fprintf(os.Stderr, "Run `terraform destroy` in %s first.\n\n", terraformDir(paths))
		}

		if !flagResetYes {
			if !isInteractive(flagNoTTY) {
				return fmt.Errorf("refusing to reset without confirmation; re-run with --yes")
			}
			confirmed := false
			if err := huh.NewForm(huh.NewGroup(
				huh.NewConfirm().
					Title("Reset nuon-local?").
					Description(fmt.Sprintf("Deletes the nuon-local Docker volumes and %s (including .env and Terraform state).", paths.StateDir)).
					Affirmative("Reset").
					Negative("Cancel").
					Value(&confirmed),
			)).Run(); err != nil {
				return err
			}
			if !confirmed {
				return fmt.Errorf("reset cancelled")
			}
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

func init() {
	resetCmd.Flags().BoolVar(&flagResetYes, "yes", false, "skip the confirmation prompt (required with --no-tty)")
}

// terraformManagedResources lists the managed resources recorded in the
// generated Terraform state, plus the AWS account they belong to. A missing
// state file means nothing is tracked.
func terraformManagedResources(tfDir string) ([]string, string, error) {
	data, err := os.ReadFile(filepath.Join(tfDir, "terraform.tfstate"))
	if os.IsNotExist(err) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("read terraform state: %w", err)
	}

	var state struct {
		Resources []struct {
			Mode      string `json:"mode"`
			Type      string `json:"type"`
			Name      string `json:"name"`
			Instances []any  `json:"instances"`
		} `json:"resources"`
		Outputs map[string]struct {
			Value any `json:"value"`
		} `json:"outputs"`
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, "", fmt.Errorf("parse terraform state: %w", err)
	}

	var account string
	if v, ok := state.Outputs["aws_account_id"].Value.(string); ok {
		account = v
	}

	var out []string
	for _, r := range state.Resources {
		if r.Mode != "managed" || len(r.Instances) == 0 {
			continue
		}
		out = append(out, fmt.Sprintf("%s.%s", r.Type, r.Name))
	}
	return out, strings.TrimSpace(account), nil
}
