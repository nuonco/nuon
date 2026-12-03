package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	flowclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/flow/client"
)

const cancelAppBranchWorkflowTimeout = 20 * time.Second

// @ID						DeleteAppBranch
// @Summary				delete an app branch
// @Description			Deletes an app branch and all associated configs, runs, and install group runs.
// @Tags					apps
// @Param					app_id			path	string	true	"app ID"
// @Param					app_branch_id	path	string	true	"app branch ID"
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	app.EmptyResponse
// @Router					/v1/apps/{app_id}/branches/{app_branch_id} [DELETE]
func (s *service) DeleteAppBranch(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	appID := ctx.Param("app_id")
	appBranchID := ctx.Param("app_branch_id")

	var branch app.AppBranch
	res := s.db.WithContext(ctx).
		Where(app.AppBranch{
			OrgID: org.ID,
			AppID: appID,
		}).
		First(&branch, "id = ?", appBranchID)
	if res.Error != nil {
		ctx.Error(fmt.Errorf("unable to find app branch: %w", res.Error))
		return
	}

	authority, err := authz.RequestAuthority(ctx.Request.Context())
	if err != nil {
		ctx.Error(err)
		return
	}
	if err := s.db.WithContext(ctx.Request.Context()).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		var connections []app.InstallAppBranchConnection
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where(app.InstallAppBranchConnection{OrgID: org.ID, AppBranchID: branch.ID, Active: true}).Find(&connections).Error; err != nil {
			return err
		}
		ids := make([]string, 0, len(connections))
		for _, connection := range connections {
			var install app.Install
			if err := tx.Where(app.Install{ID: connection.InstallID, OrgID: org.ID, AppID: appID}).Take(&install).Error; err != nil {
				return err
			}
			if _, err := authority.Require(authz.Requirement{Operation: permissions.InstallConfigure, Target: permissions.Target{
				ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindInstall, OrgID: org.ID, ID: install.ID}, AppID: appID, InstallID: install.ID},
			}}); err != nil {
				return stderr.ErrNotFound{Err: err, Description: "install not found"}
			}
			ids = append(ids, connection.ID)
		}

		if err := s.cancelOpenAppBranchWorkflows(ctx, &branch); err != nil {
			return err
		}

		if err := tx.Model(&app.InstallAppBranchConnection{}).
			Where("id IN ?", ids).
			Where(app.InstallAppBranchConnection{
				AppBranchID: appBranchID,
				Active:      true,
			}).
			Updates(map[string]interface{}{
				"active":         false,
				"deactivated_at": now,
			}).Error; err != nil {
			return fmt.Errorf("unable to deactivate install branch connections: %w", err)
		}

		if err := tx.Delete(&branch).Error; err != nil {
			return fmt.Errorf("unable to delete app branch: %w", err)
		}

		return nil
	}); err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, app.EmptyResponse{})
}

func (s *service) cancelOpenAppBranchWorkflows(ctx *gin.Context, branch *app.AppBranch) error {
	var workflows []app.Workflow
	err := s.db.WithContext(ctx).
		Where(&app.Workflow{
			OwnerID:   branch.ID,
			OwnerType: appBranchWorkflowOwnerType,
			OrgID:     branch.OrgID,
		}).
		Where("status->>'status' IN ?", []string{
			string(app.StatusPending),
			string(app.StatusInProgress),
			string(app.AwaitingApproval),
			"awaiting-approval",
			string(app.StatusFailedPendingRetry),
		}).
		Find(&workflows).Error
	if err != nil {
		return fmt.Errorf("unable to list app branch workflows: %w", err)
	}

	for i := range workflows {
		if err := s.cancelAppBranchWorkflow(ctx, &workflows[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *service) cancelAppBranchWorkflow(ctx context.Context, obj *app.Workflow) error {
	if obj.Status.Status == app.StatusPending {
		return s.markAppBranchWorkflowCancelled(ctx, obj)
	}

	cancelCtx, cancel := context.WithTimeout(ctx, cancelAppBranchWorkflowTimeout)
	defer cancel()

	_, err := s.flowsClient.CancelWorkflow(cancelCtx, &flowclient.CancelWorkflowRequest{
		InstallWorkflowID: obj.ID,
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return s.markAppBranchWorkflowCancelled(ctx, obj)
		}
		return fmt.Errorf("unable to cancel workflow %s: %w", obj.ID, err)
	}
	return nil
}

func (s *service) markAppBranchWorkflowCancelled(ctx context.Context, obj *app.Workflow) error {
	obj.Status = app.NewCompositeStatus(ctx, app.StatusCancelled)
	obj.FinishedAt = time.Now()

	res := s.db.WithContext(ctx).Model(obj).
		Where(&app.Workflow{OrgID: obj.OrgID}, "OrgID").
		Select("status", "finished_at").
		Updates(obj)
	if res.Error != nil {
		return fmt.Errorf("unable to cancel workflow %s: %w", obj.ID, res.Error)
	}
	if res.RowsAffected < 1 {
		return fmt.Errorf("unable to cancel workflow %s: no object found to update", obj.ID)
	}
	return nil
}
