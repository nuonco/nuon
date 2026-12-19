package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
)

type AWSMarketplaceLaunchStatus string

const (
	AWSMarketplaceLaunchStatusInstallNotFound AWSMarketplaceLaunchStatus = "install_not_found"
	AWSMarketplaceLaunchStatusStackPending    AWSMarketplaceLaunchStatus = "stack_pending"
	AWSMarketplaceLaunchStatusInputsRequired  AWSMarketplaceLaunchStatus = "inputs_required"
	AWSMarketplaceLaunchStatusDeploying       AWSMarketplaceLaunchStatus = "deploying"
	AWSMarketplaceLaunchStatusFailed          AWSMarketplaceLaunchStatus = "failed"
	AWSMarketplaceLaunchStatusReady           AWSMarketplaceLaunchStatus = "ready"
	AWSMarketplaceLaunchStatusEnded           AWSMarketplaceLaunchStatus = "ended"
)

type AWSMarketplaceLaunchStepStatus string

const (
	AWSMarketplaceLaunchStepStatusPending AWSMarketplaceLaunchStepStatus = "pending"
	AWSMarketplaceLaunchStepStatusDone    AWSMarketplaceLaunchStepStatus = "done"
	AWSMarketplaceLaunchStepStatusFailed  AWSMarketplaceLaunchStepStatus = "failed"
)

type AWSMarketplaceLaunchStep struct {
	Label  string                         `json:"label"`
	Status AWSMarketplaceLaunchStepStatus `json:"status"`
}

// AWSMarketplaceInput is an app input to ask the buyer for. Default is never set for a sensitive input.
type AWSMarketplaceInput struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required"`
	Sensitive   bool   `json:"sensitive"`
	Default     string `json:"default,omitempty"`
}

type AWSMarketplaceLaunch struct {
	Status      AWSMarketplaceLaunchStatus `json:"status"`
	InstallID   string                     `json:"install_id,omitempty"`
	AccountID   string                     `json:"account_id"`
	AgreementID string                     `json:"agreement_id"`
	ProductID   string                     `json:"product_id"`
	Region      string                     `json:"region,omitempty"`
	Steps       []AWSMarketplaceLaunchStep `json:"steps,omitempty"`
	Inputs      []AWSMarketplaceInput      `json:"inputs,omitempty"`
	AppURL      string                     `json:"app_url,omitempty"`
	// StackName and StackURL are the stack the buyer should delete while status is ended.
	StackName string `json:"stack_name,omitempty"`
	StackURL  string `json:"stack_url,omitempty"`
}

type LaunchAWSMarketplaceSubscriptionRequest struct {
	RegistrationToken string            `json:"registration_token" validate:"required"`
	AgreementID       string            `json:"agreement_id" validate:"required"`
	ProductID         string            `json:"product_id,omitempty"`
	Inputs            map[string]string `json:"inputs,omitempty"`
}

// marketplaceLaunch is what both the launch page and the launch endpoint render.
type marketplaceLaunch struct {
	status AWSMarketplaceLaunchStatus
	steps  []marketplaceStep
	inputs []app.AppInput
	// inputsErr is why the submitted inputs were not accepted.
	inputsErr *stderr.ErrUser
	appURL    string
}

func marketplaceInputs(in []app.AppInput) []AWSMarketplaceInput {
	out := make([]AWSMarketplaceInput, 0, len(in))
	for _, i := range in {
		v := AWSMarketplaceInput{
			Name:        i.Name,
			Label:       marketplaceInputLabel(i),
			Description: i.Description,
			Required:    i.Required,
			Sensitive:   i.Sensitive,
		}
		if !i.Sensitive {
			v.Default = i.Default
		}
		out = append(out, v)
	}
	return out
}

func (m *marketplaceLaunch) response(sub *marketplaceSubscription, install *app.Install) *AWSMarketplaceLaunch {
	out := &AWSMarketplaceLaunch{
		Status:      m.status,
		InstallID:   install.ID,
		AccountID:   sub.accountID,
		AgreementID: sub.agreementID,
		ProductID:   sub.productID,
		Inputs:      marketplaceInputs(m.inputs),
		AppURL:      m.appURL,
	}
	if install.AWSAccount != nil {
		out.Region = install.AWSAccount.Region
	}
	for i := range out.Inputs {
		out.Inputs[i].Required = true
	}
	for _, step := range m.steps {
		status := AWSMarketplaceLaunchStepStatusPending
		switch step.Class {
		case "done":
			status = AWSMarketplaceLaunchStepStatusDone
		case "failed":
			status = AWSMarketplaceLaunchStepStatusFailed
		}
		out.Steps = append(out.Steps, AWSMarketplaceLaunchStep{Label: step.Label, Status: status})
	}
	return out
}

