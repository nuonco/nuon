package service

import (
	"encoding/json"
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

type RestartInstallReconcileCycleRequest struct {
	StartInstallReconcileRequest
	ExpectedWorkflowID string `json:"expected_workflow_id" validate:"required"`
}

type RetryInstallReconcileCycleRequest struct {
	RequestID          string `json:"request_id" validate:"required,max=255"`
	ExpectedWorkflowID string `json:"expected_workflow_id" validate:"required"`
}

type CancelInstallReconcileCycleRequest struct {
	ExpectedWorkflowID string `json:"expected_workflow_id" validate:"required"`
}

type ReconcileCycleResponse struct {
	CycleID    string `json:"cycle_id"`
	WorkflowID string `json:"workflow_id"`
	Restarting bool   `json:"restarting"`
}

func (s *service) bindCycleRequest(ctx *gin.Context, req any) bool {
	decoder := json.NewDecoder(ctx.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return false
	}
	if err := s.v.Struct(req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(validatorPkg.FormatValidationError(err)))
		return false
	}
	return true
}

type SetInstallReconcileModeRequest syncstatus.SetReconcileModeRequest

type SetInstallReconcileFreezeRequest syncstatus.SetFreezeRequest

// @ID GetReleasedReconcileFreezes
// @Summary List released freezes and their revisions, newest release first
// @Param install_id path string true "Install ID"
// @Param before query string false "Previous page's last freeze ID"
// @Tags installs
// @Produce json
// @Security APIKey
// @Security OrgID
// @Failure 400,401,403,404,500 {object} stderr.ErrResponse
// @Success 200 {object} syncstatus.FreezeHistory
// @Router /v1/installs/{install_id}/reconcile/freezes [get]
func (s *service) GetReleasedReconcileFreezes(ctx *gin.Context) {
	install, ok := s.reconcileInstall(ctx)
	if !ok {
		return
	}
	page, err := s.syncStatus.ReleasedFreezes(ctx, install, ctx.Query("before"))
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, page)
}

// @ID SetInstallReconcileFreeze
// @Summary Create, edit, or release a freeze for future cycles
// @Param install_id path string true "Install ID"
// @Param req body SetInstallReconcileFreezeRequest true "Freeze scope or release with expected freeze ID"
// @Tags installs
// @Accept json
// @Produce json
// @Security APIKey
// @Security OrgID
// @Failure 400,401,403,404,409,500 {object} stderr.ErrResponse
// @Success 200 {object} InstallReconcile
// @Router /v1/installs/{install_id}/reconcile/freezes [post]
func (s *service) SetInstallReconcileFreeze(ctx *gin.Context) {
	install, ok := s.reconcileInstall(ctx)
	var req SetInstallReconcileFreezeRequest
	if !ok || !s.bindCycleRequest(ctx, &req) {
		return
	}
	view, err := s.syncStatus.SetFreeze(ctx, install, (*syncstatus.SetFreezeRequest)(&req))
	if err != nil {
		ctx.Error(err)
		return
	}
	s.logFlowAPIAction(ctx, "install.reconcile_freeze_updated", zap.String("install_id", install.ID), zap.String("resource_id", req.ResourceID), zap.String("scope", req.Scope))
	ctx.JSON(http.StatusOK, view)
}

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

func (s *service) cycleInstall(ctx *gin.Context) (*app.Install, bool) {
	install, ok := s.reconcileInstall(ctx)
	if !ok {
		return nil, false
	}
	if err := syncstatus.RequireReconcileMode(install.EffectiveReconcileMode()); err != nil {
		ctx.Error(err)
		return nil, false
	}
	return install, true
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
// @Summary List reconcile cycle summaries, newest first
// @Param install_id path string true "install ID"
// @Param resource_id query string false "Resource ID"
// @Param before query string false "Cycle ID from the previous page"
// @Tags installs
// @Produce json
// @Security APIKey
// @Security OrgID
// @Success 200 {object} syncstatus.ReconcileHistory
// @Failure 404 {object} stderr.ErrResponse
// @Failure 500 {object} stderr.ErrResponse
// @Router /v1/installs/{install_id}/reconcile/cycles [get]
func (s *service) GetInstallReconcileHistory(ctx *gin.Context) {
	install, ok := s.reconcileInstall(ctx)
	if !ok {
		return
	}
	history, err := s.syncStatus.ReadReconcileHistory(ctx, install, ctx.Query("resource_id"), ctx.Query("before"))
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, history)
}

