package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/nuonco/nuon/bins/nuon-local/internal/config"
)

func isInteractive(noTTY bool) bool {
	return !noTTY
}

func terraformDir(paths config.Paths) string {
	return filepath.Join(filepath.Dir(paths.ComposeFile), "terraform")
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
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
