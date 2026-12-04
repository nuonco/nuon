package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

// @ID						GetInstallAppBranches
// @Summary				get the app branches an install can move to
// @Description			Lists the names of the install's app branches with the install groups of each branch's latest config; other branch config fields are omitted. Requires permission to configure the install, not to read the app.
// @Param					install_id	path	string	true	"install ID"
// @Param					offset		query	int		false	"offset of branches to return"	Default(0)
// @Param					limit		query	int		false	"limit of branches to return"	Default(10)
// @Param					page		query	int		false	"page number of results to return"	Default(0)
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
// @Success				200	{array}		app.AppBranch
// @Router					/v1/installs/{install_id}/app-branches [get]
func (s *service) GetInstallAppBranches(ctx *gin.Context) {
	var install app.Install
	if err := s.db.WithContext(ctx).Where(app.Install{ID: ctx.Param("install_id")}).First(&install).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get install: %w", err))
		return
	}
	latestConfigs := s.db.Model(&app.AppBranchConfig{}).
		Select("DISTINCT ON (app_branch_id) id").
		Where("app_branch_id IN (?)", s.db.Model(&app.AppBranch{}).Select("id").
			Where(app.AppBranch{OrgID: install.OrgID, AppID: install.AppID})).
		Order("app_branch_id, created_at DESC")
	var branches []app.AppBranch
	if err := s.db.WithContext(ctx).
		Scopes(scopes.WithOffsetPagination).
		Select("id", "org_id", "app_id", "name", "created_at").
		Where(app.AppBranch{OrgID: install.OrgID, AppID: install.AppID}).
		Preload("Configs", func(db *gorm.DB) *gorm.DB {
			return db.Select("id", "app_branch_id", "created_at").Where("id IN (?)", latestConfigs)
		}).
		Preload("Configs.InstallGroups", func(db *gorm.DB) *gorm.DB { return db.Order("\"order\" ASC") }).
		Order("name ASC").
		Find(&branches).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get app branches: %w", err))
		return
	}
	branches, err := db.HandlePaginatedResponse(ctx, branches)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to handle paginated response: %w", err))
		return
	}
	ctx.JSON(http.StatusOK, branches)
}
