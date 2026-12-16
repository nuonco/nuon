package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testAccountID = "123456789012"

// withAWS fills every AWS setting so tests can focus on other behavior.
func withAWS(o EnvOptions) EnvOptions {
	if o.ImageVersion == "" {
		o.ImageVersion = "0.19.1"
	}
	if o.AWSAccountID == "" {
		o.AWSAccountID = testAccountID
	}
	if o.AWSRegion == "" {
		o.AWSRegion = "us-east-1"
	}
	if o.BlobStorageBucket == "" {
		o.BlobStorageBucket = "test-blobs"
	}
	if o.CFNTemplateBucket == "" {
		o.CFNTemplateBucket = "test-cfn"
	}
	if o.ManagementIAMRoleARN == "" {
		o.ManagementIAMRoleARN = "arn:aws:iam::123456789012:role/test"
	}
	return o
}

func clearAWSEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"NUON_LOCAL_AWS_ACCOUNT_ID",
		"NUON_LOCAL_AWS_REGION",
		"NUON_LOCAL_BLOB_STORAGE_BUCKET",
		"NUON_LOCAL_CFN_TEMPLATE_BUCKET",
		"NUON_LOCAL_MANAGEMENT_IAM_ROLE_ARN",
	} {
		t.Setenv(name, "")
	}
}

func TestEnsureEnvFailsWithPartialAWSSettings(t *testing.T) {
	clearAWSEnv(t)
	tmp := t.TempDir()
	paths := Paths{
		StateDir: filepath.Join(tmp, "state"),
		EnvFile:  filepath.Join(tmp, "state", ".env"),
	}

	err := EnsureEnv(paths, EnvOptions{DisableTailscale: true, AWSAccountID: "12345"})
	if err == nil {
		t.Fatal("expected error when AWS settings are missing")
	}
	for _, want := range []string{"AWS account ID", "AWS region", "blob storage bucket", "CloudFormation template bucket", "management IAM role ARN"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q: %v", want, err)
		}
	}
	if _, statErr := os.Stat(paths.EnvFile); !os.IsNotExist(statErr) {
		t.Errorf(".env was written despite missing AWS settings")
	}
}

func TestResolveAWSRejectsInvalidAccountID(t *testing.T) {
	clearAWSEnv(t)
	opts := withAWS(EnvOptions{AWSAccountID: "12345"})
	if _, err := ResolveAWS(opts); err == nil || !strings.Contains(err.Error(), "AWS account ID") {
		t.Fatalf("expected account ID error, got %v", err)
	}
}

func TestResolveAWSPrefersFlagOverEnv(t *testing.T) {
	clearAWSEnv(t)
	t.Setenv("NUON_LOCAL_AWS_REGION", "eu-west-1")
	s, err := ResolveAWS(withAWS(EnvOptions{AWSRegion: "us-east-2"}))
	if err != nil {
		t.Fatalf("ResolveAWS: %v", err)
	}
	if s.Region != "us-east-2" {
		t.Errorf("region = %q, want flag value us-east-2", s.Region)
	}
}

func TestValidateEnvFile(t *testing.T) {
	tmp := t.TempDir()

	stale := filepath.Join(tmp, "stale.env")
	if err := os.WriteFile(stale, []byte("MANAGEMENT_ACCOUNT_ID=000000000000\nMANAGEMENT_REGION=us-west-2\n"), 0o600); err != nil {
		t.Fatalf("write stale.env: %v", err)
	}
	missing, err := ValidateEnvFile(stale)
	if err != nil {
		t.Fatalf("ValidateEnvFile(stale): %v", err)
	}
	if len(missing) != 4 {
		t.Fatalf("expected 4 missing keys, got %v", missing)
	}

	valid := filepath.Join(tmp, "valid.env")
	content := strings.Join([]string{
		"MANAGEMENT_ACCOUNT_ID=123456789012",
		"MANAGEMENT_REGION=us-west-2",
		"BLOB_STORAGE_BUCKET=my-blobs",
		"AWS_CLOUDFORMATION_STACK_TEMPLATE_BUCKET=my-cfn",
		"MANAGEMENT_IAM_ROLE_ARN=arn:aws:iam::123456789012:role/nuon-local",
	}, "\n") + "\n"
	if err := os.WriteFile(valid, []byte(content), 0o600); err != nil {
		t.Fatalf("write valid.env: %v", err)
	}
	missing, err = ValidateEnvFile(valid)
	if err != nil {
		t.Fatalf("ValidateEnvFile(valid): %v", err)
	}
	if len(missing) != 0 {
		t.Fatalf("expected no missing keys, got %v", missing)
	}
}
