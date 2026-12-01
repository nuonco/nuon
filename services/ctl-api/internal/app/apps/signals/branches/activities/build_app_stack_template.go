package activities

import (
	"context"
	"errors"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// ErrBuildAppStackTemplateNotImplemented is returned until the stack template render,
// create and upload flow is implemented in Phase 3.
var ErrBuildAppStackTemplateNotImplemented = errors.New("BuildAppStackTemplate not implemented")

type BuildAppStackTemplateInput struct {
	RunID       string `json:"run_id" validate:"required"`
	AppConfigID string `json:"app_config_id" validate:"required"`
}

type BuildAppStackTemplateOutput struct {
	StackTemplateID string            `json:"stack_template_id,omitempty"`
	Status          app.Status        `json:"status,omitempty"`
	Platform        app.CloudPlatform `json:"platform,omitempty"`
	SkipReason      string            `json:"skip_reason,omitempty"`
	DownloadURL     string            `json:"download_url,omitempty"`
	Checksum        string            `json:"checksum,omitempty"`
}

// @temporal-gen-v2 activity
// @start-to-close-timeout 15m
func (a *Activities) BuildAppStackTemplate(ctx context.Context, input *BuildAppStackTemplateInput) (*BuildAppStackTemplateOutput, error) {
	return nil, ErrBuildAppStackTemplateNotImplemented
}
