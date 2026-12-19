package cmd

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/cli/internal/services/apps"
	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/pkg/marketplacecheck"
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

	var pkgConfigID, bucket, region, prefix, agreementCheckURL, file string
	var force bool
	pkg := &cobra.Command{
		Use: "package", Short: "Download the Quick Launch package for an app config", Args: cobra.NoArgs, Annotations: outputs,
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.apps.MarketplacePackage(cmd.Context(), appID, pkgConfigID, bucket, region, prefix, agreementCheckURL, file, force, PrintJSON)
		}),
	}
	pkg.Flags().StringVar(&pkgConfigID, "config-id", "", "App config ID (default: latest successfully synced config)")
	pkg.Flags().StringVar(&bucket, "bucket", "", "S3 bucket the nested templates are uploaded to")
	pkg.Flags().StringVar(&region, "region", "us-east-1", "Region of that bucket")
	pkg.Flags().StringVar(&prefix, "prefix", "", "Key prefix of the nested templates, ending with /")
	pkg.Flags().StringVar(&agreementCheckURL, "agreement-check-url", "", "Override the agreement check URL the setup guard calls")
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
	var releaseRunner apps.MarketplaceRunnerRelease
	var releaseWait bool
	var releaseTimeout time.Duration
	release := &cobra.Command{
		Use: "release", Short: "Publish a container add-on version to AWS Marketplace", Args: cobra.NoArgs, Annotations: outputs,
		Long: "Starts the change set that publishes a container add-on version. Use --image for images already pushed to AWS Marketplace. Pass --wait to follow the scan.\n\n" +
			"With --app-images, the CLI pulls each image in the current Marketplace app config by digest using your Docker credentials and pushes it under its build ID using your seller AWS credentials. Terraform, Helm, Kubernetes manifest and Pulumi build artifacts are copied by Nuon with the seller cloud connection. This waits for the scan to succeed and can be combined with --runner and --image.\n\n" +
			"With --runner (or --runner-tag), it first copies the Nuon runner image into the app's AWS Marketplace container product with your own AWS credentials and adds it to the version. The command waits for the change set to succeed (up to --timeout), checks that the runner tag still resolves to the copied digest, and only then records the copy, which points the runners of the app's Marketplace installs at it. If the change set fails or the wait times out, nothing is recorded; after the version is published, finish with --record-only, which checks that a version of the container product includes the image before recording it. Attestation manifests are dropped because AWS Marketplace rejects images without a platform; cosign signatures are copied alongside. Running it again skips images that are already there.",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.apps.MarketplaceRelease(cmd.Context(), appID, &releaseReq, &releaseRunner, releaseWait, releaseTimeout, PrintJSON)
		}),
	}
	release.Flags().StringVar(&releaseReq.Version, "version", "", "Version title, for example 1.4.0 (required unless --record-only)")
	release.Flags().StringArrayVar(&releaseReq.Images, "image", nil, "AWS Marketplace image URI; repeat for each already pushed image")
	release.Flags().BoolVar(&releaseRunner.AppImages, "app-images", false, "Copy all images in the current Marketplace app config by digest and add them to the version")
	release.Flags().StringVar(&releaseReq.ReleaseNotes, "notes", "", "Release notes")
	release.Flags().BoolVar(&releaseWait, "wait", false, "Wait for the AWS Marketplace scan to finish (always on with --runner or --app-images)")
	release.Flags().DurationVar(&releaseTimeout, "timeout", 2*time.Hour, "Maximum wait for the AWS Marketplace change set")
	release.Flags().DurationVar(&releaseTimeout, "wait-timeout", 2*time.Hour, "Alias for --timeout")
	_ = release.Flags().MarkHidden("wait-timeout")
	release.Flags().BoolVar(&releaseRunner.Copy, "runner", false, "Copy the runner image into the container product, add it to the version, and point the runners of the app's Marketplace installs at it once the version is published")
	release.Flags().StringVar(&releaseRunner.Tag, "runner-tag", "", "Runner version to copy (default: the version the control plane runs); implies --runner")
	release.Flags().StringVar(&releaseRunner.Source, "runner-source", "", "Runner image repository to copy from (default: the control plane's runner image); implies --runner")
	release.Flags().StringVar(&releaseRunner.Repository, "runner-repository", "", "AWS Marketplace repository for the runner (default: <repository_prefix>/runner); implies --runner")
	release.Flags().StringVar(&releaseRunner.AWSProfile, "aws-profile", "", "AWS profile that can push to the container product's repositories (default: the standard AWS credential chain)")
	release.Flags().BoolVar(&releaseRunner.DryRun, "dry-run", false, "Show what would be copied and published without changing anything")
	release.Flags().BoolVar(&releaseRunner.RecordOnly, "record-only", false, "Only record a runner image that is already published, for example after a timed out release; reads its digest from the registry and needs aws-marketplace:DescribeEntity")
	command.AddCommand(release)

	var checkPlans, checkManifests []string
	var checkOpts marketplacecheck.Options
	check := &cobra.Command{
		Use: "check", Short: "Check Terraform plans and Kubernetes manifests against the AWS Marketplace rules", Args: cobra.NoArgs,
		Annotations: annotations(skipAuthAnnotation(), outputs),
		Long: "Checks that every IAM role has a permissions boundary, that AWS resources carry the install tag, and that resources whose permissions go by name are named after the install. It reads local files only and needs no login, so it can run in CI. It exits with 1 when a check fails.\n\n" +
			"Plan and render with a placeholder install ID, then pass the same value to --install-id.",
		Example: "  terraform plan -out plan.bin && terraform show -json plan.bin > plan.json\n" +
			"  helm template my-chart ./chart -f values.yaml > manifests.yaml\n" +
			"  nuon marketplace check --install-id inlexample --plan plan.json --manifests manifests.yaml",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.apps.MarketplaceCheck(checkPlans, checkManifests, checkOpts, cmd.InOrStdin(), PrintJSON)
		}),
	}
	check.Flags().StringArrayVar(&checkPlans, "plan", nil, "Terraform plan from `terraform show -json`, or - for stdin; repeat for each plan")
	check.Flags().StringArrayVar(&checkManifests, "manifests", nil, "Rendered Kubernetes manifests, such as helm template output, or - for stdin; repeat for each file")
	check.Flags().StringVar(&checkOpts.InstallID, "install-id", "", "Install ID the plan and manifests were rendered with")
	check.Flags().StringVar(&checkOpts.TagDomain, "tag-domain", config.DefaultAWSMarketplaceResourceTagDomain, "resource_tag_domain from aws_marketplace.toml")
	_ = check.MarkFlagRequired("install-id")
	command.AddCommand(check)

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

	listing := &cobra.Command{
		Use: "listing", Short: "Create and track the AWS Marketplace listing described by aws_marketplace.listing",
		Long: "Nuon creates the SaaS product, its Quick Launch delivery option, and a free contract offer from the app's aws_marketplace.listing config. After that, each app sync brings the listing back in line with config.",
	}
	var listingWait bool
	var listingTimeout time.Duration
	listingCreate := &cobra.Command{
		Use: "create", Short: "Create the listing from the app config", Args: cobra.NoArgs, Annotations: outputs,
		Long: "Stages the Quick Launch template and starts one AWS Marketplace change set that creates the product, limited to the allowlist, with a free contract offer. AWS scans the template first, which takes about 15 minutes.",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.apps.MarketplaceListingCreate(cmd.Context(), appID, listingWait, listingTimeout, PrintJSON)
		}),
	}
	listingCreate.Flags().BoolVar(&listingWait, "wait", false, "Wait until AWS Marketplace creates the product")
	listingCreate.Flags().DurationVar(&listingTimeout, "timeout", 2*time.Hour, "Maximum wait with --wait")
	listing.AddCommand(listingCreate)

	listing.AddCommand(&cobra.Command{
		Use: "status", Short: "Show the listing, drift from config, and the latest change set", Args: cobra.NoArgs, Annotations: outputs,
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.apps.MarketplaceListingStatus(cmd.Context(), appID, PrintJSON)
		}),
	})

	var publishYes bool
	listingPublish := &cobra.Command{
		Use: "publish", Short: "Ask AWS Marketplace to make the listing public", Args: cobra.NoArgs, Annotations: outputs,
		Long: "Requires visibility = \"public\" in aws_marketplace.listing. AWS reviews the request, which can take several days; the listing stays limited to the allowlist until AWS approves it.",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.apps.MarketplaceListingPublish(cmd.Context(), appID, publishYes, PrintJSON)
		}),
	}
	listingPublish.Flags().BoolVarP(&publishYes, "yes", "y", false, "Skip the confirmation prompt")
	listing.AddCommand(listingPublish)
	command.AddCommand(listing)

	templates := &cobra.Command{
		Use: "templates", Short: "List and retire the Quick Launch template revisions buyers can launch",
		Long: "Each staged template that changes the stack is added to the Quick Launch delivery option with a dated title. Older revisions stay listed, so stacks launched from them can still be updated, until you retire them. AWS Marketplace allows 20 templates per delivery option.",
	}
	templates.AddCommand(&cobra.Command{
		Use: "list", Short: "List template revisions, newest first, with how many installs run each", Args: cobra.NoArgs, Annotations: outputs,
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.apps.MarketplaceTemplates(cmd.Context(), appID, PrintJSON)
		}),
	})
	var retireYes bool
	templatesRetire := &cobra.Command{
		Use: "retire <revision-id>", Short: "Remove a template revision from the Quick Launch delivery option", Args: cobra.ExactArgs(1), Annotations: outputs,
		Long: "Starts an AWS Marketplace change set that removes the revision. Stacks launched from it keep running, but buyers can no longer launch or update from it. The newest revision cannot be retired.",
		Run: c.wrapCmd(func(cmd *cobra.Command, args []string) error {
			return c.apps.MarketplaceTemplateRetire(cmd.Context(), appID, args[0], retireYes, PrintJSON)
		}),
	}
	templatesRetire.Flags().BoolVarP(&retireYes, "yes", "y", false, "Skip the confirmation prompt")
	templates.AddCommand(templatesRetire)
	command.AddCommand(templates)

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
