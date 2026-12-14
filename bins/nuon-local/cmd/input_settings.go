package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/nuon-local/internal/config"
)

var flagInputSettingsJSON bool

var inputSettingsCmd = &cobra.Command{
	Use:   "input-settings",
	Short: "List the input settings saved by nuon-local init",
	RunE: func(cmd *cobra.Command, args []string) error {
		paths, err := resolvePaths()
		if err != nil {
			return err
		}

		saved, err := config.LoadInitInputs(paths)
		if err != nil {
			return err
		}
		inputs := userInputs{
			GitHubAppID:      saved.GitHubAppID,
			GitHubAppKeyFile: saved.GitHubAppKeyFile,
			AWSAccountID:     saved.AWSAccountID,
			AWSRegion:        saved.AWSRegion,
		}

		if flagInputSettingsJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(inputs)
		}

		if inputs == (userInputs{}) {
			fmt.Printf("No input settings found in %s. Run `nuon-local init` first.\n", paths.StateDir)
			return nil
		}
		fmt.Println(formatUserInputs(inputs))
		return nil
	},
}

// userInputs are the values the user types during init. Bucket names and the
// management role ARN are created by Terraform from the account and region.
type userInputs struct {
	GitHubAppID      string `json:"github_app_id,omitempty"`
	GitHubAppKeyFile string `json:"github_app_key_file,omitempty"`
	AWSAccountID     string `json:"aws_account_id,omitempty"`
	AWSRegion        string `json:"aws_region,omitempty"`
}

func formatUserInputs(in userInputs) string {
	var lines []string
	add := func(label, val string) {
		if val != "" {
			lines = append(lines, fmt.Sprintf("  %-18s %s", label+":", val))
		}
	}
	add("GitHub App ID", in.GitHubAppID)
	add("GitHub App PEM", in.GitHubAppKeyFile)
	add("AWS Account ID", in.AWSAccountID)
	add("AWS Region", in.AWSRegion)
	return strings.Join(lines, "\n")
}

func init() {
	inputSettingsCmd.Flags().BoolVar(&flagInputSettingsJSON, "json", false, "output input settings as JSON")
}
