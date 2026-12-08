package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/huh"
	"golang.org/x/term"

	"github.com/nuonco/nuon/bins/nuon-local/internal/config"
)

func isInteractive(noTTY bool) bool {
	if noTTY {
		return false
	}
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func terraformDir(paths config.Paths) string {
	return filepath.Join(filepath.Dir(paths.ComposeFile), "terraform")
}

func requiredText(msg string) func(string) error {
	return func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New(msg)
		}
		return nil
	}
}

// runInteractiveInit prompts for every AWS setting. Nothing is skipped or
// defaulted: the user either runs Terraform here or enters the bucket names and
// role ARN by hand.
func runInteractiveInit(ctx context.Context, paths config.Paths, opts *config.EnvOptions) error {
	accountID := strings.TrimSpace(firstNonEmpty(opts.AWSAccountID, os.Getenv("NUON_LOCAL_AWS_ACCOUNT_ID")))
	region := strings.TrimSpace(firstNonEmpty(opts.AWSRegion, os.Getenv("NUON_LOCAL_AWS_REGION")))

	if err := huh.NewForm(huh.NewGroup(
		huh.NewInput().
			Title("AWS account ID").
			Description("12-digit account that will hold the S3 buckets and ECR repos.").
			Placeholder("123456789012").
			Value(&accountID).
			Validate(func(s string) error {
				if !config.ValidAWSAccountID(strings.TrimSpace(s)) {
					return errors.New("must be a 12-digit AWS account ID")
				}
				return nil
			}),
		huh.NewInput().
			Title("AWS region").
			Description("Region for the S3 buckets and ECR management.").
			Placeholder("us-west-2").
			Value(&region).
			Validate(requiredText("region cannot be empty")),
	)).Run(); err != nil {
		return err
	}
	opts.AWSAccountID = strings.TrimSpace(accountID)
	opts.AWSRegion = strings.TrimSpace(region)

	tfDir := terraformDir(paths)
	if _, err := os.Stat(tfDir); err == nil {
		runTerraform := true
		if err := huh.NewForm(huh.NewGroup(
			huh.NewConfirm().
				Title("Run Terraform now?").
				Description(fmt.Sprintf("Runs `terraform init` and `terraform apply` in %s to create the S3 buckets and management IAM role in account %s (%s).", tfDir, opts.AWSAccountID, opts.AWSRegion)).
				Affirmative("Yes, run terraform apply").
				Negative("No, I'll enter the values").
				Value(&runTerraform),
		)).Run(); err != nil {
			return err
		}
		if runTerraform {
			out, err := applyTerraform(ctx, tfDir, opts.AWSAccountID, opts.AWSRegion)
			if err != nil {
				return err
			}
			opts.BlobStorageBucket = out.BlobStorageBucket
			opts.CFNTemplateBucket = out.CFNTemplateBucket
			opts.ManagementIAMRoleARN = out.ManagementIAMRoleARN
			return promptGitHubApp(opts)
		}
	}

	blobBucket := firstNonEmpty(opts.BlobStorageBucket, os.Getenv("NUON_LOCAL_BLOB_STORAGE_BUCKET"))
	cfnBucket := firstNonEmpty(opts.CFNTemplateBucket, os.Getenv("NUON_LOCAL_CFN_TEMPLATE_BUCKET"))
	roleARN := firstNonEmpty(opts.ManagementIAMRoleARN, os.Getenv("NUON_LOCAL_MANAGEMENT_IAM_ROLE_ARN"))
	if err := huh.NewForm(huh.NewGroup(
		huh.NewInput().
			Title("Blob storage bucket").
			Description("S3 bucket ctl-api writes blobs to.").
			Value(&blobBucket).
			Validate(requiredText("bucket cannot be empty")),
		huh.NewInput().
			Title("CloudFormation template bucket").
			Description("S3 bucket for install stack templates.").
			Value(&cfnBucket).
			Validate(requiredText("bucket cannot be empty")),
		huh.NewInput().
			Title("Management IAM role ARN").
			Description("Role ctl-api assumes for ECR repo management.").
			Placeholder("arn:aws:iam::123456789012:role/name").
			Value(&roleARN).
			Validate(requiredText("role ARN cannot be empty")),
	)).Run(); err != nil {
		return err
	}
	opts.BlobStorageBucket = strings.TrimSpace(blobBucket)
	opts.CFNTemplateBucket = strings.TrimSpace(cfnBucket)
	opts.ManagementIAMRoleARN = strings.TrimSpace(roleARN)
	return promptGitHubApp(opts)
}

