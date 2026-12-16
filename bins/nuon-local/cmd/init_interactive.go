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

	"github.com/nuonco/nuon/bins/nuon-local/internal/config"
)

func isInteractive(noTTY bool) bool {
	return !noTTY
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

// runInteractiveInit prompts for GitHub App setup first, then for AWS settings
// if the user wants images and files stored there.
// Previously saved answers from init.json (or an existing .env) are prefilled
// so re-running init keeps them unless changed.
func runInteractiveInit(ctx context.Context, paths config.Paths, opts *config.EnvOptions) error {
	saved, err := config.LoadInitInputs(paths)
	if err != nil {
		return err
	}

	if err := promptGitHubApp(opts, &saved); err != nil {
		return err
	}

	useAWS := flagFromTerraform || config.HasAWSSettings(*opts)
	if !useAWS {
		useAWS = saved.BlobStorageBucket != ""
		if err := huh.NewForm(huh.NewGroup(
			huh.NewConfirm().
				Title("Where should images and files be stored?").
				Description("Locally needs no AWS account. S3 and ECR need Terraform to run in your account.").
				Affirmative("S3 and ECR").
				Negative("Locally").
				Value(&useAWS),
		)).Run(); err != nil {
			return err
		}
	}
	if !useAWS {
		saved.AWSAccountID = ""
		saved.BlobStorageBucket = ""
		saved.CFNTemplateBucket = ""
		saved.ManagementIAMRoleARN = ""
		return config.SaveInitInputs(paths, saved)
	}

	accountID := strings.TrimSpace(firstNonEmpty(opts.AWSAccountID, os.Getenv("NUON_LOCAL_AWS_ACCOUNT_ID"), saved.AWSAccountID))
	region := strings.TrimSpace(firstNonEmpty(opts.AWSRegion, os.Getenv("NUON_LOCAL_AWS_REGION"), saved.AWSRegion))

	if err := huh.NewForm(huh.NewGroup(
		huh.NewNote().
			Title("AWS").
			Description("nuon-local creates two S3 buckets (blob storage and CloudFormation templates) and a management IAM role in your account.\nctl-api uses that role to create and manage ECR repositories for app images."),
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
	saved.AWSAccountID = opts.AWSAccountID
	saved.AWSRegion = opts.AWSRegion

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
			saved.BlobStorageBucket = out.BlobStorageBucket
			saved.CFNTemplateBucket = out.CFNTemplateBucket
			saved.ManagementIAMRoleARN = out.ManagementIAMRoleARN
			return config.SaveInitInputs(paths, saved)
		}
	}

	blobBucket := firstNonEmpty(opts.BlobStorageBucket, os.Getenv("NUON_LOCAL_BLOB_STORAGE_BUCKET"), saved.BlobStorageBucket)
	cfnBucket := firstNonEmpty(opts.CFNTemplateBucket, os.Getenv("NUON_LOCAL_CFN_TEMPLATE_BUCKET"), saved.CFNTemplateBucket)
	roleARN := firstNonEmpty(opts.ManagementIAMRoleARN, os.Getenv("NUON_LOCAL_MANAGEMENT_IAM_ROLE_ARN"), saved.ManagementIAMRoleARN)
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
	saved.BlobStorageBucket = opts.BlobStorageBucket
	saved.CFNTemplateBucket = opts.CFNTemplateBucket
	saved.ManagementIAMRoleARN = opts.ManagementIAMRoleARN
	return config.SaveInitInputs(paths, saved)
}

func promptGitHubApp(opts *config.EnvOptions, saved *config.InitInputs) error {
	appID := strings.TrimSpace(firstNonEmpty(opts.GitHubAppID, os.Getenv("NUON_LOCAL_GITHUB_APP_ID"), saved.GitHubAppID))
	pemPath := strings.TrimSpace(firstNonEmpty(flagGitHubAppKeyFile, saved.GitHubAppKeyFile))

	if err := huh.NewForm(huh.NewGroup(
		huh.NewNote().
			Title("GitHub App").
			Description("nuon-local uses a GitHub App so ctl-api can read app config from GitHub repos, including private ones."),
		huh.NewInput().
			Title("GitHub App ID").
			Description("Numeric App ID from your GitHub App settings page.").
			Placeholder("123456").
			Value(&appID).
			Validate(requiredText("GitHub App ID cannot be empty")),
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

	pemPath = strings.TrimSpace(pemPath)
	pemBytes, err := os.ReadFile(expandHome(pemPath))
	if err != nil {
		return fmt.Errorf("read GitHub App PEM: %w", err)
	}
	opts.GitHubAppID = strings.TrimSpace(appID)
	opts.GitHubAppKey = string(pemBytes)
	saved.GitHubAppID = opts.GitHubAppID
	saved.GitHubAppKeyFile = pemPath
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

// applyTerraform writes terraform.tfvars and runs init and apply in tfDir.
// Terraform's own confirmation prompt is attached to the terminal.
func applyTerraform(ctx context.Context, tfDir, accountID, region string) (terraformOutputs, error) {
	tfvars := fmt.Sprintf("aws_account_id = %q\naws_region     = %q\n", accountID, region)
	if err := os.WriteFile(filepath.Join(tfDir, "terraform.tfvars"), []byte(tfvars), 0o600); err != nil {
		return terraformOutputs{}, fmt.Errorf("write terraform.tfvars: %w", err)
	}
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