// @ID GetInstallReconcileResourceAttempts
// @Summary List resource attempts grouped by cycle, newest cycles first
// @Param install_id path string true "Install ID"
// @Param resource_id path string true "Install resource ID"
// @Param before query string false "Cycle ID from the previous page"
// @Param failures query boolean false "Only failed attempts, excluding internal retries"
// @Tags installs
// @Produce json
// @Security APIKey
// @Security OrgID
// @Success 200 {object} syncstatus.ReconcileHistory
// @Failure 404,500 {object} stderr.ErrResponse
// @Router /v1/installs/{install_id}/reconcile/resources/{resource_id}/attempts [get]
func (s *service) GetInstallReconcileResourceAttempts(ctx *gin.Context) {
	install, ok := s.reconcileInstall(ctx)
	if !ok {
		return
	}
	history, err := s.syncStatus.ReadResourceAttempts(ctx, install, ctx.Param("resource_id"), ctx.Query("before"), ctx.Query("failures") == "true")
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
// @Description Starts a cycle from the reviewed stage and target. Returns 200 on replay or 409 if the target changed or a deployment is active.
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
// @Success 200 {object} ReconcileCycleResponse
// @Success 201 {object} ReconcileCycleResponse
// @Router /v1/installs/{install_id}/reconcile/cycles [post]
func (s *service) StartInstallReconcile(ctx *gin.Context) {
	install, ok := s.cycleInstall(ctx)
	if !ok {
		return
	}
	var req StartInstallReconcileRequest
	if s.bindCycleRequest(ctx, &req) {
		result, err := s.syncStatus.StartReconcile(ctx, install.OrgID, install.ID, (*syncstatus.StartReconcileRequest)(&req))
		s.respondCycle(ctx, install, req.Stage, result, err)
	}
}

// @ID RestartInstallReconcileCycle
// @Summary Stop gracefully and start a new cycle on the latest target. Returns the stopping cycle and workflow IDs.
// @Param install_id path string true "Install ID"
// @Param cycle_id path string true "Active cycle ID"
// @Param req body RestartInstallReconcileCycleRequest true "Input"
// @Tags installs
// @Accept json
// @Produce json
// @Security APIKey
// @Security OrgID
// @Success 202 {object} ReconcileCycleResponse
// @Failure 400,401,403,404,409,500 {object} stderr.ErrResponse
// @Router /v1/installs/{install_id}/reconcile/cycles/{cycle_id}/restart [post]
func (s *service) RestartInstallReconcileCycle(ctx *gin.Context) {
	install, ok := s.cycleInstall(ctx)
	var body RestartInstallReconcileCycleRequest
	if !ok || !s.bindCycleRequest(ctx, &body) {
		return
	}
	result, err := s.syncStatus.RestartReconcile(ctx, install, ctx.Param("cycle_id"), body.ExpectedWorkflowID, (*syncstatus.StartReconcileRequest)(&body.StartInstallReconcileRequest))
	s.respondCycle(ctx, install, body.Stage, result, err)
}

// @ID RetryInstallReconcileCycle
// @Summary Retry the latest failed cycle on its pinned target
// @Param install_id path string true "Install ID"
// @Param cycle_id path string true "Failed cycle ID"
// @Param req body RetryInstallReconcileCycleRequest true "Input"
// @Tags installs
// @Accept json
// @Produce json
// @Security APIKey
// @Security OrgID
// @Success 200,201 {object} ReconcileCycleResponse
// @Failure 400,401,403,404,409,500 {object} stderr.ErrResponse
// @Router /v1/installs/{install_id}/reconcile/cycles/{cycle_id}/retry [post]
func (s *service) RetryInstallReconcileCycle(ctx *gin.Context) {
	install, ok := s.cycleInstall(ctx)
	var body RetryInstallReconcileCycleRequest
	if !ok || !s.bindCycleRequest(ctx, &body) {
		return
	}
	var cycle app.InstallReconcileCycle
	err := s.db.WithContext(ctx).Where(app.InstallReconcileCycle{ID: ctx.Param("cycle_id"), OrgID: install.OrgID, InstallID: install.ID}).Take(&cycle).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		ctx.Error(stderr.ErrNotFound{Err: err, Description: "Reconcile cycle not found."})
		return
	}
	if err != nil {
		ctx.Error(err)
		return
	}
	result, err := s.syncStatus.RetryReconcile(ctx, install, &cycle, body.ExpectedWorkflowID, body.RequestID)
	s.respondCycle(ctx, install, cycle.Stage, result, err)
}

// @ID CancelInstallReconcileCycle
// @Summary Cancel the active attempt without requesting a restart
// @Param install_id path string true "Install ID"
// @Param cycle_id path string true "Active cycle ID"
// @Param req body CancelInstallReconcileCycleRequest true "Input"
// @Tags installs
// @Accept json
// @Produce json
// @Security APIKey
// @Security OrgID
// @Success 202 {object} app.EmptyResponse
// @Failure 400,401,403,404,409,500 {object} stderr.ErrResponse
// @Router /v1/installs/{install_id}/reconcile/cycles/{cycle_id}/cancel [post]
func (s *service) CancelInstallReconcileCycle(ctx *gin.Context) {
	install, ok := s.reconcileInstall(ctx)
	var body CancelInstallReconcileCycleRequest
	if !ok || !s.bindCycleRequest(ctx, &body) {
		return
	}
	active, err := s.syncStatus.LatestReconcileCycle(ctx, install)
	if err != nil {
		ctx.Error(err)
		return
	}
	if active == nil || !active.Active || active.RestartStage != 0 || active.ID != ctx.Param("cycle_id") || active.WorkflowID != body.ExpectedWorkflowID {
		ctx.Error(stderr.ErrConflict{Err: errors.New("stale cancellation"), Description: "Review the active cycle before cancelling."})
		return
	}
	if err := s.cancelSingleWorkflow(ctx, install.OrgID, active.WorkflowID); err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusAccepted, app.EmptyResponse{})
}

func (s *service) respondCycle(ctx *gin.Context, install *app.Install, stage int, result *syncstatus.StartReconcileResult, err error) {
	if err != nil {
		ctx.Error(err)
		return
	}
	status := http.StatusOK
	if result.Restarting {
		status = http.StatusAccepted
		s.logFlowAPIAction(ctx, "workflow.reconcile_restart_requested",
			zap.String("workflow_id", result.WorkflowID), zap.String("install_id", install.ID),
			zap.Int("stage", stage))
	} else if result.Created {
		status = http.StatusCreated
		s.logFlowAPIAction(ctx, "workflow.reconcile_requested",
			zap.String("workflow_id", result.WorkflowID), zap.String("install_id", install.ID),
			zap.Int("stage", stage), zap.Int("resources", len(result.Resources)))
	}
	ctx.JSON(status, ReconcileCycleResponse{CycleID: result.CycleID, WorkflowID: result.WorkflowID, Restarting: result.Restarting})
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
// @Router /v1/installs/{install_id}/reconcile [patch]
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
