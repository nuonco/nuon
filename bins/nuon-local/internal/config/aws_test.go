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

func TestEnsureEnvFailsWithoutAWSSettings(t *testing.T) {
	clearAWSEnv(t)
	tmp := t.TempDir()
	paths := Paths{
		StateDir: filepath.Join(tmp, "state"),
		EnvFile:  filepath.Join(tmp, "state", ".env"),
	}

	err := EnsureEnv(paths, EnvOptions{DisableTailscale: true})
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
