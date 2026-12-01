package activities

import (
	"context"
	"errors"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// ErrGetInstallActiveAppBranchConnectionNotImplemented is returned until the lookup
// is implemented in Phase 3. It is distinct from the "no active connection" case,
// which is a nil result with a nil error once implemented.
var ErrGetInstallActiveAppBranchConnectionNotImplemented = errors.New("GetInstallActiveAppBranchConnection not implemented")

type GetInstallActiveAppBranchConnectionRequest struct {
	InstallID string `json:"install_id" validate:"required"`
}

// @temporal-gen-v2 activity
// @by-field InstallID
func (a *Activities) GetInstallActiveAppBranchConnection(ctx context.Context, req GetInstallActiveAppBranchConnectionRequest) (*app.InstallAppBranchConnection, error) {
	return nil, ErrGetInstallActiveAppBranchConnectionNotImplemented
}
