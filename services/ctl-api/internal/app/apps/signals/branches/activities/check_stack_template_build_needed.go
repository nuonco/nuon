package activities

import (
	"context"
	"errors"
)

// ErrCheckStackTemplateBuildNeededNotImplemented is returned until the shared stack
// template reuse check is implemented in Phase 3.
var ErrCheckStackTemplateBuildNeededNotImplemented = errors.New("CheckStackTemplateBuildNeeded not implemented")

type CheckStackTemplateBuildNeededInput struct {
	NewAppConfigID string `json:"new_app_config_id" validate:"required"`
	OldAppConfigID string `json:"old_app_config_id"`
	RunID          string `json:"run_id"`
	Force          bool   `json:"force"`
}

type CheckStackTemplateBuildNeededOutput struct {
	NeedsBuild              bool   `json:"needs_build"`
	ExistingStackTemplateID string `json:"existing_stack_template_id,omitempty"`
	ChangeReason            string `json:"change_reason,omitempty"`
}

// @temporal-gen-v2 activity
// @start-to-close-timeout 5m
func (a *Activities) CheckStackTemplateBuildNeeded(ctx context.Context, input *CheckStackTemplateBuildNeededInput) (*CheckStackTemplateBuildNeededOutput, error) {
	return nil, ErrCheckStackTemplateBuildNeededNotImplemented
}
