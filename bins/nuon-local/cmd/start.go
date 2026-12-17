package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/nuon-local/internal/compose"
	"github.com/nuonco/nuon/bins/nuon-local/internal/config"
)

var (
	flagApp                  string
	flagCTLAPIImage          string
	flagDashboardUIImage     string
	flagRunnerImage          string
	flagDisableTailscale     bool
	flagTunnelURL            string
	flagNoTTY                bool
	flagForce                bool
	flagAWSAccountID         string
	flagAWSRegion            string
	flagBlobStorageBucket    string
	flagCFNTemplateBucket    string
	flagManagementIAMRoleARN string
	flagFromTerraform        bool
	flagGitHubAppID          string
	flagGitHubAppKeyFile     string
)

var initCmd = &cobra.Command{
	Use:     "init",
	Aliases: []string{"setup"},
	Short:   "Write local config under ~/.nuon-local (also done automatically by start)",
	RunE: func(cmd *cobra.Command, args []string) error {
		paths, err := resolvePaths()
		if err != nil {
			return err
		}

		opts, err := envOptionsFromFlags(flagForce)
		if err != nil {
			return err
		}

		if flagFromTerraform && (flagForce || envMissing(paths)) {
			out, err := readTerraformOutputs(cmd.Context(), terraformDir(paths))
			if err != nil {
				return err
			}
			fillFromTerraform(&opts, out)
		}

		if err := prepareStack(paths, opts); err != nil {
			return err
		}

		fmt.Printf("Config ready: %s\n\n", paths.EnvFile)
		fmt.Printf("Next: run `nuon-local start`. It starts the stack (OrbStack group: %s).\n\n", compose.ProjectName)
		fmt.Printf("Once running:\n")
		fmt.Printf("  Dashboard:   http://localhost:4000\n")
		fmt.Printf("  Auth / OIDC: http://localhost:8084 (issuer: http://oidc.localtest.me:5556/default)\n")
		fmt.Printf("  API:         http://localhost:8081\n")
		fmt.Printf("  Temporal UI: http://localhost:8233\n")
		fmt.Printf("  Logs:        /tmp/nuon_local/<service>.log\n")
		return nil
	},
}

func envMissing(paths config.Paths) bool {
	_, err := os.Stat(paths.EnvFile)
	return os.IsNotExist(err)
}

func init() {
	initCmd.Flags().StringVar(&flagApp, "app", "", "demo app to sync from the curated list")
	initCmd.Flags().StringVar(&flagCTLAPIImage, "ctl-api-image", "", "override ctl-api image ref (default: $CTL_API_IMAGE, else public.ecr.aws/p7e3r5y0/ctl-api at --image-version, else :main)")
	initCmd.Flags().StringVar(&flagDashboardUIImage, "dashboard-ui-image", "", "override dashboard-ui image ref (default: $DASHBOARD_UI_IMAGE, else public.ecr.aws/p7e3r5y0/dashboard-ui at --image-version, else :main)")
	initCmd.Flags().StringVar(&flagRunnerImage, "runner-image", "", "override runner image ref (default: $RUNNER_IMAGE, else public.ecr.aws/p7e3r5y0/runner at --image-version, else :main)")
	initCmd.Flags().BoolVar(&flagDisableTailscale, "disable-tailscale", false, "skip Tailscale Funnel auto-detection for phone-home URLs (also DISABLE_TAILSCALE=true)")
	initCmd.Flags().StringVar(&flagTunnelURL, "tunnel-url", "", "public https URL of a tunnel to localhost:8100, such as ngrok (also $NUON_LOCAL_TUNNEL_URL)")
	rootCmd.PersistentFlags().BoolVar(&flagNoTTY, "no-tty", false, "disable interactive prompts (intended for agents and CI)")
	initCmd.Flags().BoolVar(&flagForce, "force", false, "overwrite existing ~/.nuon-local/.env")
	initCmd.Flags().StringVar(&flagAWSAccountID, "aws-account-id", "", "12-digit AWS account ID for ECR & S3 (also $NUON_LOCAL_AWS_ACCOUNT_ID)")
	initCmd.Flags().StringVar(&flagAWSRegion, "aws-region", "", "AWS region for ECR & S3 (also $NUON_LOCAL_AWS_REGION)")
	initCmd.Flags().BoolVar(&flagFromTerraform, "from-terraform", false, "read AWS settings from `terraform output` in bins/nuon-local/terraform (values from flags or NUON_LOCAL_* win)")
	initCmd.Flags().StringVar(&flagBlobStorageBucket, "blob-storage-bucket", "", "S3 bucket for ctl-api blobs (also $NUON_LOCAL_BLOB_STORAGE_BUCKET)")
	initCmd.Flags().StringVar(&flagCFNTemplateBucket, "cfn-template-bucket", "", "S3 bucket for CloudFormation templates (also $NUON_LOCAL_CFN_TEMPLATE_BUCKET)")
	initCmd.Flags().StringVar(&flagManagementIAMRoleARN, "management-iam-role-arn", "", "IAM role ARN for ECR/S3 management (also $NUON_LOCAL_MANAGEMENT_IAM_ROLE_ARN)")
	initCmd.Flags().StringVar(&flagGitHubAppID, "github-app-id", "", "GitHub App ID for private repos (also $NUON_LOCAL_GITHUB_APP_ID)")
	initCmd.Flags().StringVar(&flagGitHubAppKeyFile, "github-app-key-file", "", "path to GitHub App private key .pem file (also $NUON_LOCAL_GITHUB_APP_KEY)")
}