// marketplaceLaunch reports how far the install's launch got. submitted reads the launch
// inputs the buyer sent by form field name, and is nil when they sent none.
func (s *service) marketplaceLaunch(ctx *gin.Context, cfg *app.AppAWSMarketplaceConfig, install *app.Install, submitted func(string) string) (*marketplaceLaunch, error) {
	st, err := s.helpers.GetInstallState(ctx, install.ID, true, true)
	if err != nil {
		s.l.Warn("unable to read install state for the aws marketplace launch", zap.String("install_id", install.ID), zap.Error(err))
		return &marketplaceLaunch{status: AWSMarketplaceLaunchStatusStackPending}, nil
	}
	var state map[string]any
	if raw, err := json.Marshal(st); err == nil {
		_ = json.Unmarshal(raw, &state)
	}
	runnerActive := marketplaceStatus(state["runner"]) == "active"
	if runnerActive {
		asked, err := s.askMarketplaceLaunchInputs(ctx, cfg, install, submitted)
		if err != nil || asked != nil {
			return asked, err
		}
	}

	steps, ready, failed := marketplaceLaunchSteps(state)
	out := &marketplaceLaunch{steps: steps}
	switch {
	case failed:
		out.status = AWSMarketplaceLaunchStatusFailed
	case ready:
		out.status = AWSMarketplaceLaunchStatusReady
		lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if urls := marketplaceAppURLs(state, marketplaceHostMissing(lookupCtx, net.DefaultResolver.LookupHost)); len(urls) > 0 {
			out.appURL = urls[0]
		}
	case runnerActive:
		out.status = AWSMarketplaceLaunchStatusDeploying
	default:
		out.status = AWSMarketplaceLaunchStatusStackPending
	}
	return out, nil
}

// askMarketplaceLaunchInputs asks the buyer for launch_inputs until a deploy past the stack
// succeeds or is running, and starts that deploy once they are submitted. It returns nil when there is nothing to ask.
func (s *service) askMarketplaceLaunchInputs(ctx *gin.Context, cfg *app.AppAWSMarketplaceConfig, install *app.Install, submitted func(string) string) (*marketplaceLaunch, error) {
	if len(cfg.LaunchInputs) == 0 {
		return nil, nil
	}
	deploy, err := s.marketplaceDeployState(ctx, install.ID)
	if err != nil || deploy.started {
		return nil, err
	}
	appInputs, err := s.marketplaceAppInputs(ctx, install.AppConfigID)
	if err != nil {
		return nil, err
	}
	out := &marketplaceLaunch{status: AWSMarketplaceLaunchStatusInputsRequired}
	for _, in := range appInputs {
		if slices.Contains(cfg.LaunchInputs, in.Name) && in.Source != app.AppInputSourceCustomer {
			out.inputs = append(out.inputs, in)
		}
	}
	if len(out.inputs) == 0 {
		return nil, fmt.Errorf("none of the launch inputs exist in app config %s", install.AppConfigID)
	}
	if submitted == nil {
		return out, nil
	}

	values := make(map[string]*string, len(out.inputs))
	if missing := marketplaceSubmittedInputs(out.inputs, submitted, values); len(missing) > 0 {
		err := marketplaceInputsRequiredError{names: missing}
		out.inputsErr = &stderr.ErrUser{Err: err, Description: err.Error()}
		return out, nil
	}
	if err := s.checkMarketplaceInstallInputsForConfig(ctx, install.OrgID, install.AppID, install.AppConfigID, values); err != nil {
		var userErr stderr.ErrUser
		if errors.As(err, &userErr) {
			out.inputsErr = &userErr
			return out, nil
		}
		return nil, fmt.Errorf("unable to validate launch inputs: %w", err)
	}
	if _, err := s.applyInstallInputsUpdate(ctx, install, values, "", false, true, false, app.WorkflowTypeInputUpdate, nil); err != nil {
		var userErr stderr.ErrUser
		if errors.As(err, &userErr) {
			out.inputsErr = &userErr
			return out, nil
		}
		return nil, fmt.Errorf("unable to save launch inputs: %w", err)
	}
	// A deploy parked on a failed step holds the install's queue until it is cancelled.
	for _, id := range deploy.parked {
		if err := s.cancelSingleWorkflow(ctx, install.OrgID, id); err != nil {
			return nil, fmt.Errorf("unable to cancel the failed deploy %s: %w", id, err)
		}
	}
	requestID := "aws-marketplace-launch"
	if deploy.failed > 0 {
		requestID = fmt.Sprintf("aws-marketplace-launch-%d", deploy.failed)
	}
	if _, _, err := s.helpers.RunIdempotentInstallWorkflow(ctx, helpers.IdempotentInstallWorkflowRequest{
		InstallID:    install.ID,
		WorkflowType: app.WorkflowTypeReprovision,
		Metadata:     map[string]string{},
		RequestID:    requestID,
		RequestHash:  install.ID,
		Operation:    "reprovision",
		QueueName:    helpers.InstallWorkflowsQueueName,
	}, nil); err != nil {
		return nil, fmt.Errorf("unable to start the deploy: %w", err)
	}
	return nil, nil
}

