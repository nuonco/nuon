package service

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/lifecyclephase"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/request"
)

type InstallPhoneHomeDeprovisionRequest struct {
	// RequestID identifies one stack delete. A retried delete sends a new ID and
	// starts a new deprovision; re-sending the same ID reports on the first one.
	RequestID string `json:"request_id" validate:"required,max=200"`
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

	hash, err := request.Hash(DeprovisionInstallRequest{})
	if err != nil {
		ctx.Error(err)
		return
	}
	workflow, created, err := s.helpers.RunIdempotentInstallWorkflow(wfCtx, installhelpers.IdempotentInstallWorkflowRequest{
		InstallID:    install.ID,
		WorkflowType: app.WorkflowTypeDeprovision,
		Metadata:     map[string]string{},
		RequestID:    "stack-delete-" + req.RequestID,
		RequestHash:  hash,
		Operation:    "deprovision",
		QueueName:    installhelpers.InstallWorkflowsQueueName,
	}, &installhelpers.IdempotentInstallWorkflowHooks{
		AfterCreate: func(tx *gorm.DB, wf *app.Workflow) error {
			return tx.Model(&app.Workflow{ID: wf.ID}).
				Update("approval_option", app.InstallApprovalOptionApproveAll).Error
		},
	})
	if err != nil {
		ctx.Error(err)
		return
	}
	if created {
		lp := lifecyclephase.New(lifecyclephase.Deprovisioning, "Tearing down components and cloud resources")
		s.db.WithContext(ctx).Model(&app.Install{ID: install.ID}).Updates(map[string]any{"lifecycle_phase": lp})
		s.l.Info("stack delete started install deprovision",
			zap.String("install_id", install.ID), zap.String("workflow_id", workflow.ID))
	}

	var current app.Workflow
	if err := s.db.WithContext(ctx).Where(app.Workflow{ID: workflow.ID}).First(&current).Error; err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, InstallPhoneHomeDeprovisionResponse{
		WorkflowID: current.ID,
		Status:     current.Status.Status,
		Finished:   current.Finished,
	})
}
