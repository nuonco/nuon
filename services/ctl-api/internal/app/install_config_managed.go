package app

import (
	dbgenerics "github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/generics"
)

const (
	ManagedByGit       = "nuon/git/install-config"
	ManagedByCLI       = "nuon/cli/install-config"
	ManagedByDashboard = "nuon/dashboard"
)

// IsConfigManaged reports whether the install's config is owned by git or the CLI.
func IsConfigManaged(install *Install) bool {
	if install == nil {
		return false
	}

	managedBy := dbgenerics.HstoreValue(install.Metadata, "managed_by")
	return managedBy == ManagedByGit || managedBy == ManagedByCLI
}