// @ID						LaunchAWSMarketplaceSubscription
// @Summary				launch an AWS Marketplace subscription
// @Description			Verifies an AWS Marketplace registration token and agreement with the app's seller connection, then reports how far the agreement's install got. While status is inputs_required, send inputs to save them and start the deploy. A failed deploy returns to inputs_required, and sending inputs then starts a new deploy, so send them only when the buyer asks to. Inputs sent in any other status are ignored.
// @Param					app_id	path	string									true	"app ID"
// @Param					req		body	LaunchAWSMarketplaceSubscriptionRequest	true	"Input"
// @Tags					installs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	AWSMarketplaceLaunch
// @Router					/v1/apps/{app_id}/aws-marketplace/launch [post]
func (s *service) LaunchAWSMarketplaceSubscription(ctx *gin.Context) {
	var req LaunchAWSMarketplaceSubscriptionRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	if err := s.v.Struct(req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	sub, err := s.marketplaceAPISubscription(ctx, ctx.Param("app_id"), req.RegistrationToken, req.AgreementID, req.ProductID)
	if sub != nil && errors.Is(err, awsmarketplace.ErrAgreementEnded) {
		ended, err := s.endedMarketplaceEnrollment(ctx, sub)
		if err != nil {
			ctx.Error(marketplaceUserError(err))
			return
		}
		ctx.JSON(http.StatusOK, &AWSMarketplaceLaunch{
			Status: AWSMarketplaceLaunchStatusEnded, InstallID: ended.InstallID, AccountID: ended.AccountID, AgreementID: ended.AgreementID,
			ProductID: ended.ProductID, Region: ended.Region, StackName: ended.StackName, StackURL: ended.StackURL,
		})
		return
	}
	if err != nil {
		ctx.Error(err)
		return
	}
	install, err := s.existingMarketplaceInstall(ctx, sub)
	if err != nil {
		ctx.Error(marketplaceUserError(err))
		return
	}
	// The caller is only authorized on this app, and an org can sell one product from two apps.
	if install == nil || install.AppID != sub.cfg.AppID {
		notFound := &marketplaceLaunch{status: AWSMarketplaceLaunchStatusInstallNotFound}
		ctx.JSON(http.StatusOK, notFound.response(sub, &app.Install{}))
		return
	}

	var submitted func(string) string
	if len(req.Inputs) > 0 {
		fields := make(map[string]string, len(req.Inputs))
		for name, v := range req.Inputs {
			fields[marketplaceInputPrefix+name] = v
		}
		submitted = func(field string) string { return fields[field] }
	}
	launch, err := s.marketplaceLaunch(ctx, sub.cfg, install, submitted)
	if err != nil {
		ctx.Error(err)
		return
	}
	if launch.inputsErr != nil {
		ctx.Error(*launch.inputsErr)
		return
	}
	ctx.JSON(http.StatusOK, launch.response(sub, install))
}
