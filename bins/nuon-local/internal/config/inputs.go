package config

import (
	"encoding/json"
	"fmt"
	"os"
)

// InitInputs holds the user's previous interactive init answers so re-running
// `nuon-local init` can prefill them.
type InitInputs struct {
	AWSAccountID         string `json:"aws_account_id,omitempty"`
	AWSRegion            string `json:"aws_region,omitempty"`
	BlobStorageBucket    string `json:"blob_storage_bucket,omitempty"`
	CFNTemplateBucket    string `json:"cfn_template_bucket,omitempty"`
	ManagementIAMRoleARN string `json:"management_iam_role_arn,omitempty"`
	GitHubAppID          string `json:"github_app_id,omitempty"`
	GitHubAppKeyFile     string `json:"github_app_key_file,omitempty"`
}

// LoadInitInputs loads previously saved init answers from ~/.nuon-local/init.json.
// If init.json does not exist yet, it falls back to reading non-secret values
// from an existing .env file so older setups still prefill on rerun.
func LoadInitInputs(paths Paths) (InitInputs, error) {
	data, err := os.ReadFile(paths.InitInputsFile)
	if err == nil {
		var in InitInputs
		if err := json.Unmarshal(data, &in); err != nil {
			return InitInputs{}, fmt.Errorf("parse %s: %w", paths.InitInputsFile, err)
		}
		return in, nil
	}
	if !os.IsNotExist(err) {
		return InitInputs{}, fmt.Errorf("read %s: %w", paths.InitInputsFile, err)
	}

	envData, err := os.ReadFile(paths.EnvFile)
	if os.IsNotExist(err) {
		return InitInputs{}, nil
	}
	if err != nil {
		return InitInputs{}, fmt.Errorf("read %s: %w", paths.EnvFile, err)
	}

	vals := parseEnvValues(envData)
	if vals[embeddedRegistryKey] == "true" {
		delete(vals, "MANAGEMENT_ACCOUNT_ID")
	}
	in := InitInputs{
		AWSAccountID:         vals["MANAGEMENT_ACCOUNT_ID"],
		AWSRegion:            vals["AWS_REGION"],
		BlobStorageBucket:    vals["BLOB_STORAGE_BUCKET"],
		CFNTemplateBucket:    vals["AWS_CLOUDFORMATION_STACK_TEMPLATE_BUCKET"],
		ManagementIAMRoleARN: vals["MANAGEMENT_IAM_ROLE_ARN"],
	}
	if ghID := vals["GITHUB_APP_ID"]; ghID != "" && ghID != "1" {
		in.GitHubAppID = ghID
	}
	return in, nil
}

// SaveInitInputs writes the user's init answers to ~/.nuon-local/init.json.
func SaveInitInputs(paths Paths, in InitInputs) error {
	if err := os.MkdirAll(paths.StateDir, 0o700); err != nil {
		return fmt.Errorf("create state dir %s: %w", paths.StateDir, err)
	}
	data, err := json.MarshalIndent(in, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal init inputs: %w", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(paths.InitInputsFile, data, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", paths.InitInputsFile, err)
	}
	return nil
}
