package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"

	"github.com/nuonco/nuon/pkg/lifecyclephase"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/request"
)

type InstallPhoneHomeDeprovisionRequest struct {
	// RequestID identifies one wait of a stack delete. A new ID joins the running
	// deprovision, or the last successful one if nothing was deployed since. It starts
	// a new one only when there is none to join or the last one failed or was cancelled.
	RequestID string `json:"request_id" validate:"required,max=200"`
	// WorkflowID is the deprovision an earlier poll returned, so later polls keep
	// reporting on the same one.
	WorkflowID string `json:"workflow_id,omitempty" validate:"omitempty,max=100"`
	// HandOff says this wait is timing out and the next one takes over WorkflowID.
	HandOff bool `json:"hand_off,omitempty"`
}

type InstallPhoneHomeDeprovisionResponse struct {
	WorkflowID string     `json:"workflow_id"`
	Status     app.Status `json:"status"`
	Finished   bool       `json:"finished"`
}

// @ID						PhoneHomeDeprovision
// @Summary				deprovision an install from its stack
// @Description			Called by an AWS Marketplace install stack while it is being deleted. Starts a deprovision that needs no approval and reports its status, so the stack can wait for it before removing the roles the runner uses. Authenticated with the stack version's phone home token.
// @Param					install_id		path	string								true	"install ID"
// @Param					phone_home_id	path	string								true	"phone home ID"
// @Param					req				body	InstallPhoneHomeDeprovisionRequest	true	"Input"
// @Tags					installs
// @Accept					json
// @Produce				json
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	InstallPhoneHomeDeprovisionResponse
// @Router					/v1/installs/{install_id}/phone-home/{phone_home_id}/deprovision [post]
func (s *service) InstallPhoneHomeDeprovision(ctx *gin.Context) {
	ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, maxPhoneHomeBody)

	var req InstallPhoneHomeDeprovisionRequest
	if err := ctx.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	if err := s.v.Struct(req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}

	installID := ctx.Param("install_id")
	gone, err := s.verifyDeletedInstallPhoneHome(ctx, installID, ctx.Param("phone_home_id"), ctx.GetHeader("Authorization"))
	if err != nil {
		s.l.Warn("rejected phone home deprovision", zap.String("install_id", installID), zap.Error(err))
		ctx.Error(err)
		return
	}
	if gone {
		s.l.Info("stack delete found install already deleted", zap.String("install_id", installID))
		ctx.JSON(http.StatusOK, InstallPhoneHomeDeprovisionResponse{
			Status:   app.StatusSuccess,
			Finished: true,
		})
		return
	}

	stackVersion, install, err := s.getPhoneHomeTarget(ctx, installID, ctx.Param("phone_home_id"))
	if err != nil {
		ctx.Error(err)
		return
	}
	if _, err := s.verifyPhoneHomeCredential(ctx, install, stackVersion, ctx.GetHeader("Authorization")); err != nil {
		s.l.Warn("rejected phone home deprovision", zap.String("install_id", install.ID), zap.Error(err))
		ctx.Error(err)
		return
	}

	wfCtx := cctx.SetOrgIDContext(ctx, stackVersion.OrgID)
	wfCtx = cctx.SetAccountIDContext(wfCtx, stackVersion.CreatedByID)

	workflow, err := s.stackDeprovision(wfCtx, install, req)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, InstallPhoneHomeDeprovisionResponse{
		WorkflowID: workflow.ID,
		Status:     workflow.Status.Status,
		Finished:   workflow.Finished,
	})
}

