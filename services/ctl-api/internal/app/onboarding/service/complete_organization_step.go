package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	createorg "github.com/nuonco/nuon/services/ctl-api/internal/app/onboarding/signals/create_org"
	orgshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/orgs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
)

type CompleteOrganizationStepRequest struct {
	Name  string `json:"name" validate:"omitempty,entity_name"`
	OrgID string `json:"org_id"`
}

// @ID						CompleteOnboardingOrganizationStep
// @Summary				Complete the organization step
// @Description			Creates a sandbox organization or attaches an existing one, then advances the onboarding to the app profile step
// @Tags					onboarding
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Param					req	body	CompleteOrganizationStepRequest	true	"Input"
// @Success				200	{object}	app.Onboarding
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				409	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Router					/v1/onboarding/current/steps/organization [POST]
func (s *service) CompleteOrganizationStep(ctx *gin.Context) {
	account, err := cctx.AccountFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	onboarding, err := s.getActiveOnboarding(ctx, account.ID)
	if err != nil {
		ctx.Error(err)
		return
	}

	var req CompleteOrganizationStepRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(fmt.Errorf("unable to parse request: %w", err))
		return
	}

	if err := s.v.Struct(&req); err != nil {
		ctx.Error(fmt.Errorf("invalid request: %w", err))
		return
	}

	// The write below checks that setup has not been accepted by another request.
	canReAttachExistingOrg := req.OrgID != "" && onboarding.AppID == nil && onboarding.InstallID == nil
	if onboarding.CurrentStep != app.OnboardingStepOrganization && !canReAttachExistingOrg {
		ctx.Error(fmt.Errorf("expected step %s but current step is %s", app.OnboardingStepOrganization, onboarding.CurrentStep))
		return
	}

	// Attach existing org (synchronous path)
	if req.OrgID != "" {
		s.attachExistingOrg(ctx, account, onboarding, req.OrgID)
		return
	}

	if err := require.NotFederatedToken(ctx, "create organizations"); err != nil {
		ctx.Error(err)
		return
	}

	// Create new org (async path) — name is required
	if req.Name == "" {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("name is required when org_id is not provided"),
			Description: "either name or org_id must be provided",
		})
		return
	}

	// Validate org name is unique (including soft-deleted orgs, which share the unique index)
	var count int64
	if err := s.db.WithContext(ctx).Model(&app.Org{}).Unscoped().Where("name = ?", req.Name).Count(&count).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to check org name uniqueness: %w", err))
		return
	}
	if count > 0 {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("org name %q is already taken", req.Name),
			Description: "an organization with this name already exists, please choose a different name",
		})
		return
	}

	s.createNewOrg(ctx, account, onboarding, req.Name)
}

// attachExistingOrg verifies the org exists and the user has access, then
// attaches it to the onboarding and advances to the next step synchronously.
func (s *service) attachExistingOrg(ctx *gin.Context, acct *app.Account, onboarding *app.Onboarding, orgID string) {
	// Verify user has access to the org
	member, err := account.New(account.Params{DB: s.db}).HasOrgMembership(ctx, acct.ID, orgID)
	if err != nil {
		ctx.Error(err)
		return
	}
	if !member {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("account does not have access to org %s", orgID),
			Description: "you do not have access to this organization",
		})
		return
	}

	// Verify org exists and is active
	var org app.Org
	if err := s.db.WithContext(ctx).Where("id = ? AND status = ?", orgID, app.OrgStatusActive).First(&org).Error; err != nil {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("org not found or not active: %w", err),
			Description: "organization not found or not active",
		})
		return
	}

	// Update onboarding with org reference. Only advance the step if we
	// haven't already moved past the organization step (e.g. when the user
	// is switching orgs from a later step before any resources exist).
	onboarding.OrgID = &orgID
	if onboarding.CurrentStep == app.OnboardingStepOrganization {
		onboarding.CurrentStep = app.OnboardingStepYourStack
	}
	onboarding.StepStatus = app.OnboardingStepStatusActive
	onboarding.SetCompositeStatus(ctx, app.Status(app.OnboardingStepStatusActive))

	res := s.db.WithContext(ctx.Request.Context()).Model(onboarding).
		Where(app.Onboarding{Status: app.OnboardingStatusActive}).
		Where(map[string]any{"app_id": nil, "install_id": nil}).
		Where("(app_type IS NULL OR app_type = ?)", "").
		Not(app.Onboarding{StepStatus: app.OnboardingStepStatusInProgress}).
		Select("org_id", "current_step", "step_status", "status_v2").Updates(onboarding)
	if res.Error != nil {
		ctx.Error(fmt.Errorf("unable to update onboarding: %w", res.Error))
		return
	}
	if res.RowsAffected != 1 {
		ctx.Error(stderr.ErrConflict{Err: fmt.Errorf("onboarding org selection is closed"),
			Description: "organization selection is unavailable after setup starts; start a new onboarding session to use another organization"})
		return
	}

	ctx.JSON(http.StatusOK, onboarding)
}

// createNewOrg enqueues an async signal to create a sandbox org and attach it.
// The step stays at "organization" with "processing" status until the signal
// creates the org and advances to "your_stack".
func (s *service) createNewOrg(ctx *gin.Context, account *app.Account, onboarding *app.Onboarding, orgName string) {
	s.l.Info("creating org",
		zap.String("email", account.Email),
		zap.String("org_name", orgName),
		zap.String("endpoint", ctx.FullPath()),
		zap.Bool("disable_org_creation", s.cfg.DisableOrgCreation),
	)

	if s.cfg.DisableOrgCreation && !internal.IsNuonEmail(account.Email) {
		ctx.Error(stderr.ErrAuthorization{
			Err:         orgshelpers.ErrOrgCreationDisabled,
			Description: "Organization creation is disabled on this deployment.",
		})
		return
	}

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
		IdempotencyKey: domains.NewQueueSignalID(),
		Signal: &createorg.Signal{
			OnboardingID: onboarding.ID,
			AccountID:    account.ID,
			OrgName:      orgName,
		},
	}
	err = s.db.WithContext(requestCtx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(onboarding).
			Where(app.Onboarding{Status: app.OnboardingStatusActive, CurrentStep: app.OnboardingStepOrganization}).
			Where(map[string]any{"org_id": nil, "app_id": nil, "install_id": nil}).
			Where("(app_type IS NULL OR app_type = ?)", "").
			Not(app.Onboarding{StepStatus: app.OnboardingStepStatusInProgress}).
			Select("step_status", "status_v2").Updates(onboarding)
		if res.Error != nil {
			return fmt.Errorf("unable to update onboarding: %w", res.Error)
		}
		if res.RowsAffected != 1 {
			return stderr.ErrConflict{Err: fmt.Errorf("onboarding changed before organization setup was accepted"),
				Description: "onboarding changed or organization setup is already in progress; reload the session"}
		}
		_, err := s.queueClient.EnqueueSignalInTransaction(requestCtx, tx, enqueueReq)
		return err
	})
	if err != nil {
		ctx.Error(err)
		return
	}
	if _, err := s.queueClient.EnqueueSignal(requestCtx, enqueueReq); err != nil {
		s.l.Warn("unable to wake onboarding org signal", zap.String("onboarding_id", onboarding.ID), zap.Error(err))
	}

	ctx.JSON(http.StatusOK, onboarding)
}
