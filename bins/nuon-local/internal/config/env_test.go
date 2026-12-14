package config

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureEnvCreatesAndPreserves(t *testing.T) {
	tmp := t.TempDir()
	paths := Paths{
		StateDir: filepath.Join(tmp, "state"),
		EnvFile:  filepath.Join(tmp, "state", ".env"),
	}

	if err := EnsureEnv(paths, withAWS(EnvOptions{CTLAPIImage: "custom/ctl-api:main"})); err != nil {
		t.Fatalf("EnsureEnv: %v", err)
	}

	first, err := os.ReadFile(paths.EnvFile)
	if err != nil {
		t.Fatalf("read env: %v", err)
	}
	got := string(first)
	for _, want := range []string{
		"CTL_API_IMAGE=custom/ctl-api:main",
		"NUON_AUTH_PROVIDER_TYPE=oidc",
		"NUON_AUTH_ISSUER_URL=http://oidc.localtest.me:5556/default",
		"NUON_AUTH_REDIRECT_URL=http://localhost:8084/auth",
		"DISABLE_ANALYTICS=true",
		"DISABLE_NOTIFICATIONS=true",
		"DISABLE_METRICS=true",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("env missing %q", want)
		}
	}

	// Second call must keep the existing generated secrets intact.
	if err := EnsureEnv(paths, EnvOptions{CTLAPIImage: "other/ctl-api:main"}); err != nil {
		t.Fatalf("second EnsureEnv: %v", err)
	}
	second, err := os.ReadFile(paths.EnvFile)
	if err != nil {
		t.Fatalf("read env second time: %v", err)
	}
	if string(second) != got {
		t.Errorf("EnsureEnv overwrote existing .env")
	}
}

func TestEnsureEnvWritesRawPEMGitHubKey(t *testing.T) {
	tmp := t.TempDir()
	paths := Paths{
		StateDir: filepath.Join(tmp, "state"),
		EnvFile:  filepath.Join(tmp, "state", ".env"),
	}
	if err := EnsureEnv(paths, withAWS(EnvOptions{})); err != nil {
		t.Fatalf("EnsureEnv: %v", err)
	}

	raw, err := os.ReadFile(paths.EnvFile)
	if err != nil {
		t.Fatalf("read env: %v", err)
	}
	const prefix = "GITHUB_APP_KEY=\""
	start := strings.Index(string(raw), prefix)
	if start < 0 {
		t.Fatalf("GITHUB_APP_KEY not written as a quoted value")
	}
	rest := string(raw)[start+len(prefix):]
	end := strings.Index(rest, "\"\n")
	if end < 0 {
		t.Fatalf("GITHUB_APP_KEY quote not closed")
	}
	block, _ := pem.Decode([]byte(rest[:end]))
	if block == nil {
		t.Fatalf("GITHUB_APP_KEY is not a PEM block")
	}
	if _, err := x509.ParsePKCS1PrivateKey(block.Bytes); err != nil {
		t.Fatalf("GITHUB_APP_KEY is not a PKCS1 RSA key: %v", err)
	}
}

