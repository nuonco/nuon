package cmd

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (c *cli) marketplaceCmd() *cobra.Command {
	var appID string
	command := &cobra.Command{
		Use: "marketplace", Short: "Publish an app to AWS Marketplace and enroll Marketplace buyers",
		GroupID: AdditionalGroup.ID, PersistentPreRunE: c.persistentPreRunE,
	}
	command.PersistentFlags().StringVarP(&appID, "app-id", "a", "", "App ID or name (default: selected app)")
	outputs := outputsAnnotation(OutputTable, OutputJSON, OutputAgent)

	var pkgConfigID, bucket, region, prefix, file string
	var force bool
	pkg := &cobra.Command{
		Use: "package", Short: "Download the Quick Launch package for an app config", Args: cobra.NoArgs, Annotations: outputs,
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.apps.MarketplacePackage(cmd.Context(), appID, pkgConfigID, bucket, region, prefix, file, force, PrintJSON)
		}),
	}
	pkg.Flags().StringVar(&pkgConfigID, "config-id", "", "App config ID (default: latest successfully synced config)")
	pkg.Flags().StringVar(&bucket, "bucket", "", "S3 bucket the nested templates are uploaded to")
	pkg.Flags().StringVar(&region, "region", "us-east-1", "Region of that bucket")
	pkg.Flags().StringVar(&prefix, "prefix", "", "Key prefix of the nested templates, ending with /")
	pkg.Flags().StringVar(&file, "file", "", "Destination zip (default: <config-id>-aws-marketplace.zip)")
	pkg.Flags().BoolVar(&force, "force", false, "Replace an existing destination file")
	_ = pkg.MarkFlagRequired("bucket")
	command.AddCommand(pkg)

	var stageConfigID string
	var stageReq models.ServiceStageAWSMarketplacePackageRequest
	stage := &cobra.Command{
		Use: "stage", Short: "Upload the Quick Launch package when the stack changed, and optionally submit it", Args: cobra.NoArgs, Annotations: outputs,
		Long: "Compiles the app config's Quick Launch package and uploads it to the seller connection's package bucket when the stack differs from the last staged package. With --submit, it also starts the AWS Marketplace change set that points Quick Launch at the new template.",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.apps.MarketplaceStage(cmd.Context(), appID, stageConfigID, &stageReq, PrintJSON)
		}),
	}
	stage.Flags().StringVar(&stageConfigID, "config-id", "", "App config ID (default: latest successfully synced config)")
	stage.Flags().BoolVar(&stageReq.Submit, "submit", false, "Start the AWS Marketplace change set for the new template")
	stage.Flags().BoolVar(&stageReq.Force, "force", false, "Upload and submit even when the stack has not changed")
	stage.Flags().StringVar(&stageReq.AgreementCheckURL, "agreement-check-url", "", "Override the agreement check URL the setup guard calls")
	command.AddCommand(stage)

	var releaseReq models.ServiceCreateAWSMarketplaceContainerVersionRequest
	var releaseWait bool
	var releaseTimeout time.Duration
	release := &cobra.Command{
		Use: "release", Short: "Publish a container add-on version from images already pushed to AWS Marketplace", Args: cobra.NoArgs, Annotations: outputs,
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.apps.MarketplaceRelease(cmd.Context(), appID, &releaseReq, releaseWait, releaseTimeout, PrintJSON)
		}),
	}
	release.Flags().StringVar(&releaseReq.Version, "version", "", "Version title, for example 1.4.0")
	release.Flags().StringArrayVar(&releaseReq.Images, "image", nil, "AWS Marketplace image URI; repeat for each image")
	release.Flags().StringVar(&releaseReq.ReleaseNotes, "notes", "", "Release notes")
	release.Flags().BoolVar(&releaseWait, "wait", false, "Wait for the AWS Marketplace scan to finish")
	release.Flags().DurationVar(&releaseTimeout, "timeout", 2*time.Hour, "Maximum wait with --wait")
	_ = release.MarkFlagRequired("version")
	_ = release.MarkFlagRequired("image")
	command.AddCommand(release)

	var csWait bool
	var csTimeout time.Duration
	changeSet := &cobra.Command{
		Use: "change-set <change-set-id>", Short: "Show or wait on an AWS Marketplace change set", Args: cobra.ExactArgs(1), Annotations: outputs,
		Run: c.wrapCmd(func(cmd *cobra.Command, args []string) error {
			return c.apps.MarketplaceChangeSet(cmd.Context(), appID, args[0], csWait, csTimeout, PrintJSON)
		}),
	}
	changeSet.Flags().BoolVar(&csWait, "wait", false, "Wait until the change set succeeds, fails, or is cancelled")
	changeSet.Flags().DurationVar(&csTimeout, "timeout", 2*time.Hour, "Maximum wait with --wait")
	command.AddCommand(changeSet)

	var token, agreementID, productID, installRegion string
	var inputs []string
	enroll := &cobra.Command{
		Use: "enroll", Short: "Create or find the install for an AWS Marketplace subscription", Args: cobra.NoArgs, Annotations: outputs,
		Long: "For sellers that run their own registration page: pass the registration token and agreement ID that AWS Marketplace posted to it.",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			parsed, err := parseKeyValues(inputs)
			if err != nil {
				return err
			}
			return c.apps.MarketplaceEnroll(cmd.Context(), appID, &models.ServiceEnrollAWSMarketplaceSubscriptionRequest{
				RegistrationToken: &token, AgreementID: &agreementID, ProductID: productID, Region: installRegion, Inputs: parsed,
			}, PrintJSON)
		}),
	}
	enroll.Flags().StringVar(&token, "registration-token", "", "x-amzn-marketplace-token from the registration request")
	enroll.Flags().StringVar(&agreementID, "agreement-id", "", "x-amzn-marketplace-agreement-id from the registration request")
	enroll.Flags().StringVar(&productID, "product-id", "", "SaaS product ID (default: the app's aws_marketplace product)")
	enroll.Flags().StringVar(&installRegion, "region", "", "AWS region for the install")
	enroll.Flags().StringArrayVar(&inputs, "input", nil, "Install input as name=value; repeat for each input")
	_ = enroll.MarkFlagRequired("registration-token")
	_ = enroll.MarkFlagRequired("agreement-id")
	command.AddCommand(enroll)

	return command
}

func parseKeyValues(pairs []string) (map[string]string, error) {
	out := make(map[string]string, len(pairs))
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf("invalid input %q, expected name=value", p)
		}
		out[k] = v
	}
	return out, nil
}
