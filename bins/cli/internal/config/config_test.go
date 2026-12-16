package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
)

func TestNewConfigLoadsInstallID(t *testing.T) {
	t.Setenv("NUON_INSTALL_ID", "inst_123")
	cfgPath := filepath.Join(t.TempDir(), "nuon.yml")
	if err := os.WriteFile(cfgPath, []byte("api_url: https://api.nuon.co\n"), 0o600); err != nil {
		t.Fatalf("expected to write config fixture: %v", err)
	}

	cfg, err := NewConfig(cfgPath)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if cfg.InstallID != "inst_123" {
		t.Fatalf("expected InstallID to be %q, got %q", "inst_123", cfg.InstallID)
	}
}

func TestBindCobraFlagsSkipsExplicitOnlyFlags(t *testing.T) {
	t.Setenv("NUON_YES", "true")
	t.Setenv("NUON_APP_ID", "app-from-env")
	cfgPath := filepath.Join(t.TempDir(), "nuon.yml")
	if err := os.WriteFile(cfgPath, []byte("app_id: app-from-file\ninstall_id: inst-from-file\nyes: true\n"), 0o600); err != nil {
		t.Fatalf("write config fixture: %v", err)
	}

	cfg, err := NewConfig(cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	var yes bool
	var appID, installID string
	cmd := &cobra.Command{Use: "test"}
	cmd.Flags().BoolVar(&yes, "yes", false, "")
	cmd.Flags().StringVar(&appID, "app-id", "", "")
	cmd.Flags().StringVar(&installID, "install-id", "", "")
	MarkFlagExplicit(cmd, "yes", "app-id")

	cfg.BindCobraFlags(cmd)

	if yes || cmd.Flags().Changed("yes") {
		t.Fatalf("expected explicit-only --yes to remain false/unchanged, got yes=%v changed=%v", yes, cmd.Flags().Changed("yes"))
	}
	if appID != "" || cmd.Flags().Changed("app-id") {
		t.Fatalf("expected explicit-only --app-id to remain empty/unchanged, got %q changed=%v", appID, cmd.Flags().Changed("app-id"))
	}
	if installID != "inst-from-file" || !cmd.Flags().Changed("install-id") {
		t.Fatalf("expected normal --install-id to bind from config, got %q changed=%v", installID, cmd.Flags().Changed("install-id"))
	}
}