func (s *service) stackDeprovision(ctx context.Context, install *app.Install, req InstallPhoneHomeDeprovisionRequest) (*app.Workflow, error) {
	if req.WorkflowID != "" {
		var wf app.Workflow
		err := s.db.WithContext(ctx).Where(app.Workflow{
			ID: req.WorkflowID, Type: app.WorkflowTypeDeprovision,
			OrgID: install.OrgID, OwnerType: "installs", OwnerID: install.ID,
		}).Where("plan_only = ?", false).First(&wf).Error
		if err != nil {
			return nil, fmt.Errorf("unable to get deprovision: %w", err)
		}
		if req.HandOff {
			if err := s.helpers.HandOffStackDeprovision(ctx, wf.ID); err != nil {
				return nil, err
			}
		}
		return &wf, nil
	}

	existing, err := s.helpers.ReusableStackDeprovision(ctx, install, req.RequestID)
	if err != nil {
		return nil, fmt.Errorf("unable to look up running deprovision: %w", err)
	}
	if existing != nil {
		if err := s.approveStackDeprovision(ctx, existing); err != nil {
			return nil, err
		}
		return existing, nil
	}

	hash, err := request.Hash(DeprovisionInstallRequest{})
	if err != nil {
		return nil, err
	}
	workflow, created, err := s.helpers.RunIdempotentInstallWorkflow(ctx, installhelpers.IdempotentInstallWorkflowRequest{
		InstallID:    install.ID,
		WorkflowType: app.WorkflowTypeDeprovision,
		Metadata:     map[string]string{},
		RequestID:    "stack-delete-" + req.RequestID,
		RequestHash:  hash,
		Operation:    "deprovision",
		QueueName:    installhelpers.InstallWorkflowsQueueName,

		SkipAppConfigConflict: true,
	}, &installhelpers.IdempotentInstallWorkflowHooks{
		AfterCreate: func(tx *gorm.DB, wf *app.Workflow) error {
			return tx.Model(&app.Workflow{ID: wf.ID}).
				Update("approval_option", app.InstallApprovalOptionApproveAll).Error
		},
	})
	if err != nil {
		return nil, err
	}
	if created {
		lp := lifecyclephase.New(lifecyclephase.Deprovisioning, "Tearing down components and cloud resources")
		s.db.WithContext(ctx).Model(&app.Install{ID: install.ID}).Updates(map[string]any{"lifecycle_phase": lp})
		s.l.Info("stack delete started install deprovision",
			zap.String("install_id", install.ID), zap.String("workflow_id", workflow.ID))
	}
	return workflow, nil
}

// approveStackDeprovision lets a deprovision started elsewhere run unattended,
// because the stack delete waiting on it cannot answer approvals.
func (s *service) approveStackDeprovision(ctx context.Context, workflow *app.Workflow) error {
	if workflow.Finished || workflow.ApprovalOption == app.InstallApprovalOptionApproveAll {
		return nil
	}
	if err := s.db.WithContext(ctx).Model(&app.Workflow{ID: workflow.ID}).
		Update("approval_option", app.InstallApprovalOptionApproveAll).Error; err != nil {
		return fmt.Errorf("unable to approve running deprovision: %w", err)
	}
	s.markWorkflowApproveAll(ctx, workflow)
	return nil
}

// verifyDeletedInstallPhoneHome reports whether the install is soft-deleted and the
// caller holds the phone home token minted for its stack version. Forgetting an
// install soft-deletes its tokens, so the lookups are unscoped. A live or unknown
// install returns false so the normal path rejects it uniformly.
func (s *service) verifyDeletedInstallPhoneHome(
	ctx context.Context, installID, phoneHomeID, authHeader string,
) (bool, error) {
	var install struct {
		ID        string
		DeletedAt soft_delete.DeletedAt
	}
	if err := s.db.WithContext(ctx).Unscoped().Model(&app.Install{}).Scopes(scopes.WithDisableViews).
		Select("id", "deleted_at").
		Where(app.Install{ID: installID}).
		Limit(1).
		Find(&install).Error; err != nil {
		return false, fmt.Errorf("unable to look up install: %w", err)
	}
	if install.ID == "" || install.DeletedAt == 0 {
		return false, nil
	}

	var stackVersion app.InstallStackVersion
	res := s.db.WithContext(ctx).Unscoped().
		Where(app.InstallStackVersion{InstallID: installID, PhoneHomeID: phoneHomeID}).
		Limit(1).
		Find(&stackVersion)
	if res.Error != nil {
		return false, fmt.Errorf("unable to look up stack version: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return false, rejectPhoneHome(phoneHomeRejectUnknownToken,
			fmt.Errorf("no stack version for install %s", installID))
	}

	switch {
	case stackVersion.PhoneHomeTokenRevokedAt != nil:
		return false, rejectPhoneHome(phoneHomeRejectRevokedVersion,
			fmt.Errorf("phone home token for stack version %s was revoked", stackVersion.ID))
	case stackVersion.PhoneHomeTokenID == "":
		return false, rejectPhoneHome(phoneHomeRejectNoCredential,
			errors.New("stack version has no phone home token"))
	}

	raw := bearerToken(authHeader)
	if raw == "" {
		return false, rejectPhoneHome(phoneHomeRejectMissingToken, errors.New("no bearer token presented"))
	}

	var token app.Token
	res = s.db.WithContext(ctx).Unscoped().
		Where(app.Token{ID: stackVersion.PhoneHomeTokenID, Token: raw}).
		Limit(1).
		Find(&token)
	if res.Error != nil {
		return false, fmt.Errorf("unable to look up phone home token: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return false, rejectPhoneHome(phoneHomeRejectUnknownToken, errors.New("token not recognized"))
	}
	if time.Now().After(token.ExpiresAt) {
		return false, rejectPhoneHome(phoneHomeRejectExpiredToken, errors.New("token is expired"))
	}

	return true, nil
}
