package app

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/config"
)

// These expectations come from the override table in plans/app-branch-stacks.md
// (under Install eligibility): AWSNestedStackParameters, RunnerImageID and
// RunnerImageAutoUpdate are parameter-class and never structural.
// VPCNestedTemplateURL, RunnerNestedTemplateURL and CustomNestedStacks are
// structural, each with its own reason. UIDefinition only affects the
// per-install file, not the template, so it is not in this table and must not
// make an install structural either. A nil InstallConfig (no overrides at all)
// is not structural.
//
// ClassifyInstallStackOverrides is still a stub that always returns
// (false, nil, ErrClassifyInstallStackOverridesNotImplemented), so every case
// here that expects a non-nil error, or expects structural=true, currently
// fails on require.NoError below instead of on the real assertions -- that is
// the expected red-phase failure, not a test bug.

func TestClassifyInstallStackOverrides_NilInstallConfigIsNotStructural(t *testing.T) {
	install := &Install{ID: "inl_acme", InstallConfig: nil}

	structural, reasons, err := ClassifyInstallStackOverrides(install)
	require.NoError(t, err)
	assert.False(t, structural)
	assert.Empty(t, reasons)
}

func TestClassifyInstallStackOverrides_AWSNestedStackParametersIsParameterClass(t *testing.T) {
	install := &Install{
		ID: "inl_acme",
		InstallConfig: &InstallConfig{
			AWSNestedStackParameters: map[string]config.CloudFormationStack{
				"VPC": {Parameters: map[string]string{"CidrBlock": "10.0.0.0/16"}},
			},
		},
	}

	structural, reasons, err := ClassifyInstallStackOverrides(install)
	require.NoError(t, err)
	assert.False(t, structural, "AWSNestedStackParameters only becomes a template parameter, so it must never force a per-install render")
	assert.Empty(t, reasons)
}

func TestClassifyInstallStackOverrides_RunnerImageIDIsParameterClass(t *testing.T) {
	image := "ghcr.io/acme/runner:v1"
	install := &Install{
		ID:            "inl_acme",
		InstallConfig: &InstallConfig{RunnerImageID: &image},
	}

	structural, reasons, err := ClassifyInstallStackOverrides(install)
	require.NoError(t, err)
	assert.False(t, structural)
	assert.Empty(t, reasons)
}

func TestClassifyInstallStackOverrides_RunnerImageAutoUpdateIsParameterClass(t *testing.T) {
	autoUpdate := true
	install := &Install{
		ID:            "inl_acme",
		InstallConfig: &InstallConfig{RunnerImageAutoUpdate: &autoUpdate},
	}

	structural, reasons, err := ClassifyInstallStackOverrides(install)
	require.NoError(t, err)
	assert.False(t, structural)
	assert.Empty(t, reasons)
}

func TestClassifyInstallStackOverrides_UIDefinitionDoesNotAffectTheTemplate(t *testing.T) {
	install := &Install{
		ID: "inl_acme",
		InstallConfig: &InstallConfig{
			UIDefinition: &config.UploadedUIDefinition{},
		},
	}

	structural, reasons, err := ClassifyInstallStackOverrides(install)
	require.NoError(t, err)
	assert.False(t, structural, "UIDefinition is a per-install file override; it does not affect the shared template")
	assert.Empty(t, reasons)
}

func TestClassifyInstallStackOverrides_VPCNestedTemplateURLIsStructural(t *testing.T) {
	url := "https://example.com/vpc.yaml"
	install := &Install{
		ID:            "inl_acme",
		InstallConfig: &InstallConfig{VPCNestedTemplateURL: &url},
	}

	structural, reasons, err := ClassifyInstallStackOverrides(install)
	require.NoError(t, err)
	assert.True(t, structural)
	require.Len(t, reasons, 1)
	assert.Contains(t, reasons[0], "VPCNestedTemplateURL")
}

func TestClassifyInstallStackOverrides_RunnerNestedTemplateURLIsStructural(t *testing.T) {
	url := "https://example.com/runner.yaml"
	install := &Install{
		ID:            "inl_acme",
		InstallConfig: &InstallConfig{RunnerNestedTemplateURL: &url},
	}

	structural, reasons, err := ClassifyInstallStackOverrides(install)
	require.NoError(t, err)
	assert.True(t, structural)
	require.Len(t, reasons, 1)
	assert.Contains(t, reasons[0], "RunnerNestedTemplateURL")
}

func TestClassifyInstallStackOverrides_CustomNestedStacksIsStructural(t *testing.T) {
	install := &Install{
		ID: "inl_acme",
		InstallConfig: &InstallConfig{
			CustomNestedStacks: []config.CustomNestedStack{
				{Name: "acme-custom"},
			},
		},
	}

	structural, reasons, err := ClassifyInstallStackOverrides(install)
	require.NoError(t, err)
	assert.True(t, structural)
	require.Len(t, reasons, 1)
	assert.Contains(t, reasons[0], "CustomNestedStacks")
}

func TestClassifyInstallStackOverrides_MultipleStructuralOverridesEachGetAReason(t *testing.T) {
	vpcURL := "https://example.com/vpc.yaml"
	runnerURL := "https://example.com/runner.yaml"
	install := &Install{
		ID: "inl_acme",
		InstallConfig: &InstallConfig{
			VPCNestedTemplateURL:    &vpcURL,
			RunnerNestedTemplateURL: &runnerURL,
			CustomNestedStacks: []config.CustomNestedStack{
				{Name: "acme-custom"},
			},
		},
	}

	structural, reasons, err := ClassifyInstallStackOverrides(install)
	require.NoError(t, err)
	assert.True(t, structural)
	assert.Len(t, reasons, 3, "every structural override gets its own reason, not just the first one found")
}

func TestClassifyInstallStackOverrides_ParameterClassOverridesAlongsideAStructuralOneDoNotAddReasons(t *testing.T) {
	vpcURL := "https://example.com/vpc.yaml"
	image := "ghcr.io/acme/runner:v1"
	install := &Install{
		ID: "inl_acme",
		InstallConfig: &InstallConfig{
			VPCNestedTemplateURL: &vpcURL,
			RunnerImageID:        &image,
			AWSNestedStackParameters: map[string]config.CloudFormationStack{
				"VPC": {Parameters: map[string]string{"CidrBlock": "10.0.0.0/16"}},
			},
		},
	}

	structural, reasons, err := ClassifyInstallStackOverrides(install)
	require.NoError(t, err)
	assert.True(t, structural)
	require.Len(t, reasons, 1, "only the structural VPCNestedTemplateURL override should produce a reason")
	assert.Contains(t, reasons[0], "VPCNestedTemplateURL")
}
