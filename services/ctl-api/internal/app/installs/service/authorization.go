package service

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	installlookup "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

func (s *service) installRoute(router gin.IRouter, operations ...permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.All(func(ctx *gin.Context) ([]authz.Requirement, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return nil, err
		}
		install, err := installlookup.ByRef(ctx.Request.Context(), s.db, orgID, ctx.Param("install_id"))
		if err != nil {
			return nil, err
		}
		for i := range ctx.Params {
			if ctx.Params[i].Key == "install_id" {
				ctx.Params[i].Value = install.ID
			}
		}
		target, err := installlookup.Target(ctx.Request.Context(), s.db, install)
		if err != nil {
			return nil, err
		}
		requirements := make([]authz.Requirement, 0, len(operations))
		for _, operation := range operations {
			requirements = append(requirements, authz.Requirement{Operation: operation, Target: target})
		}
		return requirements, nil
	}, operations...))
}

// appInstallsParent admits an app's install lists to readers of the app or of
// at least one of its installs.
func (s *service) appInstallsParent() require.Rule {
	return require.ParentOrChild(permissions.AppInspect, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		a, err := applookup.ByRef(ctx.Request.Context(), s.db, orgID, ctx.Param("app_id"))
		if err != nil {
			return permissions.Target{}, err
		}
		return applookup.Target(a), nil
	}, permissions.InstallInspect, s.installCollection, func(ctx *gin.Context, selection *authz.Selection) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		var install app.Install
		if err := s.db.WithContext(ctx.Request.Context()).Scopes(scopes.WithDisableViews).
			Scopes(selection.Scope(clause.Column{Table: "installs", Name: "id"})).
			Where(&app.Install{OrgID: orgID, AppID: ctx.Param("app_id")}, "OrgID", "AppID").Take(&install).Error; err != nil {
			return permissions.Target{}, err
		}
		return installlookup.Target(ctx.Request.Context(), s.db, &install)
	})
}

// installWorkflowsParent admits an install's workflow list to readers of the
// install or of at least one of its workflows.
func (s *service) installWorkflowsParent() require.Rule {
	return require.ParentOrChild(permissions.InstallInspect, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		install, err := installlookup.ByRef(ctx.Request.Context(), s.db, orgID, ctx.Param("install_id"))
		if err != nil {
			return permissions.Target{}, err
		}
		return installlookup.Target(ctx.Request.Context(), s.db, install)
	}, permissions.WorkflowInspect, s.workflowCollection, func(ctx *gin.Context, selection *authz.Selection) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		var workflow app.Workflow
		if err := s.db.WithContext(ctx.Request.Context()).Scopes(selection.Scope(clause.Column{Table: "install_workflows", Name: "id"})).
			Where(&app.Workflow{OrgID: orgID, OwnerType: "installs", OwnerID: ctx.Param("install_id")}, "OrgID", "OwnerType", "OwnerID").
			Take(&workflow).Error; err != nil {
			return permissions.Target{}, err
		}
		return installlookup.WorkflowTarget(ctx.Request.Context(), s.db, orgID, workflow.ID)
	})
}

func (s *service) installCollection(ctx *gin.Context) (*authz.Resources, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if ref := ctx.Param("app_id"); ref != "" {
		a, err := applookup.ByRef(ctx.Request.Context(), s.db, orgID, ref)
		if err != nil {
			return nil, err
		}
		for i := range ctx.Params {
			if ctx.Params[i].Key == "app_id" {
				ctx.Params[i].Value = a.ID
			}
		}
		cctx.SetResolvedAppGinContext(ctx, a.ID, a)
	}
	return installlookup.Resources(ctx.Request.Context(), s.db, orgID)
}

func (s *service) installCreationTarget(ctx *gin.Context) (permissions.Target, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return permissions.Target{}, err
	}
	ref := ctx.Param("app_id")
	if ref == "" {
		var req CreateInstallV2Request
		if err := ctx.ShouldBindBodyWithJSON(&req); err != nil {
			return permissions.Target{}, stderr.NewInvalidRequest(err)
		}
		if err := req.Validate(s.v); err != nil {
			return permissions.Target{}, err
		}
		ref = req.AppID
	}
	a, err := applookup.ByRef(ctx.Request.Context(), s.db, orgID, ref)
	if err != nil {
		return permissions.Target{}, err
	}
	cctx.SetResolvedAppGinContext(ctx, ref, a)
	for i := range ctx.Params {
		if ctx.Params[i].Key == "app_id" {
			ctx.Params[i].Value = a.ID
		}
	}
	return applookup.Target(a), nil
}

// Standalone history URLs derive their install from the stored child record.
func (s *service) installHistoryTarget(ctx *gin.Context) (permissions.Target, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return permissions.Target{}, err
	}
	var installID, recordID string
	if id := ctx.Param("stack_id"); id != "" {
		var stack app.InstallStack
		if err := s.db.WithContext(ctx.Request.Context()).Where(app.InstallStack{ID: id, OrgID: orgID}).Take(&stack).Error; err != nil {
			return permissions.Target{}, err
		}
		installID, recordID = stack.InstallID, stack.ID
	} else {
		var run app.InstallSandboxRun
		if err := s.db.WithContext(ctx.Request.Context()).Where(app.InstallSandboxRun{ID: ctx.Param("run_id"), OrgID: orgID}).Take(&run).Error; err != nil {
			return permissions.Target{}, err
		}
		installID, recordID = run.InstallID, run.ID
	}
	return installlookup.HistoryTarget(ctx.Request.Context(), s.db, orgID, installID, recordID)
}
