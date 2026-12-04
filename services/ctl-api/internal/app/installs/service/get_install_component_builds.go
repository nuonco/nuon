package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

// @ID						GetInstallComponentBuilds
// @Summary				get builds of an install component
// @Description			Lists non-preview builds of a component installed on this install, newest first. When the install is on an app branch, only builds from that branch's runs are returned. Requires permission to read the install's configuration, not to read the app.
// @Param					install_id		path	string	true	"install ID"
// @Param					component_id	path	string	true	"component ID"
// @Param					offset			query	int		false	"offset of results to return"	Default(0)
// @Param					limit			query	int		false	"limit of results to return"	Default(10)
// @Param					page			query	int		false	"page number of results to return"	Default(0)
// @Tags					installs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{array}		app.ComponentBuild
// @Router					/v1/installs/{install_id}/components/{component_id}/builds [get]
func (s *service) GetInstallComponentBuilds(ctx *gin.Context) {
	var install app.Install
	if err := s.db.WithContext(ctx).Where(app.Install{ID: ctx.Param("install_id")}).First(&install).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get install: %w", err))
		return
	}
	var installComponent app.InstallComponent
	if err := s.db.WithContext(ctx).Where(app.InstallComponent{InstallID: install.ID, ComponentID: ctx.Param("component_id"), OrgID: install.OrgID}).
		First(&installComponent).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get install component: %w", err))
		return
	}

	previewRuns := s.db.Model(&app.AppBranchRun{}).Select("id").
		Where("run_type = ? OR plan_only OR id IN (?)", app.AppBranchRunTypeGitPreview,
			s.db.Model(&app.AppBranchRunPreview{}).Select("app_branch_run_id"))
	tx := s.db.WithContext(ctx).
		Scopes(scopes.WithOffsetPagination).
		Where("component_config_connection_id IN (?)", s.db.Model(&app.ComponentConfigConnection{}).Select("id").
			Where(app.ComponentConfigConnection{ComponentID: installComponent.ComponentID, OrgID: install.OrgID})).
		Where("app_branch_run_id IS NULL OR app_branch_run_id NOT IN (?)", previewRuns)
	if install.AppBranchID.Valid {
		tx = tx.Where("app_branch_run_id IN (?)", s.db.Model(&app.AppBranchRun{}).Select("id").
			Where(app.AppBranchRun{AppBranchID: install.AppBranchID.String}))
	}

	var builds []app.ComponentBuild
	if err := tx.
		Preload("VCSConnectionCommit").
		Preload("AppBranchRun.VCSConnectionCommit").
		Preload("AppBranchRun.AppBranch").
		Preload("AppBranchRun.Preview").
		Preload("ComponentConfigConnection.Component").
		Preload("ComponentConfigConnection.ExternalImageComponentConfig").
		Preload("CreatedBy").
		Order("created_at DESC").
		Find(&builds).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get builds: %w", err))
		return
	}
	builds, err := db.HandlePaginatedResponse(ctx, builds)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to handle paginated response: %w", err))
		return
	}
	ctx.JSON(http.StatusOK, builds)
}
