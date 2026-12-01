package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/labels"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	validatorPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/validator"
)

type UpdateInstallConfigRequest struct {
	ApprovalOption          *app.InstallApprovalOption `json:"approval_option"`
	Telemetry               *config.InstallTelemetry   `json:"telemetry,omitempty"`
	Labels                  map[string]string          `json:"labels,omitempty"`
	VPCNestedTemplateURL    *string                    `json:"vpc_nested_template_url,omitempty"`
	RunnerNestedTemplateURL *string                    `json:"runner_nested_template_url,omitempty"`
	CustomNestedStacks      []config.CustomNestedStack `json:"custom_nested_stacks,omitempty"`
	RunnerImageAutoUpdate   *bool                      `json:"runner_image_auto_update,omitempty" extensions:"x-nullable"`
	RunnerImageID           *string                    `json:"runner_image_id,omitempty"`
	ActionTimeout           *time.Duration             `json:"action_timeout,omitempty" swaggertype:"primitive,integer" extensions:"x-nullable"`
	RegistryRetentionMode   *string                    `json:"registry_retention_mode,omitempty" extensions:"x-nullable"`
}

func (c *UpdateInstallConfigRequest) Validate(v *validator.Validate) error {
	if err := v.Struct(c); err != nil {
		return validatorPkg.FormatValidationError(err)
	}
	if err := (helpers.CreateInstallConfigParams{ActionTimeout: c.ActionTimeout}).ValidateActionTimeout(); err != nil {
		return err
	}
	if c.RegistryRetentionMode != nil && *c.RegistryRetentionMode != "" {
		if err := (helpers.CreateInstallConfigParams{RegistryRetentionMode: c.RegistryRetentionMode}).ValidateRegistryRetentionMode(); err != nil {
			return err
		}
	}
	return nil
}

// @ID						UpdateInstallConfig
// @Summary				update an install config
// @Description.markdown	update_install_config.md
// @Tags					installs
// @Param					install_id	path	string	true	"install ID"
// @Param					config_id	path	string	true	"config ID"
// @Accept					json
// @Param					req	body	UpdateInstallConfigRequest	true	"Input"
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				201	{object}	app.InstallConfig
// @Router					/v1/installs/{install_id}/configs/{config_id} [patch]
func (s *service) UpdateInstallConfig(ctx *gin.Context) {
	installID := ctx.Param("install_id")
	configID := ctx.Param("config_id")

	var req UpdateInstallConfigRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	if err := req.Validate(s.v); err != nil {
		ctx.Error(fmt.Errorf("invalid request: %w", err))
		return
	}

	cfg, retentionChanged, err := s.updateInstallConfig(ctx, installID, configID, &req)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to create app: %w", err))
		return
	}
	if retentionChanged {
		if err := s.reconcileInstallEmitters(ctx, installID); err != nil {
			s.l.Warn("unable to reconcile install emitters after retention change", zap.String("install_id", installID), zap.Error(err))
		}
	}

	ctx.JSON(http.StatusCreated, cfg)
}

func (s *service) updateInstallConfig(ctx *gin.Context, installID, configID string, req *UpdateInstallConfigRequest) (*app.InstallConfig, bool, error) {
	if err := helpers.ValidateStackOverrides(req.VPCNestedTemplateURL, req.RunnerNestedTemplateURL, req.CustomNestedStacks); err != nil {
		return nil, false, fmt.Errorf("invalid stack overrides: %w", err)
	}
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return nil, false, err
	}
	if err := s.helpers.CheckStackOverridesURLPolicy(ctx, installID, req.VPCNestedTemplateURL, req.RunnerNestedTemplateURL, req.CustomNestedStacks); err != nil {
		return nil, false, err
	}
	filter := app.InstallConfig{ID: configID, InstallID: installID, OrgID: orgID}

	// Build an explicit update map so GORM doesn't try to reflect into
	// complex nested types (CustomNestedStack contains map fields that
	// cause a panic in GORM's struct-based Updates).
	updates := map[string]interface{}{}
	if req.ApprovalOption != nil {
		updates["approval_option"] = *req.ApprovalOption
	}
	if req.Labels != nil {
		updates["labels"] = labels.Labels(req.Labels)
	}
	if req.VPCNestedTemplateURL != nil {
		updates["vpc_nested_template_url"] = *req.VPCNestedTemplateURL
	}
	if req.RunnerNestedTemplateURL != nil {
		updates["runner_nested_template_url"] = *req.RunnerNestedTemplateURL
	}
	if req.RunnerImageAutoUpdate != nil {
		updates["runner_image_auto_update"] = *req.RunnerImageAutoUpdate
	}
	if req.RunnerImageID != nil {
		updates["runner_image_id"] = *req.RunnerImageID
	}
	if req.ActionTimeout != nil {
		updates["action_timeout"] = *req.ActionTimeout
	}
	if req.CustomNestedStacks != nil {
		// Pre-serialize to JSON so the raw map-based update stores a valid
		// JSON array. Without this, GORM bypasses the serializer:json tag
		// and the pgx driver may produce a bare object instead of an array.
		b, err := json.Marshal(req.CustomNestedStacks)
		if err != nil {
			return nil, false, fmt.Errorf("unable to marshal custom_nested_stacks: %w", err)
		}
		updates["custom_nested_stacks"] = string(b)
	}

	patch := cctx.PatcherFromContext(ctx)
	if req.Telemetry != nil && (req.Telemetry.Enabled != nil || (patch != nil && slices.Contains(patch.SelectFields, "telemetry.enabled"))) {
		updates["telemetry_enabled"] = req.Telemetry.Enabled
	}
	if req.RegistryRetentionMode != nil && *req.RegistryRetentionMode == "" {
		updates["registry_retention_mode"] = nil
	} else if req.RegistryRetentionMode != nil || (patch != nil && slices.Contains(patch.SelectFields, "registry_retention_mode")) {
		updates["registry_retention_mode"] = req.RegistryRetentionMode
	}

	var previousMode *string
	if _, ok := updates["registry_retention_mode"]; ok {
		var existing app.InstallConfig
		if err := s.db.WithContext(ctx).Select("registry_retention_mode").Where(filter).First(&existing).Error; err != nil {
			return nil, false, fmt.Errorf("unable to load install config: %w", err)
		}
		previousMode = existing.RegistryRetentionMode
	}

	if len(updates) > 0 {
		res := s.db.WithContext(ctx).Model(&app.InstallConfig{}).Where(filter).Updates(updates)
		if res.Error != nil {
			return nil, false, fmt.Errorf("unable to patch install config: %w", res.Error)
		}
		if res.RowsAffected != 1 {
			return nil, false, fmt.Errorf("install config not found: %w", gorm.ErrRecordNotFound)
		}
	}
	installConfig := &app.InstallConfig{}
	if err := s.db.WithContext(ctx).Where(filter).First(installConfig).Error; err != nil {
		return nil, false, fmt.Errorf("unable to reload install config: %w", err)
	}
	_, retentionSet := updates["registry_retention_mode"]
	retentionChanged := retentionSet && generics.FromPtrStr(previousMode) != generics.FromPtrStr(installConfig.RegistryRetentionMode)
	return installConfig, retentionChanged, nil
}
