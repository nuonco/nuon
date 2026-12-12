package installs

import "testing"

func TestIsConfigManaged(t *testing.T) {
	tests := []struct {
		name      string
		managedBy string
		want      bool
	}{
		{name: "cli_value", managedBy: "nuon/cli/install-config", want: true},
		{name: "git_value", managedBy: "nuon/git/install-config", want: true},
		{name: "dashboard_value", managedBy: "nuon/dashboard", want: false},
		{name: "empty_value", managedBy: "", want: false},
		{name: "unknown_value", managedBy: "nuon/something/else", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isConfigManaged(tt.managedBy); got != tt.want {
				t.Errorf("isConfigManaged(%q) = %v, want %v", tt.managedBy, got, tt.want)
			}
		})
	}
}

func TestManagedByConstants(t *testing.T) {
	tests := []struct {
		name    string
		got     string
		wantLit string
	}{
		{name: "cli_config", got: ManagedByNuonCLIConfig, wantLit: "nuon/cli/install-config"},
		{name: "dashboard", got: ManagedByNuonDashboard, wantLit: "nuon/dashboard"},
		{name: "git_config", got: ManagedByNuonGitConfig, wantLit: "nuon/git/install-config"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.wantLit {
				t.Errorf("constant = %q, want %q", tt.got, tt.wantLit)
			}
		})
	}
}
