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
	rr, err := a.loadRegistryRetention(ctx, req.InstallID)
	if err != nil {
		return nil, err
	}
	return &GetRegistryRetentionModeResponse{Mode: rr.mode}, nil
}

type registryRetention struct {
	install      app.Install
	config       *app.AppRegistryRetentionConfig
	mode         string
	defaultCount int
	noAppConfig  bool
}

func (a *Activities) loadRegistryRetention(ctx context.Context, installID string) (*registryRetention, error) {
	if installID == "" {
		return nil, fmt.Errorf("install id is required")
	}
	rr := &registryRetention{}
	if err := a.db.WithContext(ctx).
		Preload("InstallConfig").
		Where(app.Install{ID: installID}).
		First(&rr.install).Error; err != nil {
		return nil, fmt.Errorf("unable to get install: %w", err)
	}
	if rr.install.AppConfigID == "" {
		rr.mode = config.RegistryRetentionModeOff
		rr.noAppConfig = true
		return rr, nil
	}

	var cfgs []app.AppRegistryRetentionConfig
	if err := a.db.WithContext(ctx).
		Where(app.AppRegistryRetentionConfig{AppConfigID: rr.install.AppConfigID}).
		Limit(1).
		Find(&cfgs).Error; err != nil {
		return nil, fmt.Errorf("unable to get registry retention config: %w", err)
	}
	if len(cfgs) > 0 {
		rr.config = &cfgs[0]
	}
	rr.mode, rr.defaultCount = app.ResolveRegistryRetention(rr.install.InstallConfig, rr.config, nil)
	return rr, nil
}
