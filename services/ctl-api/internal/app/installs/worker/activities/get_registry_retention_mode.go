package activities

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

type GetRegistryRetentionModeRequest struct {
	InstallID string `validate:"required"`
}

type GetRegistryRetentionModeResponse struct {
	Mode string `json:"mode"`
}

// @temporal-gen-v2 activity
// @max-retries 3
func (a *Activities) GetRegistryRetentionMode(ctx context.Context, req *GetRegistryRetentionModeRequest) (*GetRegistryRetentionModeResponse, error) {
	if req.InstallID == "" {
		return nil, fmt.Errorf("install id is required")
	}
	var install app.Install
	if err := a.db.WithContext(ctx).
		Preload("InstallConfig").
		Where(app.Install{ID: req.InstallID}).
		First(&install).Error; err != nil {
		return nil, fmt.Errorf("unable to get install: %w", err)
	}
	if install.AppConfigID == "" {
		return &GetRegistryRetentionModeResponse{Mode: config.RegistryRetentionModeOff}, nil
	}
	retentionCfg, err := a.getRegistryRetentionConfig(ctx, install.AppConfigID)
	if err != nil {
		return nil, err
	}
	mode, _ := app.ResolveRegistryRetention(install.InstallConfig, retentionCfg, nil)
	return &GetRegistryRetentionModeResponse{Mode: mode}, nil
}

func (a *Activities) getRegistryRetentionConfig(ctx context.Context, appConfigID string) (*app.AppRegistryRetentionConfig, error) {
	var cfgs []app.AppRegistryRetentionConfig
	if err := a.db.WithContext(ctx).
		Where(app.AppRegistryRetentionConfig{AppConfigID: appConfigID}).
		Limit(1).
		Find(&cfgs).Error; err != nil {
		return nil, fmt.Errorf("unable to get registry retention config: %w", err)
	}
	if len(cfgs) == 0 {
		return nil, nil
	}
	return &cfgs[0], nil
}
