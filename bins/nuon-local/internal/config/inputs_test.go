package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndLoadInitInputs(t *testing.T) {
	dir := t.TempDir()
	paths, err := ResolvePaths(PathOptions{StateDir: dir})
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}

	got, err := LoadInitInputs(paths)
	if err != nil {
		t.Fatalf("LoadInitInputs (empty): %v", err)
	}
	if got != (InitInputs{}) {
		t.Fatalf("expected empty inputs, got %+v", got)
	}

	want := InitInputs{
		AWSAccountID:         "123456789012",
		AWSRegion:            "us-west-2",
		BlobStorageBucket:    "acme-blobs",
		CFNTemplateBucket:    "acme-cfn",
		ManagementIAMRoleARN: "arn:aws:iam::123456789012:role/acme",
		GitHubAppID:          "987654",
		GitHubAppKeyFile:     "~/Downloads/acme.pem",
	}
	if err := SaveInitInputs(paths, want); err != nil {
		t.Fatalf("SaveInitInputs: %v", err)
	}

	got, err = LoadInitInputs(paths)
	if err != nil {
		t.Fatalf("LoadInitInputs: %v", err)
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestLoadInitInputsFallsBackToEnvFile(t *testing.T) {
	dir := t.TempDir()
	paths, err := ResolvePaths(PathOptions{StateDir: dir})
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}

	envContent := "" +
		"MANAGEMENT_ACCOUNT_ID=123456789012\n" +
		"AWS_REGION=us-west-2\n" +
		"BLOB_STORAGE_BUCKET=acme-blobs\n" +
		"AWS_CLOUDFORMATION_STACK_TEMPLATE_BUCKET=acme-cfn\n" +
		"MANAGEMENT_IAM_ROLE_ARN=arn:aws:iam::123456789012:role/acme\n" +
		"GITHUB_APP_ID=1\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(envContent), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	got, err := LoadInitInputs(paths)
	if err != nil {
		t.Fatalf("LoadInitInputs: %v", err)
	}
	want := InitInputs{
		AWSAccountID:         "123456789012",
		AWSRegion:            "us-west-2",
		BlobStorageBucket:    "acme-blobs",
		CFNTemplateBucket:    "acme-cfn",
		ManagementIAMRoleARN: "arn:aws:iam::123456789012:role/acme",
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
