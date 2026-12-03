package service

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"

	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/signals/appconfigupdated"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
	validatorPkg "github.com/nuonco/nuon/services/ctl-api/internal/pkg/validator"
)

type UpdateAppConfigInstallsRequest struct {
	UpdateAll  bool
	InstallIDs []string
}

func (c *UpdateAppConfigInstallsRequest) Validate(v *validator.Validate) error {
	if err := v.Struct(c); err != nil {
		return validatorPkg.FormatValidationError(err)
	}

	return nil
}

// @ID						UpdateAppConfigInstallsV2
// @Description.markdown	update_app_config_installs.md
// @Tags					apps
// @Accept					json
// @Param					req	body	UpdateAppConfigInstallsRequest	true	"Input"
// @Produce				json
// @Param					app_id			path	string	true	"app ID"
// @Param					config_id	path	string	true	"app config ID"
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	app.EmptyResponse
// @Router					/v1/apps/{app_id}/configs/{config_id}/update-installs [POST]
func (s *service) UpdateAppConfigInstallsV2(ctx *gin.Context) {
	appID := ctx.Param("app_id")
	appConfigID := ctx.Param("config_id")

	var req UpdateAppConfigInstallsRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	if err := req.Validate(s.v); err != nil {
		ctx.Error(fmt.Errorf("invalid request: %w", err))
		return
	}

	err := s.updateAppConfigInstalls(ctx.Request.Context(), appID, appConfigID, &req)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to update app config installs: %w", err))
		return
	}

	ctx.JSON(http.StatusOK, app.EmptyResponse{})
}

// @ID						UpdateAppConfigInstalls
// @Description.markdown	update_app_config_installs.md
// @Tags					apps
// @Accept					json
// @Param					req	body	UpdateAppConfigInstallsRequest	true	"Input"
// @Produce				json
// @Param					app_id			path	string	true	"app ID"
// @Param					app_config_id	path	string	true	"app config ID"
// @Security				APIKey
// @Security				OrgID
// @Deprecated    true
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	app.EmptyResponse
// @Router					/v1/apps/{app_id}/config/{app_config_id}/update-installs [POST]
func (s *service) UpdateAppConfigInstalls(ctx *gin.Context) {
	appID := ctx.Param("app_id")
	appConfigID := ctx.Param("app_config_id")

	var req UpdateAppConfigInstallsRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(stderr.NewInvalidRequest(err))
		return
	}
	if err := req.Validate(s.v); err != nil {
		ctx.Error(fmt.Errorf("invalid request: %w", err))
		return
	}

	err := s.updateAppConfigInstalls(ctx.Request.Context(), appID, appConfigID, &req)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to update app config installs: %w", err))
		return
	}

	ctx.JSON(http.StatusOK, app.EmptyResponse{})
}

func (s *service) updateAppConfigInstalls(ctx context.Context, appRef, appConfigID string, req *UpdateAppConfigInstallsRequest) error {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return err
	}
	currentApp, err := applookup.ByRef(ctx, s.db, orgID, appRef)
	if err != nil {
		return fmt.Errorf("unable to get app: %w", err)
	}
	appID := currentApp.ID

	var appConfig app.AppConfig
	if err := s.db.WithContext(ctx).
		Where(&app.AppConfig{ID: appConfigID, AppID: appID, OrgID: orgID}, "ID", "AppID", "OrgID").
		First(&appConfig).Error; err != nil {
		return fmt.Errorf("unable to find app config: %w", err)
	}

	var affectedInstalls []app.Install
	query := s.db.WithContext(ctx).
		Model(&app.Install{}).
		Where(app.Install{AppID: appID, OrgID: orgID})

	if !req.UpdateAll {
		query = query.Where("id in ?", req.InstallIDs)
	}

	if err := query.Find(&affectedInstalls).Error; err != nil {
		return stderr.ErrSystem{
			Err:         fmt.Errorf("unable to query affected installs: %w", err),
			Description: "Failed to retrieve installs for migration",
		}
	}

	authority, err := authz.RequestAuthority(ctx)
	if err != nil {
		return err
	}
	installIDs := make([]string, 0, len(affectedInstalls))
	for _, install := range affectedInstalls {
		if _, err := authority.Require(authz.Requirement{Operation: permissions.InstallConfigure, Target: permissions.Target{
			ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindInstall, OrgID: orgID, ID: install.ID}, AppID: appID, InstallID: install.ID},
		}}); err != nil {
			return stderr.ErrNotFound{Err: err, Description: "install not found"}
		}
		installIDs = append(installIDs, install.ID)
	}

	// Freeze the admitted set for input migration, updates and queued reconciliation.
	installConfigMap := make(map[string]string)
	for _, install := range affectedInstalls {
		installConfigMap[install.ID] = install.AppConfigID
	}

	tx := s.db.WithContext(ctx).Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	// migrate install inputs BEFORE updating app_config_id
	if err := s.installsHelpers.WithDB(tx).MigrateInstallInputsToNewConfig(ctx, installConfigMap, appConfigID); err != nil {
		tx.Rollback()
		return stderr.ErrSystem{
			Err:         fmt.Errorf("unable to migrate install inputs: %w", err),
			Description: "Failed to migrate install inputs to new app config",
		}
	}

	// update install app_config_id
	res := tx.Model(&app.Install{}).
		Where(app.Install{AppID: appID, OrgID: orgID}).
		Where("id in ?", installIDs)

	if err := res.Updates(app.Install{AppConfigID: appConfigID}).Error; err != nil {
		tx.Rollback()
		return stderr.ErrSystem{
			Err:         fmt.Errorf("unable to update installs: %w", err),
			Description: "Failed to update install app config references",
		}
	}

	// Roles and the runner pointer follow each install's new desired ACV.
	for _, install := range affectedInstalls {
		if err := s.installsHelpers.WithDB(tx).MigrateInstallRoles(ctx, install.ID); err != nil {
			tx.Rollback()
			return stderr.ErrSystem{
				Err:         fmt.Errorf("unable to migrate install roles: %w", err),
				Description: "Failed to migrate install roles",
			}
		}
		if err := s.installsHelpers.WithDB(tx).MigrateInstallRunnerConfig(ctx, install.ID); err != nil {
			tx.Rollback()
			return stderr.ErrSystem{
				Err:         fmt.Errorf("unable to migrate install runner config: %w", err),
				Description: "Failed to migrate install runner config",
			}
		}
	}

	// Commit transaction
	if err := tx.Commit().Error; err != nil {
		return stderr.ErrSystem{
			Err:         fmt.Errorf("unable to commit transaction: %w", err),
			Description: "Failed to commit install updates",
		}
	}

	// Enqueue reconcile-emitters signal for each affected install
	for _, install := range affectedInstalls {
		var queue app.Queue
		if res := s.db.WithContext(ctx).
			Where(app.Queue{
				OwnerID: install.ID,
				Name:    helpers.InstallSignalsQueueName,
			}).
			First(&queue); res.Error != nil {
			s.l.Warn("unable to get install signals queue for reconcile-emitters",
				zap.String("install_id", install.ID),
				zap.Error(res.Error))
			continue
		}

		if _, err := s.queueClient.EnqueueSignal(ctx, &queueclient.EnqueueSignalRequest{
			QueueID: queue.ID,
			Signal: &appconfigupdated.Signal{
				InstallID: install.ID,
			},
		}); err != nil {
			s.l.Warn("unable to enqueue reconcile-emitters signal",
				zap.String("install_id", install.ID),
				zap.Error(err))
		}
	}

	return nil
}
