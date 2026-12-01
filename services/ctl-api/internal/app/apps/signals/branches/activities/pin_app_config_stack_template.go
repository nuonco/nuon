package activities

import (
	"context"
	"errors"
)

// ErrPinAppConfigStackTemplateNotImplemented is returned until the pin-and-lock path
// is implemented in Phase 3.
var ErrPinAppConfigStackTemplateNotImplemented = errors.New("PinAppConfigStackTemplate not implemented")

type PinAppConfigStackTemplateInput struct {
	AppConfigID     string `json:"app_config_id" validate:"required"`
	StackTemplateID string `json:"stack_template_id" validate:"required"`
}

// @temporal-gen-v2 activity
// @start-to-close-timeout 1m
func (a *Activities) PinAppConfigStackTemplate(ctx context.Context, input *PinAppConfigStackTemplateInput) error {
	return ErrPinAppConfigStackTemplateNotImplemented
}
