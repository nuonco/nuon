package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	createapp "github.com/nuonco/nuon/services/ctl-api/internal/app/onboarding/signals/create_app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
)

type CompleteYourStackStepRequest struct {
	AppType        app.OnboardingAppType `json:"app_type" validate:"required,oneof=custom example" swaggertype:"string" enums:"custom,example"`
	ExampleAppSlug string                `json:"example_app_slug"`
	CloudProvider  string                `json:"cloud_provider"`
	AppAttributes  []string              `json:"app_attributes"`
}

// @ID						CompleteOnboardingYourStackStep
// @Summary				Complete the your stack step
// @Description			Configures the application profile and advances the onboarding to the install step
// @Tags					onboarding
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Param					req	body	CompleteYourStackStepRequest	true	"Input"
// @Success				200	{object}	app.Onboarding
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				409	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Router					/v1/onboarding/current/steps/your-stack [POST]
func (s *service) CompleteYourStackStep(ctx *gin.Context) {
	account, err := cctx.AccountFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	onboarding, err := s.getActiveOrgOnboarding(ctx, account.ID)
	if err != nil {
		ctx.Error(err)
		return
	}

	if onboarding.CurrentStep != app.OnboardingStepYourStack {
		ctx.Error(fmt.Errorf("expected step %s but current step is %s", app.OnboardingStepYourStack, onboarding.CurrentStep))
		return
	}

	var req CompleteYourStackStepRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(fmt.Errorf("unable to parse request: %w", err))
		return
	}

	if err := s.v.Struct(&req); err != nil {
		ctx.Error(fmt.Errorf("invalid request: %w", err))
		return
	}

	onboarding.AppType = req.AppType

	// Build the signal with example app fields if applicable
	sig := &createapp.Signal{
		OnboardingID: onboarding.ID,
	}

	switch req.AppType {
	case app.OnboardingAppTypeExample:
		if req.ExampleAppSlug == "" {
			ctx.Error(fmt.Errorf("example_app_slug is required for example app type"))
			return
		}
		if req.CloudProvider == "" {
			ctx.Error(fmt.Errorf("cloud_provider is required for example app type"))
			return
		}
		onboarding.ExampleAppSlug = &req.ExampleAppSlug
		onboarding.CloudProvider = &req.CloudProvider
		sig.ExampleRepo = exampleAppsRepo
		sig.ExampleDirectory = req.ExampleAppSlug
		sig.ExampleBranch = exampleAppsBranch

	case app.OnboardingAppTypeCustom:
		if req.CloudProvider == "" {
			ctx.Error(fmt.Errorf("cloud_provider is required for custom app type"))
			return
		}
		onboarding.CloudProvider = &req.CloudProvider
		if len(req.AppAttributes) > 0 {
			onboarding.AppAttributes = pq.StringArray(req.AppAttributes)
		}
	}

	// Persisting AppType fixes the session's org for queued work and retries.
	onboarding.StepStatus = app.OnboardingStepStatusInProgress
	onboarding.SetCompositeStatus(ctx, app.StatusInProgress)

	requestCtx := ctx.Request.Context()
	queue, err := s.queueClient.GetDefaultQueueByOwner(requestCtx, onboarding.ID, plugins.TableName(s.db, app.Onboarding{}))
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get onboarding queue: %w", err))
		return
	}

	enqueueReq := &queueclient.EnqueueSignalRequest{
		QueueID:        queue.ID,
		OwnerID:        onboarding.ID,
		OwnerType:      plugins.TableName(s.db, app.Onboarding{}),
		Signal:         sig,
		IdempotencyKey: domains.NewQueueSignalID(),
	}
	err = s.db.WithContext(requestCtx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(onboarding).
			Where(app.Onboarding{OrgID: onboarding.OrgID, Status: app.OnboardingStatusActive, CurrentStep: app.OnboardingStepYourStack}).
			Not(app.Onboarding{StepStatus: app.OnboardingStepStatusInProgress}).
			Select("app_type", "example_app_slug", "cloud_provider", "app_attributes", "step_status", "status_v2").
			Updates(onboarding)
		if res.Error != nil {
			return fmt.Errorf("unable to update onboarding: %w", res.Error)
		}
		if res.RowsAffected != 1 {
			return stderr.ErrConflict{Err: fmt.Errorf("onboarding changed before app setup was accepted"),
				Description: "onboarding changed or app setup is already in progress; reload the session"}
		}
		_, err := s.queueClient.EnqueueSignalInTransaction(requestCtx, tx, enqueueReq)
		return err
	})
	if err != nil {
		ctx.Error(err)
		return
	}
	// Wake the committed signal; the queue sweeper recovers a missed notification.
	if _, err := s.queueClient.EnqueueSignal(requestCtx, enqueueReq); err != nil {
		s.l.Warn("unable to wake onboarding app signal", zap.String("onboarding_id", onboarding.ID), zap.Error(err))
	}

	ctx.JSON(http.StatusOK, onboarding)
}
