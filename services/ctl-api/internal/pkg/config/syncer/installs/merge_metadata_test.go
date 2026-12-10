package installs

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestSyncInstall_MergesMetadata(t *testing.T) {
	str := func(s string) *string { return &s }

	existing := pgtype.Hstore{
		"managed_by":          str("nuon/dashboard"),
		"previous_managed_by": str("nuon/cli/install-config"),
	}

	got := mergeManagedBy(existing)

	if v, ok := got["managed_by"]; !ok || v == nil || *v != ManagedByGitInstallConfig {
		t.Fatalf("managed_by = %v, want %q", got["managed_by"], ManagedByGitInstallConfig)
	}
	if v, ok := got["previous_managed_by"]; !ok || v == nil || *v != "nuon/cli/install-config" {
		t.Fatalf("previous_managed_by = %v, want nuon/cli/install-config (must be kept)", got["previous_managed_by"])
	}
}
