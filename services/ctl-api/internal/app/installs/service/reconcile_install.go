package service

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	validatorPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/validator"
)

type InstallReconcile = syncstatus.InstallReconcile
type InstallReconcileResource = syncstatus.InstallReconcileResource
type InstallReconcileRun = syncstatus.InstallReconcileRun
type InstallReconcileHook = syncstatus.InstallReconcileHook
type InstallReconcileWorkflowRef = syncstatus.InstallReconcileWorkflowRef

type StartInstallReconcileRequest syncstatus.StartReconcileRequest

func (r *StartInstallReconcileRequest) Validate(v *validator.Validate) error {
	if err := v.Struct(r); err != nil {
		return validatorPkg.FormatValidationError(err)
	}
	return nil
}

type SetInstallReconcileModeRequest syncstatus.SetReconcileModeRequest

func (r *SetInstallReconcileModeRequest) Validate(v *validator.Validate) error {
	if err := v.Struct(r); err != nil {
		return validatorPkg.FormatValidationError(err)
	}
	return nil
}

func (s *service) reconcileInstall(ctx *gin.Context) (*app.Install, bool) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return nil, false
	}
	enabled, err := s.featuresClient.OrgHasFeature(ctx, org.ID, app.OrgFeatureReconcile)
	if err != nil {
		ctx.Error(err)
		return nil, false
	}
	if !enabled {
		ctx.Error(stderr.ErrNotFound{Err: fmt.Errorf("reconcile is not enabled for org %s", org.ID), Description: "Reconcile is not enabled for this organization."})
		return nil, false
	}
	var install app.Install
	if err := s.db.WithContext(ctx).Where(app.Install{ID: ctx.Param("install_id"), OrgID: org.ID}).First(&install).Error; err != nil {
		ctx.Error(stderr.ErrNotFound{Err: err, Description: "install not found"})
		return nil, false
	}
	return &install, true
}

// @ID GetInstallReconcile
// @Summary get the live reconcile view for an install
// @Description Returns each resource's live sync state, stage, scan time and lifecycle hooks, the desired app branch run and inputs revision, and the latest reconcile run with per-resource phases while it is active. Requires the reconcile org feature.
// @Param install_id path string true "install ID"
// @Tags installs
// @Accept json
// @Produce json
// @Security APIKey
// @Security OrgID
// @Failure 400 {object} stderr.ErrResponse
// @Failure 401 {object} stderr.ErrResponse
// @Failure 403 {object} stderr.ErrResponse
// @Failure 404 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Success 200 {object} InstallReconcile
// @Router /v1/installs/{install_id}/reconcile [get]
func (s *service) GetInstallReconcile(ctx *gin.Context) {
	install, ok := s.reconcileInstall(ctx)
	if !ok {
		return
	}
	view, err := s.syncStatus.ReadReconcileSummary(ctx, install)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, view)
}

// @ID GetInstallReconcileHistory
// @Summary List reconcile cycles and attempts, newest first
// @Param install_id path string true "install ID"
// @Param resource_id query string false "Resource ID"
// @Param before query string false "Cycle ID from the previous page"
// @Param failures query boolean false "Only failed attempts, excluding internal retries"
// @Param summary query boolean false "Only the latest failure and failure count per workflow"
// @Tags installs
// @Produce json
// @Security APIKey
// @Security OrgID
// @Success 200 {object} syncstatus.ReconcileHistory
// @Failure 404 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/installs/{install_id}/reconcile/history [get]
func (s *service) GetInstallReconcileHistory(ctx *gin.Context) {
	install, ok := s.reconcileInstall(ctx)
	if !ok {
		return
	}
	history, err := s.syncStatus.ReadReconcileHistory(ctx, install, ctx.Query("resource_id"), ctx.Query("before"), ctx.Query("failures") == "true", ctx.Query("summary") == "true")
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, history)
}

// @ID GetInstallReconcileCycle
// @Summary Get a reconcile cycle with its pinned evidence and attempts
// @Param install_id path string true "Install ID"
// @Param cycle_id path string true "Cycle ID"
// @Tags installs
// @Produce json
// @Security APIKey
// @Security OrgID
// @Success 200 {object} InstallReconcileRun
// @Failure 404 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/installs/{install_id}/reconcile/cycles/{cycle_id} [get]
func (s *service) GetInstallReconcileCycle(ctx *gin.Context) {
	install, ok := s.reconcileInstall(ctx)
	if !ok {
		return
	}
	cycle, err := s.syncStatus.ReadReconcileCycle(ctx, install, ctx.Param("cycle_id"))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		ctx.Error(stderr.ErrNotFound{Err: err, Description: "Reconcile cycle not found."})
		return
	}
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, cycle)
}

