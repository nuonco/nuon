package service

import (
	"context"
	"errors"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	installlookup "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (s *service) appRoute(router gin.IRouter, operation permissions.OperationID) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		parent, err := applookup.ByRef(ctx.Request.Context(), s.db, orgID, ctx.Param("app_id"))
		if err != nil {
			return permissions.Target{}, err
		}
		setParam(ctx, "app_id", parent.ID)
		cctx.SetResolvedAppGinContext(ctx, parent.ID, parent)
		if ref := ctx.Param("runbook_id"); ref != "" {
			runbook, err := s.appRunbook(ctx.Request.Context(), orgID, parent.ID, ref)
			if err != nil {
				return permissions.Target{}, err
			}
			setParam(ctx, "runbook_id", runbook.ID)
		}
		return applookup.Target(parent), nil
	}))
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

// Run history preserves org-wide access to retained records; narrower grants
// still require live install and app ancestry.
func (s *service) runHistoryRoute(router gin.IRouter) *gin.RouterGroup {
	return require.NativeRoute(router, require.Point(permissions.InstallRunbookInspect, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		installID, recordID := ctx.Param("install_id"), ctx.Param("run_id")
		if recordID != "" {
			var run app.InstallRunbookRun
			if err := s.db.WithContext(ctx.Request.Context()).Where(&app.InstallRunbookRun{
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

// appRunbook returns the app's runbook with ID ref, or else its runbook named
// ref. Names are unique within an app, but a name may equal another ID.
func (s *service) appRunbook(ctx context.Context, orgID, appID, ref string) (*app.Runbook, error) {
	var runbook app.Runbook
	err := s.db.WithContext(ctx).Where(&app.Runbook{OrgID: orgID, AppID: appID, ID: ref}, "OrgID", "AppID", "ID").Take(&runbook).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = s.db.WithContext(ctx).Where(&app.Runbook{OrgID: orgID, AppID: appID, Name: ref}, "OrgID", "AppID", "Name").Take(&runbook).Error
	}
	if err != nil {
		return nil, err
	}
	return &runbook, nil
}
