package installs

// isConfigManaged reports whether an install's managed_by value means its config is
// synced from a file, either by the CLI or from git.
func isConfigManaged(managedBy string) bool {
	return managedBy == ManagedByNuonCLIConfig || managedBy == ManagedByNuonGitConfig
}

// shouldSkipInstallSync reports whether sync should skip an install that is not
// managed by a config file.
func shouldSkipInstallSync(managedBy string) bool {
	return !isConfigManaged(managedBy)
}

// nextManagedBy computes the managed_by value after a toggle. Enable wins over disable.
// Without flags, config-managed installs switch to dashboard and others switch to CLI.
func nextManagedBy(current string, enable, disable bool) (string, error) {
	switch {
	case enable:
		if isConfigManaged(current) {
			return current, nil
		}
		return ManagedByNuonCLIConfig, nil
	case disable:
		return ManagedByNuonDashboard, nil
	case isConfigManaged(current):
		return ManagedByNuonDashboard, nil
	default:
		return ManagedByNuonCLIConfig, nil
	}
}
