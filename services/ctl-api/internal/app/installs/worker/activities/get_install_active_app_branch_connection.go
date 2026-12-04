package activities

import (
	"context"

	"github.com/pkg/errors"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

type GetInstallActiveAppBranchConnectionRequest struct {
	InstallID string `json:"install_id" validate:"required"`
}

// @temporal-gen-v2 activity
// @by-field InstallID
func (a *Activities) GetInstallActiveAppBranchConnection(ctx context.Context, req GetInstallActiveAppBranchConnectionRequest) (*app.InstallAppBranchConnection, error) {
	var connection app.InstallAppBranchConnection
	err := a.db.WithContext(ctx).
		Where(app.InstallAppBranchConnection{InstallID: req.InstallID, Active: true}).
		Order("created_at DESC, id DESC").
		First(&connection).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrap(err, "unable to get active app branch connection")
	}

	return &connection, nil
}
