package app

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestManagedByConstants_Values(t *testing.T) {
	if ManagedByGit != "nuon/git/install-config" {
		t.Errorf("ManagedByGit = %q, want %q", ManagedByGit, "nuon/git/install-config")
	}
	if ManagedByCLI != "nuon/cli/install-config" {
		t.Errorf("ManagedByCLI = %q, want %q", ManagedByCLI, "nuon/cli/install-config")
	}
	if ManagedByDashboard != "nuon/dashboard" {
		t.Errorf("ManagedByDashboard = %q, want %q", ManagedByDashboard, "nuon/dashboard")
	}
}

func TestIsConfigManaged_GitValue(t *testing.T) {
	value := "nuon/git/install-config"
	install := &Install{Metadata: pgtype.Hstore{"managed_by": &value}}

	if !IsConfigManaged(install) {
		t.Fatalf("IsConfigManaged() = false for managed_by=%q, want true", value)
	}
}

func TestIsConfigManaged_CLIValue(t *testing.T) {
	value := "nuon/cli/install-config"
	install := &Install{Metadata: pgtype.Hstore{"managed_by": &value}}

	if !IsConfigManaged(install) {
		t.Fatalf("IsConfigManaged() = false for managed_by=%q, want true", value)
	}
}

func TestIsConfigManaged_DashboardAndEmpty(t *testing.T) {
	dashboard := "nuon/dashboard"
	empty := ""

	cases := map[string]*Install{
		"dashboard value": {Metadata: pgtype.Hstore{"managed_by": &dashboard}},
		"empty value":     {Metadata: pgtype.Hstore{"managed_by": &empty}},
		"nil metadata":    {},
	}

	for name, install := range cases {
		if IsConfigManaged(install) {
			t.Errorf("%s: IsConfigManaged() = true, want false", name)
		}
	}

	if IsConfigManaged(nil) {
		t.Errorf("nil install: IsConfigManaged() = true, want false")
	}
}