func promptGitHubApp(opts *config.EnvOptions) error {
	configureGitHub := false
	if err := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().
			Title("Configure a GitHub App for private repositories?").
			Description("Required if your app config lives in a private GitHub repo. Choose No to use a throwaway key (public repos only).").
			Affirmative("Yes, configure GitHub App").
			Negative("No, use throwaway key").
			Value(&configureGitHub),
	)).Run(); err != nil {
		return err
	}

	if !configureGitHub {
		fmt.Println("Note: Using a throwaway GitHub App key. To use private repositories later, set NUON_LOCAL_GITHUB_APP_KEY, NUON_LOCAL_GITHUB_APP_ID, and NUON_LOCAL_GITHUB_INSTALL_ID (or edit ~/.nuon-local/.env).")
		return nil
	}

	appID := strings.TrimSpace(firstNonEmpty(opts.GitHubAppID, os.Getenv("NUON_LOCAL_GITHUB_APP_ID")))
	installID := strings.TrimSpace(firstNonEmpty(opts.GitHubInstallID, os.Getenv("NUON_LOCAL_GITHUB_INSTALL_ID")))
	pemPath := ""

	if err := huh.NewForm(huh.NewGroup(
		huh.NewInput().
			Title("GitHub App ID").
			Description("Numeric App ID from your GitHub App settings page.").
			Placeholder("123456").
			Value(&appID).
			Validate(requiredText("GitHub App ID cannot be empty")),
		huh.NewInput().
			Title("GitHub Installation ID").
			Description("Installation ID for the org/account where the app is installed.").
			Placeholder("12345678").
			Value(&installID).
			Validate(requiredText("GitHub Installation ID cannot be empty")),
		huh.NewInput().
			Title("GitHub App private key (.pem file path)").
			Description("Path to the downloaded private key PEM file.").
			Placeholder("~/Downloads/my-app.private-key.pem").
			Value(&pemPath).
			Validate(func(s string) error {
				p := expandHome(strings.TrimSpace(s))
				if p == "" {
					return errors.New("PEM file path cannot be empty")
				}
				data, err := os.ReadFile(p)
				if err != nil {
					return fmt.Errorf("cannot read PEM file: %w", err)
				}
				if strings.TrimSpace(string(data)) == "" {
					return errors.New("PEM file is empty")
				}
				return nil
			}),
	)).Run(); err != nil {
		return err
	}

	pemBytes, err := os.ReadFile(expandHome(strings.TrimSpace(pemPath)))
	if err != nil {
		return fmt.Errorf("read GitHub App PEM: %w", err)
	}
	opts.GitHubAppID = strings.TrimSpace(appID)
	opts.GitHubInstallID = strings.TrimSpace(installID)
	opts.GitHubAppKey = string(pemBytes)
	return nil
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// applyTerraform runs init and apply in tfDir. Terraform's own confirmation
// prompt is attached to the terminal.
func applyTerraform(ctx context.Context, tfDir, accountID, region string) (terraformOutputs, error) {
	steps := [][]string{
		{"init"},
		{"apply", "-var", "aws_account_id=" + accountID, "-var", "aws_region=" + region},
	}
	for _, args := range steps {
		cmd := exec.CommandContext(ctx, "terraform", args...)
		cmd.Dir = tfDir
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin
		if err := cmd.Run(); err != nil {
			return terraformOutputs{}, fmt.Errorf("terraform %s: %w", args[0], err)
		}
	}
	return readTerraformOutputs(ctx, tfDir)
}

type terraformOutputs struct {
	AWSAccountID         string
	AWSRegion            string
	BlobStorageBucket    string
	CFNTemplateBucket    string
	ManagementIAMRoleARN string
}

// readTerraformOutputs reads the outputs of an already-applied state. It does
// not change any infrastructure.
func readTerraformOutputs(ctx context.Context, tfDir string) (terraformOutputs, error) {
	cmd := exec.CommandContext(ctx, "terraform", "output", "-json")
	cmd.Dir = tfDir
	cmd.Stderr = os.Stderr
	outBytes, err := cmd.Output()
	if err != nil {
		return terraformOutputs{}, fmt.Errorf("terraform output -json in %s: %w", tfDir, err)
	}

	var raw map[string]struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(outBytes, &raw); err != nil {
		return terraformOutputs{}, fmt.Errorf("parse terraform outputs: %w", err)
	}

	out := terraformOutputs{
		AWSAccountID:         raw["aws_account_id"].Value,
		AWSRegion:            raw["aws_region"].Value,
		BlobStorageBucket:    raw["blob_storage_bucket"].Value,
		CFNTemplateBucket:    raw["cfn_template_bucket"].Value,
		ManagementIAMRoleARN: raw["management_iam_role_arn"].Value,
	}
	if out.BlobStorageBucket == "" || out.ManagementIAMRoleARN == "" {
		return terraformOutputs{}, fmt.Errorf("no nuon-local outputs in %s; run `terraform apply` there first", tfDir)
	}
	return out, nil
}

// fillFromTerraform sets each AWS value that was not given by a flag or a
// NUON_LOCAL_* variable.
func fillFromTerraform(opts *config.EnvOptions, out terraformOutputs) {
	fill := func(dst *string, envName, val string) {
		if *dst == "" && os.Getenv(envName) == "" {
			*dst = val
		}
	}
	fill(&opts.AWSAccountID, "NUON_LOCAL_AWS_ACCOUNT_ID", out.AWSAccountID)
	fill(&opts.AWSRegion, "NUON_LOCAL_AWS_REGION", out.AWSRegion)
	fill(&opts.BlobStorageBucket, "NUON_LOCAL_BLOB_STORAGE_BUCKET", out.BlobStorageBucket)
	fill(&opts.CFNTemplateBucket, "NUON_LOCAL_CFN_TEMPLATE_BUCKET", out.CFNTemplateBucket)
	fill(&opts.ManagementIAMRoleARN, "NUON_LOCAL_MANAGEMENT_IAM_ROLE_ARN", out.ManagementIAMRoleARN)
}
