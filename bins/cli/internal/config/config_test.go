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
			cmd.Flags().StringVar(&role, "operation-role", "", "")
			cmd.Flags().StringVar(&role, "role", "", "")
			cmd.Flags().StringVar(&role, "role-name", "", "")
			cmd.MarkFlagsMutuallyExclusive("operation-role", "role", "role-name")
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
