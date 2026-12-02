package activities

import (
	"context"

	"github.com/pkg/errors"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

type GetAppStackTemplateByIDRequest struct {
	ID string `json:"id" validate:"required"`
}

// @temporal-gen-v2 activity
// @by-field ID
func (a *Activities) GetAppStackTemplateByID(ctx context.Context, req GetAppStackTemplateByIDRequest) (*app.AppStackTemplate, error) {
	var template app.AppStackTemplate
	if err := a.db.WithContext(ctx).First(&template, "id = ?", req.ID).Error; err != nil {
		return nil, errors.Wrap(err, "unable to get app stack template")
	}

	return &template, nil
}
