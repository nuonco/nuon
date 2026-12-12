package app

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestManagedByConstants(t *testing.T) {
	cases := map[string]struct {
		got  string
		want string
	}{
		"git":       {got: ManagedByGit, want: "nuon/git/install-config"},
		"cli":       {got: ManagedByCLI, want: "nuon/cli/install-config"},
		"dashboard": {got: ManagedByDashboard, want: "nuon/dashboard"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

func TestIsConfigManaged(t *testing.T) {
	gitValue := "nuon/git/install-config"
	cliValue := "nuon/cli/install-config"
	dashboardValue := "nuon/dashboard"
	emptyValue := ""

	cases := map[string]struct {
		install *Install
		want    bool
	}{
		"git_value":       {install: &Install{Metadata: pgtype.Hstore{"managed_by": &gitValue}}, want: true},
		"cli_value":       {install: &Install{Metadata: pgtype.Hstore{"managed_by": &cliValue}}, want: true},
		"dashboard_value": {install: &Install{Metadata: pgtype.Hstore{"managed_by": &dashboardValue}}, want: false},
		"empty_value":     {install: &Install{Metadata: pgtype.Hstore{"managed_by": &emptyValue}}, want: false},
		"nil_metadata":    {install: &Install{}, want: false},
		"nil_install":     {install: nil, want: false},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := IsConfigManaged(tc.install); got != tc.want {
				t.Errorf("IsConfigManaged() = %v, want %v", got, tc.want)
			}
		})
	}
}
