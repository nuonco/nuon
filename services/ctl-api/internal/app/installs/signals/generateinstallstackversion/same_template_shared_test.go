package generateinstallstackversion

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// These exercise SameTemplate's existing signature (contents + *InstallStackVersion
// on each side) against the plan's shared-template duplicate rules, using the
// AppStackTemplateID/ParameterValues fields Phase 1 added to InstallStackVersion.
// SameTemplate does not look at either field today (see same_template.go): it only
// compares AWSStackParameters and canonicalized Contents.

// sharedTemplateContents is a stand-in for the parametrized shared template's
// contents: identical on both sides below, since a shared template's bytes never
// change between installs that use it — only ParameterValues does.
var sharedTemplateContents = []byte(`{"AWSTemplateFormatVersion":"2010-09-09","Resources":{}}`)

// TestSameTemplate_SameAppStackTemplateIDAndParameterValuesIsDuplicate verifies that
// two stack versions generated from the same shared AppStackTemplate, with identical
// ParameterValues, are a duplicate. Passes today, since identical Contents and no
// AWSStackParameters already satisfy SameTemplate's existing comparison — recorded
// here as a guard so an implementer touching SameTemplate for the shared-template
// rules cannot silently break this case.
func TestSameTemplate_SameAppStackTemplateIDAndParameterValuesIsDuplicate(t *testing.T) {
	active := &app.InstallStackVersion{
		ID:                 "istactive",
		AppStackTemplateID: "astmpl1",
		ParameterValues:    map[string]string{"InstallID": "inst1", "RunnerID": "run1"},
	}
	next := &app.InstallStackVersion{
		ID:                 "istnext",
		AppStackTemplateID: "astmpl1",
		ParameterValues:    map[string]string{"InstallID": "inst1", "RunnerID": "run1"},
	}

	assert.True(t, SameTemplate(sharedTemplateContents, next, sharedTemplateContents, active),
		"same AppStackTemplateID + same ParameterValues must be a duplicate")
}

// TestSameTemplate_SameAppStackTemplateIDDifferentParameterValuesIsNotDuplicate
// verifies that two versions sharing a template but substituting different
// parameter values (e.g. a different RunnerImageID override) are not duplicates:
// the deployed stack would actually differ even though the shared template's bytes
// are identical on both sides. Fails today because SameTemplate never looks at
// ParameterValues, only at Contents and AWSStackParameters, so identical Contents
// with differing ParameterValues still compares as a duplicate.
func TestSameTemplate_SameAppStackTemplateIDDifferentParameterValuesIsNotDuplicate(t *testing.T) {
	active := &app.InstallStackVersion{
		ID:                 "istactive",
		AppStackTemplateID: "astmpl1",
		ParameterValues:    map[string]string{"InstallID": "inst1", "RunnerID": "run1"},
	}
	next := &app.InstallStackVersion{
		ID:                 "istnext",
		AppStackTemplateID: "astmpl1",
		ParameterValues:    map[string]string{"InstallID": "inst1", "RunnerID": "run2"},
	}

	assert.False(t, SameTemplate(sharedTemplateContents, next, sharedTemplateContents, active),
		"different ParameterValues under the same AppStackTemplateID must not be treated as a duplicate")
}

// TestSameTemplate_SharedVersusPerInstallVersionIsNotDuplicate verifies that a
// shared-template version (AppStackTemplateID set) is never considered a duplicate
// of a per-install-rendered version (AppStackTemplateID empty), even when their
// Contents happen to be byte-identical: they were produced by two different code
// paths, and the plan's duplicate check is meant to compare within one path, not
// across them. SameTemplate does not look at AppStackTemplateID at all today, so two
// versions with identical Contents (as built below) come back as a duplicate, and
// this fails.
func TestSameTemplate_SharedVersusPerInstallVersionIsNotDuplicate(t *testing.T) {
	shared := &app.InstallStackVersion{
		ID:                 "istshared",
		AppStackTemplateID: "astmpl1",
		ParameterValues:    map[string]string{"InstallID": "inst1"},
	}
	perInstall := &app.InstallStackVersion{
		ID: "istperinstall",
	}

	assert.False(t, SameTemplate(sharedTemplateContents, shared, sharedTemplateContents, perInstall),
		"a shared-template version must never be reported as a duplicate of a per-install version")
}
