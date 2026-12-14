package sso

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProfileSSOStartURL(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config")
	content := `
[default]
region = us-west-2

[profile legacy-sso]
sso_start_url = https://acme.awsapps.com/start
sso_region = us-east-2

[sso-session acme]
sso_start_url = https://session.awsapps.com/start
sso_region = us-west-2

[profile modern-sso]
sso_session = acme
sso_account_id = 123456789012
`
	if err := os.WriteFile(cfgPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cases := []struct {
		profile string
		want    string
	}{
		{"default", ""},
		{"legacy-sso", "https://acme.awsapps.com/start"},
		{"modern-sso", "https://session.awsapps.com/start"},
		{"missing", ""},
	}
	for _, tc := range cases {
		got, err := profileSSOStartURL(cfgPath, tc.profile)
		if err != nil {
			t.Fatalf("profileSSOStartURL(%q): %v", tc.profile, err)
		}
		if got != tc.want {
			t.Errorf("profileSSOStartURL(%q) = %q, want %q", tc.profile, got, tc.want)
		}
	}
}

func TestHasValidToken(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	startURL := "https://acme.awsapps.com/start"

	if hasValidToken(dir, startURL, now) {
		t.Fatal("expected false for empty cache dir")
	}

	expired, _ := json.Marshal(cacheEntry{StartURL: startURL, ExpiresAt: now.Add(-time.Minute)})
	if err := os.WriteFile(filepath.Join(dir, "expired.json"), expired, 0o600); err != nil {
		t.Fatalf("write expired: %v", err)
	}
	if hasValidToken(dir, startURL, now) {
		t.Fatal("expected false for expired token")
	}

	valid, _ := json.Marshal(cacheEntry{StartURL: startURL, ExpiresAt: now.Add(time.Hour)})
	if err := os.WriteFile(filepath.Join(dir, "valid.json"), valid, 0o600); err != nil {
		t.Fatalf("write valid: %v", err)
	}
	if !hasValidToken(dir, startURL, now) {
		t.Fatal("expected true for valid token")
	}
}