func TestEnsureEnvOverridesFromNuonLocalEnv(t *testing.T) {
	tmp := t.TempDir()
	paths := Paths{
		StateDir: filepath.Join(tmp, "state"),
		EnvFile:  filepath.Join(tmp, "state", ".env"),
	}

	// Generate the key at runtime so no PEM header is committed as a literal.
	keyPEM, err := generateThrowawayRSAPEM()
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	t.Setenv("NUON_LOCAL_GITHUB_APP_KEY", strings.ReplaceAll(keyPEM, "\n", `\n`))
	t.Setenv("NUON_LOCAL_GITHUB_APP_ID", "98765")
	t.Setenv("NUON_LOCAL_PHONE_HOME_URL", "https://custom.example.com/runner")
	t.Setenv("NUON_LOCAL_PUBLIC_API_URL", "https://custom.example.com/api")
	t.Setenv("NUON_LOCAL_AWS_ACCOUNT_ID", "123456789012")
	t.Setenv("NUON_LOCAL_AWS_REGION", "us-east-1")
	t.Setenv("NUON_LOCAL_BLOB_STORAGE_BUCKET", "nuon-local-blobs-123456789012-us-east-1")
	t.Setenv("NUON_LOCAL_CFN_TEMPLATE_BUCKET", "nuon-local-cfn-templates-123456789012-us-east-1")
	t.Setenv("NUON_LOCAL_MANAGEMENT_IAM_ROLE_ARN", "arn:aws:iam::123456789012:role/nuon-local-management-us-east-1")

	if err := EnsureEnv(paths, EnvOptions{DisableTailscale: true, ImageVersion: "0.19.1"}); err != nil {
		t.Fatalf("EnsureEnv: %v", err)
	}

	raw, err := os.ReadFile(paths.EnvFile)
	if err != nil {
		t.Fatalf("read env: %v", err)
	}
	got := string(raw)

	wantPEM := "GITHUB_APP_KEY=\"" + keyPEM + "\""
	for _, want := range []string{
		wantPEM,
		"GITHUB_APP_ID=98765",
		"INTEGRATION_GITHUB_INSTALL_ID=1",
		"RUNNER_API_URL=https://custom.example.com/runner",
		"STACK_API_URL=https://custom.example.com/runner",
		"PUBLIC_API_URL=https://custom.example.com/api",
		"MANAGEMENT_ACCOUNT_ID=123456789012",
		"MANAGEMENT_ECR_REGISTRY_ID=123456789012",
		"MANAGEMENT_IAM_ROLE_ARN=arn:aws:iam::123456789012:role/nuon-local-management-us-east-1",
		"AWS_REGION=us-east-1",
		"BLOB_STORAGE_BUCKET=nuon-local-blobs-123456789012-us-east-1",
		"BLOB_STORAGE_REGION=us-east-1",
		"AWS_CLOUDFORMATION_STACK_TEMPLATE_BUCKET=nuon-local-cfn-templates-123456789012-us-east-1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("env missing %q", want)
		}
	}
}

func TestEnsureEnvDefaultsToPublicImagesAtVersion(t *testing.T) {
	tmp := t.TempDir()
	paths := Paths{
		StateDir: filepath.Join(tmp, "state"),
		EnvFile:  filepath.Join(tmp, "state", ".env"),
	}
	if err := EnsureEnv(paths, withAWS(EnvOptions{ImageVersion: "0.19.1318", RunnerImage: "custom/runner:dev"})); err != nil {
		t.Fatalf("EnsureEnv: %v", err)
	}
	raw, err := os.ReadFile(paths.EnvFile)
	if err != nil {
		t.Fatalf("read env: %v", err)
	}
	for _, want := range []string{
		"CTL_API_IMAGE=public.ecr.aws/p7e3r5y0/ctl-api:0.19.1318",
		"DASHBOARD_UI_IMAGE=public.ecr.aws/p7e3r5y0/dashboard-ui:0.19.1318",
		"RUNNER_IMAGE=custom/runner:dev",
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("env missing %q", want)
		}
	}
}

func TestEnsureEnvLeavesImagesUnsetWithoutVersion(t *testing.T) {
	t.Setenv(EnvImageVersion, "")
	tmp := t.TempDir()
	paths := Paths{
		StateDir: filepath.Join(tmp, "state"),
		EnvFile:  filepath.Join(tmp, "state", ".env"),
	}
	opts := withAWS(EnvOptions{})
	opts.ImageVersion = ""
	if err := EnsureEnv(paths, opts); err != nil {
		t.Fatalf("EnsureEnv: %v", err)
	}
	raw, err := os.ReadFile(paths.EnvFile)
	if err != nil {
		t.Fatalf("read env: %v", err)
	}
	for _, key := range []string{"CTL_API_IMAGE", "DASHBOARD_UI_IMAGE", "RUNNER_IMAGE"} {
		if !strings.Contains(string(raw), "# "+key+"=\n") {
			t.Errorf("%s should be left unset so compose uses its :main default", key)
		}
	}
}
