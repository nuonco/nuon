package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCFNTemplateBaseURL(t *testing.T) {
	got := CFNTemplateBaseURL("nuon-local-cfn-templates-123-us-west-1", "us-west-1")
	want := "https://nuon-local-cfn-templates-123-us-west-1.s3.us-west-1.amazonaws.com"
	if got != want {
		t.Fatalf("CFNTemplateBaseURL = %q, want %q", got, want)
	}
}

func TestEnsureEnvWritesCFNBaseURL(t *testing.T) {
	tmp := t.TempDir()
	paths := Paths{
		StateDir: filepath.Join(tmp, "state"),
		EnvFile:  filepath.Join(tmp, "state", ".env"),
	}

	if err := EnsureEnv(paths, withAWS(EnvOptions{})); err != nil {
		t.Fatalf("EnsureEnv: %v", err)
	}
	data, err := os.ReadFile(paths.EnvFile)
	if err != nil {
		t.Fatalf("read env: %v", err)
	}
	want := "AWS_CLOUDFORMATION_STACK_TEMPLATE_BASE_URL=https://test-cfn.s3.us-east-1.amazonaws.com"
	if !strings.Contains(string(data), want) {
		t.Fatalf("env missing %q", want)
	}
}

func TestEnsureEnvBackfillsExistingEnvKeepsSecrets(t *testing.T) {
	tmp := t.TempDir()
	paths := Paths{
		StateDir: filepath.Join(tmp, "state"),
		EnvFile:  filepath.Join(tmp, "state", ".env"),
	}
	if err := os.MkdirAll(paths.StateDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	old := strings.Join([]string{
		"NUON_SESSION_KEY=secret-session-key",
		"AWS_CLOUDFORMATION_STACK_TEMPLATE_BUCKET=nuon-local-cfn-templates-123-us-west-1",
		"AWS_CLOUDFORMATION_STACK_TEMPLATE_BUCKET_REGION=us-west-1",
		"",
	}, "\n")
	if err := os.WriteFile(paths.EnvFile, []byte(old), 0o600); err != nil {
		t.Fatalf("write env: %v", err)
	}

	if err := EnsureEnv(paths, EnvOptions{}); err != nil {
		t.Fatalf("EnsureEnv: %v", err)
	}
	data, err := os.ReadFile(paths.EnvFile)
	if err != nil {
		t.Fatalf("read env: %v", err)
	}
	got := string(data)
	if !strings.Contains(got, "NUON_SESSION_KEY=secret-session-key") {
		t.Fatalf("backfill changed an existing secret: %q", got)
	}
	want := "AWS_CLOUDFORMATION_STACK_TEMPLATE_BASE_URL=https://nuon-local-cfn-templates-123-us-west-1.s3.us-west-1.amazonaws.com"
	if !strings.Contains(got, want) {
		t.Fatalf("env missing %q; got %q", want, got)
	}

	// A second run must not add the key again.
	if err := EnsureEnv(paths, EnvOptions{}); err != nil {
		t.Fatalf("second EnsureEnv: %v", err)
	}
	again, _ := os.ReadFile(paths.EnvFile)
	if string(again) != got {
		t.Fatalf("backfill is not idempotent:\nfirst:  %q\nsecond: %q", got, again)
	}
}

func TestBackfillReplacesEmptyBaseURL(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, ".env")
	content := strings.Join([]string{
		"AWS_CLOUDFORMATION_STACK_TEMPLATE_BUCKET=test-cfn",
		"AWS_CLOUDFORMATION_STACK_TEMPLATE_BUCKET_REGION=us-east-1",
		"AWS_CLOUDFORMATION_STACK_TEMPLATE_BASE_URL=",
		"",
	}, "\n")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write env: %v", err)
	}

	if err := backfillCFNBaseURL(path); err != nil {
		t.Fatalf("backfillCFNBaseURL: %v", err)
	}
	data, _ := os.ReadFile(path)
	if strings.Count(string(data), "AWS_CLOUDFORMATION_STACK_TEMPLATE_BASE_URL=") != 1 {
		t.Fatalf("expected one base URL line, got %q", data)
	}
	if !strings.Contains(string(data), "AWS_CLOUDFORMATION_STACK_TEMPLATE_BASE_URL=https://test-cfn.s3.us-east-1.amazonaws.com") {
		t.Fatalf("empty base URL not filled: %q", data)
	}
}

func TestBackfillSkipsWithoutBucket(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, ".env")
	content := "NUON_SESSION_KEY=abc\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write env: %v", err)
	}

	if err := backfillCFNBaseURL(path); err != nil {
		t.Fatalf("backfillCFNBaseURL: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != content {
		t.Fatalf("expected no change without a bucket, got %q", data)
	}
}
