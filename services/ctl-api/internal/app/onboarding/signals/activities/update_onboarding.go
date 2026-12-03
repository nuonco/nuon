package activities

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

type UpdateOnboardingInput struct {
	OnboardingID string  `json:"onboarding_id" validate:"required"`
	OrgID        *string `json:"org_id,omitempty"`
	AppID        *string `json:"app_id,omitempty"`
	AppBranchID  *string `json:"app_branch_id,omitempty"`
	InstallID    *string `json:"install_id,omitempty"`
	WorkflowID   *string `json:"workflow_id,omitempty"`
	InstallMode  *string `json:"install_mode,omitempty"`
	CurrentStep  *string `json:"current_step,omitempty"`
	StepStatus   *string `json:"step_status,omitempty"`
	StepError    *string `json:"step_error,omitempty"`
}

// @temporal-gen-v2 activity
// @start-to-close-timeout 1m
// @as-wrapper
func (a *Activities) updateOnboarding(ctx context.Context, req *UpdateOnboardingInput) (*app.Onboarding, error) {
	if err := a.v.Struct(req); err != nil {
		return nil, fmt.Errorf("invalid request: %w", err)
	}

	var onboarding app.Onboarding
	if err := a.db.WithContext(ctx).First(&onboarding, "id = ?", req.OnboardingID).Error; err != nil {
		return nil, fmt.Errorf("onboarding not found: %w", err)
	}

	update := a.db.WithContext(ctx).Model(&onboarding)
	fields := []string{"status_v2"}
	if req.OrgID != nil {
		// An org-creation callback can attach its result only before app setup
		// fixes the org, and cannot replace an org selected in the meantime.
		update = update.Where("(org_id IS NULL OR org_id = ?)", *req.OrgID).
			Where("(app_type IS NULL OR app_type = ?)", "").
			Where(map[string]any{"app_id": nil, "install_id": nil}).
			Where(app.Onboarding{Status: app.OnboardingStatusActive})
		onboarding.OrgID = req.OrgID
		fields = append(fields, "org_id")
	}
	if req.AppID != nil {
		onboarding.AppID = req.AppID
		fields = append(fields, "app_id")
	}
	if req.AppBranchID != nil {
		onboarding.AppBranchID = req.AppBranchID
		fields = append(fields, "app_branch_id")
	}
	if req.InstallID != nil {
		onboarding.InstallID = req.InstallID
		fields = append(fields, "install_id")
	}
	if req.WorkflowID != nil {
		onboarding.WorkflowID = req.WorkflowID
		fields = append(fields, "workflow_id")
	}
	if req.InstallMode != nil {
		onboarding.InstallMode = app.OnboardingInstallMode(*req.InstallMode)
		fields = append(fields, "install_mode")
	}
	if req.CurrentStep != nil {
		onboarding.CurrentStep = app.OnboardingStep(*req.CurrentStep)
		onboarding.SetCompositeStatus(ctx, app.Status("step:"+*req.CurrentStep))
		fields = append(fields, "current_step")
	}
	if req.StepStatus != nil {
		onboarding.StepStatus = app.OnboardingStepStatus(*req.StepStatus)
		onboarding.SetCompositeStatus(ctx, app.Status(*req.StepStatus))
		fields = append(fields, "step_status")
	}
	if req.StepError != nil {
		onboarding.StepError = req.StepError
	}
	// Clear step error when status is not error
	if req.StepStatus != nil && app.OnboardingStepStatus(*req.StepStatus) != app.OnboardingStepStatusError {
		onboarding.StepError = nil
	}
	if req.StepError != nil || req.StepStatus != nil && app.OnboardingStepStatus(*req.StepStatus) != app.OnboardingStepStatusError {
		fields = append(fields, "step_error")
	}

	res := update.Select(fields).Updates(&onboarding)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to update onboarding: %w", res.Error)
	}
	if res.RowsAffected != 1 {
		return nil, fmt.Errorf("onboarding changed before update was accepted")
	}

	return &onboarding, nil
}
