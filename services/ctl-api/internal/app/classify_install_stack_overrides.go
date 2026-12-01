package app

// ClassifyInstallStackOverrides reports whether an install's stack configuration
// has overrides that are structural (requiring a per-install render) and, if so,
// names each reason. An override that only becomes a template parameter does not
// block the shared template, so it is never included in reasons.
func ClassifyInstallStackOverrides(install *Install) (structural bool, reasons []string, err error) {
	if install == nil || install.InstallConfig == nil {
		return false, nil, nil
	}

	cfg := install.InstallConfig

	if cfg.VPCNestedTemplateURL != nil {
		reasons = append(reasons, "VPCNestedTemplateURL override requires a per-install template")
	}
	if cfg.RunnerNestedTemplateURL != nil {
		reasons = append(reasons, "RunnerNestedTemplateURL override requires a per-install template")
	}
	if len(cfg.CustomNestedStacks) > 0 {
		reasons = append(reasons, "CustomNestedStacks override requires a per-install template")
	}

	return len(reasons) > 0, reasons, nil
}
