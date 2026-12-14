package service

import (
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/nuonco/nuon/pkg/eventfilter"
	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/config/validation"
)

type CreateRunbookConfigRequest struct {
	AppConfigID *string                           `json:"app_config_id"`
	Readme      string                            `json:"readme"`
	Triggers    []CreateRunbookTriggerRequest     `json:"triggers,omitempty"`
	Steps       []*CreateRunbookStepConfigRequest `json:"steps" validate:"required"`
	Inputs      []*CreateRunbookInputRequest      `json:"inputs,omitempty"`
}

type CreateRunbookTriggerRequest struct {
	Type         app.RunbookTriggerType `json:"type" validate:"required"`
	CronSchedule string                 `json:"cron_schedule,omitempty"`
}

type CreateRunbookInputRequest struct {
	Name        string `json:"name" validate:"required"`
	DisplayName string `json:"display_name"`
	Description string `json:"description"`
	Default     string `json:"default,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Sensitive   bool   `json:"sensitive,omitempty"`
	Type        string `json:"type,omitempty"`
}

type CreateRunbookStepConfigRequest struct {
	Name                 string `json:"name" validate:"required"`
	Type                 string `json:"type" validate:"required"`
	Idx                  int64  `json:"idx"`
	PlanOnly             bool   `json:"plan_only,omitempty"`
	ComponentName        string `json:"component_name,omitempty"`
	DeployDependents     bool   `json:"deploy_dependents,omitempty"`
	TearDownDependents   bool   `json:"tear_down_dependents,omitempty"`
	SkipComponentDeploys bool   `json:"skip_component_deploys,omitempty"`
	RunLifecycleActions  bool   `json:"run_lifecycle_actions,omitempty"`
	// Legacy alias for DeployDependents — accepted to keep older API clients working.
	DeployDependenciesLegacy bool                `json:"deploy_dependencies,omitempty" swaggerignore:"true"`
	ActionName               string              `json:"action_name,omitempty"`
	Command                  string              `json:"command,omitempty"`
	InlineContents           string              `json:"inline_contents,omitempty"`
	EnvVars                  map[string]string   `json:"env_vars,omitempty"`
	Timeout                  int64               `json:"timeout,omitempty"`
	Role                     string              `json:"role,omitempty"`
	Trigger                  string              `json:"trigger,omitempty"`
	EventTypes               []string            `json:"event_types,omitempty"`
	Filters                  []app.TriggerFilter `json:"filters,omitempty"`
}

// @ID				CreateRunbookConfig
// @Summary		create a runbook config
// @Tags			runbooks
// @Accept			json
// @Produce		json
// @Security		APIKey
// @Security		OrgID
// @Param			app_id		path	string						true	"app ID"
// @Param			runbook_id	path	string						true	"runbook ID"
// @Param			req			body	CreateRunbookConfigRequest	true	"Input"
// @Success		201			{object}	app.RunbookConfig
// @Failure		400			{object}	stderr.ErrResponse
// @Failure		401			{object}	stderr.ErrResponse
// @Failure		403			{object}	stderr.ErrResponse
// @Failure		404			{object}	stderr.ErrResponse
// @Failure		500			{object}	stderr.ErrResponse
// @Router			/v1/apps/{app_id}/runbooks/{runbook_id}/configs [post]
func (s *service) CreateRunbookConfig(ctx *gin.Context) {
	runbookID := ctx.Param("runbook_id")
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	// Look up the runbook to get the real app ID (SDK may pass "_" as app_id).
	var runbook app.Runbook
	if res := s.db.WithContext(ctx).
		Where(app.Runbook{OrgID: org.ID}).
		Where("id = ?", runbookID).
		First(&runbook); res.Error != nil {
		ctx.Error(fmt.Errorf("unable to get runbook: %w", res.Error))
		return
	}

	var req CreateRunbookConfigRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(fmt.Errorf("unable to parse request: %w", err))
		return
	}

	appConfigID := ""
	if req.AppConfigID != nil {
		appConfigID = *req.AppConfigID
	}
	if err := require.AppConfigInApp(ctx, s.db, runbook.AppID, appConfigID); err != nil {
		ctx.Error(err)
		return
	}

	if len(req.Triggers) == 0 {
		req.Triggers = []CreateRunbookTriggerRequest{{Type: app.RunbookTriggerTypeManual}}
	}
	triggers := make([]app.RunbookTriggerConfig, 0, len(req.Triggers))
	triggerTypes := make(map[app.RunbookTriggerType]struct{}, len(req.Triggers))
	for _, triggerReq := range req.Triggers {
		if _, exists := triggerTypes[triggerReq.Type]; exists {
			ctx.Error(fmt.Errorf("duplicate runbook trigger type %q", triggerReq.Type))
			return
		}
		triggerTypes[triggerReq.Type] = struct{}{}
		switch triggerReq.Type {
		case app.RunbookTriggerTypeManual:
			if triggerReq.CronSchedule != "" {
				ctx.Error(fmt.Errorf("manual trigger cannot set cron_schedule"))
				return
			}
		case app.RunbookTriggerTypeCron:
			if triggerReq.CronSchedule == "" {
				ctx.Error(fmt.Errorf("cron trigger requires cron_schedule"))
				return
			}
			if err := validation.ValidateCronSchedule(triggerReq.CronSchedule); err != nil {
				ctx.Error(err)
				return
			}
		default:
			ctx.Error(fmt.Errorf("unsupported runbook trigger type %q", triggerReq.Type))
			return
		}
		triggers = append(triggers, app.RunbookTriggerConfig{
			AppID:        runbook.AppID,
			AppConfigID:  appConfigID,
			Type:         triggerReq.Type,
			CronSchedule: triggerReq.CronSchedule,
		})
	}

	steps := make([]app.RunbookStepConfig, 0, len(req.Steps))
	waitStepNames := make(map[string]struct{})
	for idx, stepReq := range req.Steps {
		stepType := app.RunbookStepType(stepReq.Type)
		// Canonicalize the legacy "deploy" step type to "component_deploy".
		if stepType == app.RunbookStepTypeDeployLegacy {
			stepType = app.RunbookStepTypeComponentDeploy
		}
		switch stepType {
		case app.RunbookStepTypeComponentDeploy,
			app.RunbookStepTypeComponentTearDown,
			app.RunbookStepTypeAction,
			app.RunbookStepTypeSandboxReprovision,
			app.RunbookStepTypeSandboxDeprovision,
			app.RunbookStepTypeSyncSecrets,
			app.RunbookStepTypeWaitForEvent:
		default:
			ctx.Error(fmt.Errorf("invalid step type %q for step %s", stepReq.Type, stepReq.Name))
			return
		}
		if stepReq.PlanOnly && stepType != app.RunbookStepTypeComponentDeploy && stepType != app.RunbookStepTypeSandboxReprovision {
			ctx.Error(fmt.Errorf("plan_only is not supported for step type %q", stepReq.Type))
			return
		}

		envVars := pgtype.Hstore{}
		for k, v := range stepReq.EnvVars {
			envVars[k] = &v
		}

		stepCfg := app.RunbookStepConfig{
			Idx:                  idx,
			Name:                 stepReq.Name,
			Type:                 stepType,
			PlanOnly:             stepReq.PlanOnly,
			ComponentName:        stepReq.ComponentName,
			DeployDependents:     stepReq.DeployDependents || stepReq.DeployDependenciesLegacy,
			TearDownDependents:   stepReq.TearDownDependents,
			SkipComponentDeploys: stepReq.SkipComponentDeploys,
			RunLifecycleActions:  stepReq.RunLifecycleActions,
			Command:              stepReq.Command,
			InlineContents:       stepReq.InlineContents,
			EnvVars:              envVars,
			Timeout:              time.Duration(stepReq.Timeout),
			Role:                 stepReq.Role,
			EventTypes:           stepReq.EventTypes,
			Filters:              stepReq.Filters,
		}
		if stepType == app.RunbookStepTypeWaitForEvent {
			if _, exists := waitStepNames[stepReq.Name]; exists {
				ctx.Error(fmt.Errorf("wait_for_event step names must be unique: %s", stepReq.Name))
				return
			}
			waitStepNames[stepReq.Name] = struct{}{}
			if stepReq.Trigger == "" || len(stepReq.EventTypes) == 0 {
				ctx.Error(fmt.Errorf("wait_for_event requires trigger and event_types"))
				return
			}
			var trigger app.Trigger
			if err := s.db.WithContext(ctx).Where(app.Trigger{OrgID: org.ID, Name: stepReq.Trigger}).First(&trigger).Error; err != nil {
				ctx.Error(fmt.Errorf("unable to find trigger %q: %w", stepReq.Trigger, err))
				return
			}
			stepCfg.TriggerID, stepCfg.TriggerName = trigger.ID, trigger.Name
			for _, filter := range stepReq.Filters {
				if _, err := eventfilter.Compile(eventfilter.Filter{From: eventfilter.Source(filter.From), Path: filter.Path, Op: eventfilter.Operator(filter.Op), Value: filter.Value}); err != nil {
					ctx.Error(fmt.Errorf("invalid filter for step %s: %w", stepReq.Name, err))
					return
				}
			}
		}

		// Resolve action_name to ActionWorkflowID
		if stepReq.ActionName != "" {
			var aw app.ActionWorkflow
			if err := s.db.WithContext(ctx).
				Where(app.ActionWorkflow{AppID: runbook.AppID, Name: stepReq.ActionName}).
				First(&aw).Error; err != nil {
				ctx.Error(fmt.Errorf("unable to find action %q for step %s: %w", stepReq.ActionName, stepReq.Name, err))
				return
			}
			stepCfg.ActionWorkflowID = generics.NewNullString(aw.ID)
		}

		steps = append(steps, stepCfg)
	}

	inputs := make([]app.RunbookInput, 0, len(req.Inputs))
	for idx, inputReq := range req.Inputs {
		inputType := generics.ValOrDefault(inputReq.Type, "string")
		inputs = append(inputs, app.RunbookInput{
			Idx:         idx,
			Name:        inputReq.Name,
			DisplayName: inputReq.DisplayName,
			Description: inputReq.Description,
			Default:     inputReq.Default,
			Required:    inputReq.Required,
			Sensitive:   inputReq.Sensitive,
			Type:        app.RunbookInputType(inputType),
		})
	}

	rbcfg := app.RunbookConfig{
		OrgID:       org.ID,
		AppID:       runbook.AppID,
		AppConfigID: appConfigID,
		RunbookID:   runbook.ID,
		Readme:      req.Readme,
		Triggers:    triggers,
		Steps:       steps,
		Inputs:      inputs,
	}

	res := s.db.WithContext(ctx).Create(&rbcfg)
	if res.Error != nil {
		ctx.Error(fmt.Errorf("unable to create runbook config: %w", res.Error))
		return
	}

	ctx.JSON(http.StatusCreated, rbcfg)
}
