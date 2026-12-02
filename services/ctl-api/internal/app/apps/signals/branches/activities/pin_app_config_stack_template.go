package activities

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/buildselection"
)

// ErrPinAppConfigStackTemplateNotImplemented is returned until the pin-and-lock path
// is implemented in Phase 3.
var ErrPinAppConfigStackTemplateNotImplemented = errors.New("PinAppConfigStackTemplate not implemented")

type PinAppConfigStackTemplateInput struct {
	AppConfigID     string `json:"app_config_id" validate:"required"`
	StackTemplateID string `json:"stack_template_id" validate:"required"`
}

// PinAppConfigStackTemplate sets AppConfig.StackTemplateID the same way
// buildselection.PinSandbox sets SandboxBuildID: through WithMutableConfig, so a
// locked app config rejects the mutation.
//
// @temporal-gen-v2 activity
// @start-to-close-timeout 1m
func (a *Activities) PinAppConfigStackTemplate(ctx context.Context, input *PinAppConfigStackTemplateInput) error {
	return buildselection.WithMutableConfig(ctx, a.db, input.AppConfigID, func(tx *gorm.DB, cfg *app.AppConfig) error {
		if !cfg.BuildsPinned {
			return nil
		}
		return tx.Model(&app.AppConfig{}).Where(app.AppConfig{ID: cfg.ID}).
			Update("stack_template_id", generics.NewNullString(input.StackTemplateID)).Error
	})
}
