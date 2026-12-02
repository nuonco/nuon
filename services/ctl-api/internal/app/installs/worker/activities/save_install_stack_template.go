package activities

import (
	"context"

	"github.com/pkg/errors"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

type SaveInstallStackVersionTemplateRequest struct {
	ID                 string            `validate:"required"`
	Template           []byte            `validate:"required"`
	Checksum           string            `validate:"required"`
	AWSStackParameters map[string]string `temporaljson:"aws_stack_parameters,omitempty"`
	AppStackTemplateID string            `temporaljson:"app_stack_template_id,omitempty"`
	ParameterValues    map[string]string `temporaljson:"parameter_values,omitempty"`

	// TemplateURL overrides the version's template URL with the shared
	// AppStackTemplate's own URL, since the shared path never uploads a
	// per-install template for CreateInstallStackVersion to point at. Empty
	// for a per-install render, which already set TemplateURL at creation.
	TemplateURL string `temporaljson:"template_url,omitempty"`

	// QuickLinkURL replaces the quick-create link built at creation, which
	// points at the per-install key. Set together with TemplateURL.
	QuickLinkURL string `temporaljson:"quick_link_url,omitempty"`
}

// @temporal-gen-v2 activity
func (a *Activities) SaveInstallStackVersionTemplate(ctx context.Context, req *SaveInstallStackVersionTemplateRequest) error {
	obj := &app.InstallStackVersion{
		ID: req.ID,
	}

	columns := []string{"Contents", "AWSStackParameters"}
	updates := app.InstallStackVersion{
		Contents:           req.Template,
		AWSStackParameters: req.AWSStackParameters,
	}
	if req.AppStackTemplateID != "" {
		columns = append(columns, "AppStackTemplateID", "ParameterValues")
		updates.AppStackTemplateID = req.AppStackTemplateID
		updates.ParameterValues = req.ParameterValues
	}
	if req.TemplateURL != "" {
		columns = append(columns, "TemplateURL")
		updates.TemplateURL = req.TemplateURL
	}
	if req.QuickLinkURL != "" {
		columns = append(columns, "QuickLinkURL")
		updates.QuickLinkURL = req.QuickLinkURL
	}

	res := a.db.WithContext(ctx).
		Model(&obj).Select(columns).Updates(updates)

	if res.Error != nil {
		return errors.Wrap(res.Error, "unable to update stack version")
	}
	if res.RowsAffected != 1 {
		return errors.Wrap(gorm.ErrRecordNotFound, "cloudformation stack not found")
	}

	return nil
}
