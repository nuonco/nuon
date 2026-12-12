package installs

import "testing"

func TestShouldSkipInstallSync(t *testing.T) {
	tests := []struct {
		name      string
		managedBy string
		want      bool
	}{
		{name: "git_managed_is_synced", managedBy: "nuon/git/install-config", want: false},
		{name: "cli_managed_is_synced", managedBy: "nuon/cli/install-config", want: false},
		{name: "dashboard_managed_is_skipped", managedBy: "nuon/dashboard", want: true},
		{name: "empty_is_skipped", managedBy: "", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shouldSkipInstallSync(tt.managedBy); got != tt.want {
				t.Errorf("shouldSkipInstallSync(%q) = %v, want %v", tt.managedBy, got, tt.want)
			}
		})
	}
}

func TestNextManagedBy(t *testing.T) {
	tests := []struct {
		name    string
		current string
		enable  bool
		disable bool
		want    string
		wantErr bool
	}{
		{name: "enable_from_dashboard", current: "nuon/dashboard", enable: true, want: "nuon/cli/install-config"},
		{name: "disable_from_cli", current: "nuon/cli/install-config", disable: true, want: "nuon/dashboard"},
		{name: "disable_from_git", current: "nuon/git/install-config", disable: true, want: "nuon/dashboard"},
		{name: "enable_when_git_managed", current: "nuon/git/install-config", enable: true, want: "nuon/git/install-config"},
		{name: "enable_when_cli_managed", current: "nuon/cli/install-config", enable: true, want: "nuon/cli/install-config"},
		{name: "toggle_without_flags_from_cli", current: "nuon/cli/install-config", want: "nuon/dashboard"},
		{name: "toggle_without_flags_from_git", current: "nuon/git/install-config", want: "nuon/dashboard"},
		{name: "toggle_without_flags_from_dashboard", current: "nuon/dashboard", want: "nuon/cli/install-config"},
		{name: "both_flags_set", current: "nuon/dashboard", enable: true, disable: true, want: "nuon/cli/install-config"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := nextManagedBy(tt.current, tt.enable, tt.disable)
			if (err != nil) != tt.wantErr {
				t.Fatalf("nextManagedBy(%q, %v, %v) error = %v, wantErr %v", tt.current, tt.enable, tt.disable, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("nextManagedBy(%q, %v, %v) = %q, want %q", tt.current, tt.enable, tt.disable, got, tt.want)
			}
		})
	}
}
