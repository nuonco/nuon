package activities

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// ErrCheckStackTemplateBuildNeededNotImplemented is returned until the shared stack
// template reuse check is implemented in Phase 3.
var ErrCheckStackTemplateBuildNeededNotImplemented = errors.New("CheckStackTemplateBuildNeeded not implemented")

type CheckStackTemplateBuildNeededInput struct {
	NewAppConfigID string `json:"new_app_config_id" validate:"required"`
	OldAppConfigID string `json:"old_app_config_id"`
	RunID          string `json:"run_id"`
	Force          bool   `json:"force"`
}

type CheckStackTemplateBuildNeededOutput struct {
	NeedsBuild              bool   `json:"needs_build"`
	ExistingStackTemplateID string `json:"existing_stack_template_id,omitempty"`
	ChangeReason            string `json:"change_reason,omitempty"`
}

const stackTemplateRendererVersion = "v2"

// stackInputFields is the subset of an AppConfig that affects whether the
// rendered shared stack template changes: permissions, break glass, secrets,
// stack config (nested stack URLs/params), the runner type/platform, the
// phone-home script URL, and the renderer version. Any other config change
// (components, actions, readme, ...) never changes the template, so
// CheckStackTemplateBuildNeeded ignores AppConfig.Checksum, which covers the
// whole config.
type stackInputFields struct {
	RendererVersion    string                   `json:"renderer_version"`
	Permissions        app.AppPermissionsConfig `json:"permissions"`
	BreakGlass         app.AppBreakGlassConfig  `json:"break_glass"`
	Secrets            app.AppSecretsConfig     `json:"secrets"`
	Stack              app.AppStackConfig       `json:"stack"`
	RunnerType         app.AppRunnerType        `json:"runner_type"`
	PhoneHomeScriptURL string                   `json:"phone_home_script_url,omitempty"`
}

func stackInputsChecksum(cfg *app.AppConfig) (string, error) {
	raw, err := json.Marshal(stackInputFields{
		RendererVersion:    stackTemplateRendererVersion,
		Permissions:        cfg.PermissionsConfig,
		BreakGlass:         cfg.BreakGlassConfig,
		Secrets:            cfg.SecretsConfig,
		Stack:              cfg.StackConfig,
		RunnerType:         cfg.RunnerConfig.Type,
		PhoneHomeScriptURL: cfg.RunnerConfig.PhoneHomeScriptURL,
	})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// CheckStackTemplateBuildNeeded reports whether the app branch run needs to build a
// new shared stack template, or can reuse the base run's, following the same
// reuse approach as CheckSandboxBuildNeeded: unchanged stack-relevant inputs reuse
// the existing template instead of re-rendering.
//
// @temporal-gen-v2 activity
// @start-to-close-timeout 5m
func (a *Activities) CheckStackTemplateBuildNeeded(ctx context.Context, input *CheckStackTemplateBuildNeededInput) (*CheckStackTemplateBuildNeededOutput, error) {
	if input.Force || input.OldAppConfigID == "" {
		return &CheckStackTemplateBuildNeededOutput{NeedsBuild: true, ChangeReason: ChangeReasonSourceChanged}, nil
	}

	newCfg, err := a.helpers.GetFullAppConfig(ctx, input.NewAppConfigID, true)
	if err != nil {
		return nil, fmt.Errorf("unable to load new app config: %w", err)
	}
	oldCfg, err := a.helpers.GetFullAppConfig(ctx, input.OldAppConfigID, true)
	if err != nil {
		return nil, fmt.Errorf("unable to load old app config: %w", err)
	}

	if !oldCfg.StackTemplateID.Valid || oldCfg.StackTemplateID.String == "" {
		return &CheckStackTemplateBuildNeededOutput{NeedsBuild: true, ChangeReason: ChangeReasonSourceChanged}, nil
	}

	newSum, err := stackInputsChecksum(newCfg)
	if err != nil {
		return nil, fmt.Errorf("unable to checksum new app config stack inputs: %w", err)
	}
	oldSum, err := stackInputsChecksum(oldCfg)
	if err != nil {
		return nil, fmt.Errorf("unable to checksum old app config stack inputs: %w", err)
	}

	if newSum != oldSum {
		return &CheckStackTemplateBuildNeededOutput{NeedsBuild: true, ChangeReason: ChangeReasonConfigChanged}, nil
	}

	return &CheckStackTemplateBuildNeededOutput{
		NeedsBuild:              false,
		ExistingStackTemplateID: oldCfg.StackTemplateID.String,
		ChangeReason:            ChangeReasonNoChanges,
	}, nil
}