// @ID StartInstallReconcile
// @Summary reconcile an install from a stage onward
// @Description Starts a reconcile workflow that deploys every drifted resource from the given stage onward in dependency order, skipping resources that are in sync when their turn comes. Fails with 409 when the desired app config or inputs moved since the caller read them, or when other deployments are running. With restart set and a reconcile already running, stops that run gracefully and starts a new one from the given stage once it has stopped, returning 202 with the stopping run's ID. While the run is active, other deployments on the install fail with 409. Requires the reconcile org feature.
// @Param install_id path string true "install ID"
// @Param req body StartInstallReconcileRequest true "Input"
// @Tags installs
// @Accept json
// @Produce json
// @Security APIKey
// @Security OrgID
// @Failure 400 {object} stderr.ErrResponse
// @Failure 401 {object} stderr.ErrResponse
// @Failure 403 {object} stderr.ErrResponse
// @Failure 404 {object} stderr.ErrResponse
// @Failure 409 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Success 200 {object} app.WorkflowResponse
// @Success 201 {object} app.WorkflowResponse
// @Success 202 {object} app.WorkflowResponse
// @Router /v1/installs/{install_id}/reconcile [post]
func (s *service) StartInstallReconcile(ctx *gin.Context) {
	install, ok := s.reconcileInstall(ctx)
	if !ok {
		return
	}
	var req StartInstallReconcileRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	if err := req.Validate(s.v); err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}
	result, err := s.syncStatus.StartReconcile(ctx, install.OrgID, install.ID, (*syncstatus.StartReconcileRequest)(&req))
	if err != nil {
		ctx.Error(err)
		return
	}
	status := http.StatusOK
	if result.Restarting {
		status = http.StatusAccepted
		s.logFlowAPIAction(ctx, "workflow.reconcile_restart_requested",
			zap.String("workflow_id", result.WorkflowID), zap.String("install_id", install.ID),
			zap.Int("stage", req.Stage))
	} else if result.Created {
		status = http.StatusCreated
		s.logFlowAPIAction(ctx, "workflow.reconcile_requested",
			zap.String("workflow_id", result.WorkflowID), zap.String("install_id", install.ID),
			zap.Int("stage", req.Stage), zap.Int("resources", len(result.Resources)))
	}
	ctx.JSON(status, app.WorkflowResponse{WorkflowID: result.WorkflowID})
}

// @ID SetInstallReconcileMode
// @Summary set the reconcile mode for an install
// @Description Switches an install between off, manual, and continuous reconcile mode. Entering manual or continuous mode pauses ad-hoc deployments and deploy runbooks, gracefully cancelling any active ones when cancel_active_deployments is true. Requires the reconcile org feature.
// @Param install_id path string true "install ID"
// @Param req body SetInstallReconcileModeRequest true "Input"
// @Tags installs
// @Accept json
// @Produce json
// @Security APIKey
// @Security OrgID
// @Failure 400 {object} stderr.ErrResponse
// @Failure 401 {object} stderr.ErrResponse
// @Failure 403 {object} stderr.ErrResponse
// @Failure 404 {object} stderr.ErrResponse
// @Failure 409 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Success 200 {object} InstallReconcile
// @Router /v1/installs/{install_id}/reconcile/mode [patch]
func (s *service) SetInstallReconcileMode(ctx *gin.Context) {
	install, ok := s.reconcileInstall(ctx)
	if !ok {
		return
	}
	var req SetInstallReconcileModeRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	if err := req.Validate(s.v); err != nil {
		ctx.Error(stderr.ErrUser{Err: err, Description: err.Error()})
		return
	}
	view, err := s.syncStatus.SetReconcileMode(ctx, install.OrgID, install.ID, (*syncstatus.SetReconcileModeRequest)(&req))
	if err != nil {
		ctx.Error(err)
		return
	}
	s.logFlowAPIAction(ctx, "install.reconcile_mode_updated",
		zap.String("install_id", install.ID),
		zap.String("mode", string(req.Mode)))
	ctx.JSON(http.StatusOK, view)
}
