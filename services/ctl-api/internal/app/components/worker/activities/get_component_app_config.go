package activities

import (
	"context"
	"errors"
	"fmt"

	"go.temporal.io/sdk/temporal"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

const ComponentNotFoundErrType = "ComponentNotFound"

type GetComponentAppConfigRequest struct {
	ComponentID string `validate:"required"`
}

// @temporal-gen-v2 activity
// @by-field ComponentID
func (a *Activities) GetComponentAppConfig(ctx context.Context, req *GetComponentAppConfigRequest) (*app.AppConfig, error) {
	cmp, err := a.helpers.GetComponent(ctx, req.ComponentID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, temporal.NewNonRetryableApplicationError("component not found", ComponentNotFoundErrType, err)
		}
		return nil, fmt.Errorf("unable to get component: %w", err)
	}

	appCfg, err := a.appsHelpers.GetLatestActiveAppConfig(ctx, cmp.AppID)
	if err != nil {
		return nil, fmt.Errorf("unable to get app config for component: %w", err)
	}

	return appCfg, nil
}
