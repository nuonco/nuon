package service

import (
	"slices"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	installlookup "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/ownership"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (s *service) actionRoute(router gin.IRouter, operation permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(operation, s.actionTarget))
}

// Definition capabilities cover an app's action catalog. Standalone child URLs
// derive that app from the stored record; qualified URLs must agree with it.
func (s *service) actionTarget(ctx *gin.Context) (permissions.Target, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return permissions.Target{}, err
	}
	var parent *app.App
	if ref := ctx.Param("app_id"); ref != "" {
		parent, err = applookup.ByRef(ctx.Request.Context(), s.db, orgID, ref)
		if err != nil {
			return permissions.Target{}, err
		}
		setParam(ctx, "app_id", parent.ID)
		cctx.SetResolvedAppGinContext(ctx, parent.ID, parent)
	}
	query := s.db.WithContext(ctx.Request.Context()).Where(&app.ActionWorkflow{OrgID: orgID}, "OrgID")
	if parent != nil {
		query = query.Where(&app.ActionWorkflow{AppID: parent.ID}, "AppID")
	}
	var action app.ActionWorkflow
	for _, param := range []string{"action_id", "action_workflow_id"} {
		if ref := ctx.Param(param); ref != "" {
			var candidates []app.ActionWorkflow
			if err := query.Where(s.db.Where(&app.ActionWorkflow{ID: ref}, "ID").Or(&app.ActionWorkflow{Name: ref}, "Name")).
				Order("id").Find(&candidates).Error; err != nil {
				return permissions.Target{}, err
			}
			if i := slices.IndexFunc(candidates, func(a app.ActionWorkflow) bool { return a.ID == ref }); i >= 0 {
				candidates = candidates[i : i+1]
			}
			authority, err := authz.RequestAuthority(ctx.Request.Context())
			if err != nil {
				return permissions.Target{}, err
			}
			action, err = require.VisibleMatch(authority, permissions.ActionInspect, candidates, func(a app.ActionWorkflow) permissions.Target {
				return permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
					Scope: permissions.Scope{Kind: permissions.KindApp, OrgID: a.OrgID, ID: a.AppID}, AppID: a.AppID,
				}}
			})
			if err != nil {
				return permissions.Target{}, err
			}
			setParam(ctx, param, action.ID)
		}
	}
	for _, param := range []string{"action_config_id", "action_workflow_config_id"} {
		if id := ctx.Param(param); id != "" {
			var config app.ActionWorkflowConfig
			if err := s.db.WithContext(ctx.Request.Context()).Where(&app.ActionWorkflowConfig{ID: id, OrgID: orgID}, "ID", "OrgID").Take(&config).Error; err != nil {
				return permissions.Target{}, err
			}
			if err := query.Where(&app.ActionWorkflow{ID: config.ActionWorkflowID}, "ID").Take(&action).Error; err != nil {
				return permissions.Target{}, err
			}
		}
	}
	if action.ID != "" {
		parent, err = s.findAppByID(ctx.Request.Context(), orgID, action.AppID)
		if err != nil {
			return permissions.Target{}, err
		}
	}
	if parent == nil {
		return permissions.Target{}, gorm.ErrRecordNotFound
	}
	return applookup.Target(parent), nil
}

func (s *service) installRoute(router gin.IRouter, operation permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		install, err := installlookup.ByRef(ctx.Request.Context(), s.db, orgID, ctx.Param("install_id"))
		if err != nil {
			return permissions.Target{}, err
		}
		setParam(ctx, "install_id", install.ID)
		return installlookup.Target(ctx.Request.Context(), s.db, install)
	}))
}

// Run history uses persisted ownership so org-wide grants can reach retained
// records even after their install or app is deleted.
func (s *service) runHistoryRoute(router gin.IRouter, operation permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		installID, recordID := ctx.Param("install_id"), ctx.Param("run_id")
		if recordID != "" {
			var run app.InstallActionWorkflowRun
			if err := s.db.WithContext(ctx.Request.Context()).Where(&app.InstallActionWorkflowRun{
				ID: recordID, OrgID: orgID, InstallID: installID,
			}, "ID", "OrgID", "InstallID").Take(&run).Error; err != nil {
				return permissions.Target{}, err
			}
		} else {
			recordID = installID
		}
		return installlookup.HistoryTarget(ctx.Request.Context(), s.db, orgID, installID, recordID)
	}))
}

func setParam(ctx *gin.Context, name, id string) {
	for i := range ctx.Params {
		if ctx.Params[i].Key == name {
			ctx.Params[i].Value = id
		}
	}
}

func (s *service) executionConfigTarget(ctx *gin.Context) (permissions.Target, error) {
	parent, err := s.actionTarget(ctx)
	if err != nil {
		return permissions.Target{}, err
	}
	id := ctx.Param("action_workflow_config_id")
	if id == "" {
		id = ctx.Param("action_workflow_id")
	}
	runner, _ := cctx.RunnerFromContext(ctx)
	return ownership.ExecutionConfigTarget(ctx.Request.Context(), s.db, parent.OrgID, parent.ID, id, runner)
}

func (s *service) executionStepTarget(ctx *gin.Context) (permissions.Target, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return permissions.Target{}, err
	}
	var step app.InstallActionWorkflowRunStep
	if err := s.db.WithContext(ctx.Request.Context()).Select("id", "install_action_workflow_run_id").Where(app.InstallActionWorkflowRunStep{
		ID: ctx.Param("step_id"), OrgID: orgID,
	}, "ID", "OrgID").Take(&step).Error; err != nil {
		return permissions.Target{}, err
	}
	var run app.InstallActionWorkflowRun
	if err := s.db.WithContext(ctx.Request.Context()).Where(app.InstallActionWorkflowRun{
		ID: step.InstallActionWorkflowRunID, InstallID: ctx.Param("install_id"), OrgID: orgID,
	}, "ID", "InstallID", "OrgID").Take(&run).Error; err != nil {
		return permissions.Target{}, err
	}
	// Deployed runners send the action definition ID for configured runs and
	// the run ID for ad-hoc runs. Both must identify this step's persisted parent.
	if ref := ctx.Param("workflow_run_id"); ref != run.ID {
		var config app.ActionWorkflowConfig
		if err := s.db.WithContext(ctx.Request.Context()).Select("id").Where(app.ActionWorkflowConfig{
			ID: run.ActionWorkflowConfigID.String, ActionWorkflowID: ref, OrgID: orgID,
		}, "ID", "ActionWorkflowID", "OrgID").Take(&config).Error; err != nil {
			return permissions.Target{}, err
		}
	}
	return ownership.Target(ownership.Owner(ctx.Request.Context(), s.db, orgID, "install_action_workflow_runs"), permissions.KindOperation, run.ID)
}
