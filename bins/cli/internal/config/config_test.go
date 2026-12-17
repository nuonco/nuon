package config

import (
	"io"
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

func TestBindCobraFlagsRespectsMutuallyExclusiveGroups(t *testing.T) {
	tests := map[string]struct {
		env  map[string]string
		args []string
		want string
	}{
		"explicit primary beats ambient alias": {
			env:  map[string]string{"NUON_ROLE": "acme-default"},
			args: []string{"--operation-role", "acme-deploy"},
			want: "acme-deploy",
		},
		"explicit alias beats ambient primary": {
			env:  map[string]string{"NUON_OPERATION_ROLE": "acme-default"},
			args: []string{"--role", "acme-deploy"},
			want: "acme-deploy",
		},
		"ambient primary beats ambient alias without conflict": {
			env:  map[string]string{"NUON_OPERATION_ROLE": "acme-primary", "NUON_ROLE": "acme-legacy"},
			args: []string{},
			want: "acme-primary",
		},
		"ambient alias binds when group unset": {
			env:  map[string]string{"NUON_ROLE": "acme-legacy"},
			args: []string{},
			want: "acme-legacy",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Setenv("NUON_OPERATION_ROLE", "")
			t.Setenv("NUON_ROLE", "")
			t.Setenv("NUON_ROLE_NAME", "")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			cfgPath := filepath.Join(t.TempDir(), "nuon.yml")
			if err := os.WriteFile(cfgPath, []byte("api_url: https://api.nuon.co\n"), 0o600); err != nil {
				t.Fatalf("write config fixture: %v", err)
			}
			cfg, err := NewConfig(cfgPath)
			if err != nil {
				t.Fatalf("load config: %v", err)
			}

			var role string
			cmd := &cobra.Command{
				Use: "run",
				PreRun: func(cmd *cobra.Command, _ []string) {
					cfg.BindCobraFlags(cmd)
				},
				RunE: func(*cobra.Command, []string) error { return nil },
			}
			// Register the replacement last so the result cannot depend on
			// registration or alphabetical order.
			for _, alias := range []string{"role-name", "role"} {
				cmd.Flags().StringVar(&role, alias, "", "")
				_ = cmd.Flags().MarkDeprecated(alias, "use --operation-role")
			}
			cmd.Flags().StringVar(&role, "operation-role", "", "")
			cmd.MarkFlagsMutuallyExclusive("operation-role", "role", "role-name")
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(tc.args)

			if err := cmd.Execute(); err != nil {
				t.Fatalf("expected execute to succeed, got %v", err)
			}
			if role != tc.want {
				t.Fatalf("role = %q, want %q", role, tc.want)
			}
		})
	}
}

// Ambient values for two distinct mutually exclusive flags (such as
// NUON_ENABLE and NUON_DISABLE) must both bind and fail the group check
// rather than one silently winning by flag name.
func TestBindCobraFlagsLeavesOtherGroupsToCobra(t *testing.T) {
	tests := map[string]struct {
		args    []string
		wantErr bool
	}{
		"two ambient values conflict":          {args: []string{}, wantErr: true},
		"explicit sibling skips ambient alpha": {args: []string{"--zeta"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Setenv("NUON_ALPHA", "true")
			t.Setenv("NUON_ZETA", "true")
			cfgPath := filepath.Join(t.TempDir(), "nuon.yml")
			if err := os.WriteFile(cfgPath, []byte("api_url: https://api.nuon.co\n"), 0o600); err != nil {
				t.Fatalf("write config fixture: %v", err)
			}
			cfg, err := NewConfig(cfgPath)
			if err != nil {
				t.Fatalf("load config: %v", err)
			}

			var alpha, zeta bool
			cmd := &cobra.Command{
				Use:    "toggle",
				PreRun: func(cmd *cobra.Command, _ []string) { cfg.BindCobraFlags(cmd) },
				RunE:   func(*cobra.Command, []string) error { return nil },
			}
			cmd.Flags().BoolVar(&alpha, "alpha", false, "")
			cmd.Flags().BoolVar(&zeta, "zeta", false, "")
			cmd.MarkFlagsMutuallyExclusive("alpha", "zeta")
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(tc.args)

			err = cmd.Execute()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected mutual exclusion error, got alpha=%v zeta=%v", alpha, zeta)
				}
				return
			}
			if err != nil {
				t.Fatalf("expected execute to succeed, got %v", err)
			}
			if alpha || !zeta {
				t.Fatalf("alpha=%v zeta=%v, want only explicit zeta", alpha, zeta)
			}
		})
	}
}
