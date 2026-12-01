// Package shared renders the parametrized Install Stack template shared across every
// install tracking an App Branch on a given app version, and resolves the parameter
// values a given install substitutes into it.
//
// This package stays free of Temporal worker imports: it is called from both the
// app-branch build workflow (rendering) and the install workflow (parameter
// resolution), and neither caller should pull in the other's worker package.
package shared

import (
	"errors"
	"net/http"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/stacks"
)

var (
	ErrRenderAppStackTemplateNotImplemented = errors.New("RenderAppStackTemplate not implemented")
	ErrInstallParameterValuesNotImplemented = errors.New("InstallParameterValues not implemented")
)

// Input is everything RenderAppStackTemplate needs to render one app version's shared
// template, or to decide it cannot be shared. It carries no install: the template is
// rendered during the App Branch run, before and independent of any install, so
// whether it can be shared depends on the app config alone.
type Input struct {
	AppConfig      *app.AppConfig    `validate:"required"`
	AppBranchRunID string            `validate:"required"`
	Platform       app.CloudPlatform `validate:"required"`

	// PhoneHomeAuthActive reports whether phone-home auth is active for the platform.
	// Without it the runner cannot fetch its token, and the runner token is never
	// allowed in the shared template, so the render skips.
	PhoneHomeAuthActive bool

	// RunnerContainerImageTag is the ctl-api default runner image tag, used when the
	// runner config does not pin one.
	RunnerContainerImageTag string

	// TemplateFetchClient fetches the VPC, runner and custom nested templates. Nil
	// uses the default vendor template fetch client.
	TemplateFetchClient *http.Client
}

// Result is the outcome of rendering, or declining to render, one app version's
// shared template. When SkipReason is set, every other field except Platform is empty.
type Result struct {
	Platform app.CloudPlatform

	// Contents and Checksum hold the CloudFormation template.
	Contents []byte
	Checksum string

	// TerraformContents and TerraformChecksum hold the tfvars envelope for the fixed
	// AWS Terraform module.
	TerraformContents []byte
	TerraformChecksum string

	Parameters []app.AppStackTemplateParameter

	SkipReason string
}

// RenderAppStackTemplate renders the shared, parametrized Install Stack template for
// one app version, or returns a Result with SkipReason set when the config cannot be
// shared. Shared templates are AWS only: every other platform returns a skip naming
// the platform. The result never contains install-specific values.
func RenderAppStackTemplate(input *Input) (*Result, error) {
	return nil, ErrRenderAppStackTemplateNotImplemented
}

// InstallParameterValues resolves the values an install substitutes into a shared
// template's Parameters. inp is the same input a per-install render of this install
// receives, with install stack overrides already applied. The returned map is keyed
// by parameter name and covers every parameter without a default, plus every
// parameter whose install value differs from its default. Overriding a nested stack
// parameter the shared template does not declare is an error.
func InstallParameterValues(inp *stacks.TemplateInput, template *app.AppStackTemplate) (map[string]string, error) {
	return nil, ErrInstallParameterValuesNotImplemented
}
