package app

import "errors"

// ErrClassifyInstallStackOverridesNotImplemented is returned until the classifier
// is implemented.
var ErrClassifyInstallStackOverridesNotImplemented = errors.New("ClassifyInstallStackOverrides not implemented")

// ClassifyInstallStackOverrides reports whether an install's stack configuration
// has overrides that are structural (requiring a per-install render) and, if so,
// names each reason. An override that only becomes a template parameter does not
// block the shared template, so it is never included in reasons.
func ClassifyInstallStackOverrides(install *Install) (structural bool, reasons []string, err error) {
	return false, nil, ErrClassifyInstallStackOverridesNotImplemented
}
