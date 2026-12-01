package activities

import (
	"context"
	"errors"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// ErrGetAppStackTemplateByIDNotImplemented is returned until the lookup is
// implemented in Phase 3.
var ErrGetAppStackTemplateByIDNotImplemented = errors.New("GetAppStackTemplateByID not implemented")

type GetAppStackTemplateByIDRequest struct {
	ID string `json:"id" validate:"required"`
}

// @temporal-gen-v2 activity
// @by-field ID
func (a *Activities) GetAppStackTemplateByID(ctx context.Context, req GetAppStackTemplateByIDRequest) (*app.AppStackTemplate, error) {
	return nil, ErrGetAppStackTemplateByIDNotImplemented
}
