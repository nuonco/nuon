package service

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
	"github.com/pkg/errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/pkg/labels"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

// @ID						GetAppComponents
// @Summary				get all components for an app
// @Description.markdown	get_app_components.md
// @Param					app_id						path	string	true	"app ID"
// @Param         q                 query	string	false	"search query to filter components by name or ID"
// @Param         types					    query	string	false	"comma-separated list of component types to filter by (e.g., terraform_module, helm_chart)"
// @Param 				component_ids		query	string	false	"comma-separated list of component IDs to filter by"
// @Param					branch_id					query	string	false	"only return the components defined by this branch's config"
// @Param					labels						query	string	false	"label filter (key:value,key:value)"
// @Param					offset						query	int		false	"offset of results to return"	Default(0)
// @Param					limit						query	int		false	"limit of results to return"	Default(10)
// @Param					page						query	int		false	"page number of results to return"	Default(0)
// @Tags					components
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{array}		app.Component
// @Router					/v1/apps/{app_id}/components [GET]
func (s *service) GetAppComponents(ctx *gin.Context) {
	appID := ctx.Param("app_id")
	q := ctx.Query("q")
	types := ctx.Query("types")
	var typesSlice []string
	if types != "" {
		typesSlice = pq.StringArray(strings.Split(types, ","))
	}
	componentIDs := ctx.Query("component_ids")
	var componentIDsSlice []string
	if componentIDs != "" {
		componentIDsSlice = pq.StringArray(strings.Split(strings.TrimSpace(componentIDs), ","))
		for i, id := range componentIDsSlice {
			componentIDsSlice[i] = strings.TrimSpace(id)
		}
	}

	lbls := labels.ParseLabelsQuery(ctx.Query("labels"))
	branchID := ctx.Query("branch_id")

	components, err := s.getAppComponents(ctx, appID, branchID, q, typesSlice, componentIDsSlice, lbls)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get app components: %w", err))
		return
	}

	ctx.JSON(http.StatusOK, components)
}

func (s *service) getAppComponents(ctx *gin.Context, appID, branchID, q string, types []string, componentIDs []string, lbls labels.Labels) ([]app.Component, error) {
	appCfg, err := s.scopedAppConfig(ctx, appID, branchID)
	if err != nil {
		if errors.Is(err, appshelpers.ErrAppBranchNotFound) {
			return nil, err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			var empty []app.Component
			err := s.db.WithContext(ctx).Scopes(require.CollectionScope(ctx, clause.Column{Table: "components", Name: "id"})).Where("1 = 0").Find(&empty).Error
			return empty, err
		}
		return nil, errors.Wrap(err, "unable to get latest app config")
	}

	var components []app.Component
	tx := s.db.WithContext(ctx).
		Scopes(require.CollectionScope(ctx, clause.Column{Table: "components", Name: "id"})).
		Scopes(scopes.WithOffsetPagination).
		Scopes(labels.WithLabels("components.labels", lbls)).
		Where(&app.Component{AppID: appCfg.AppID, OrgID: appCfg.OrgID}, "AppID", "OrgID").
		Where("id IN ?", []string(appCfg.ComponentIDs)).
		Preload("Dependencies").
		Preload("ComponentConfigs", func(db *gorm.DB) *gorm.DB {
			return db.Scopes(scopes.WithOverrideTable(app.LatestComponentConfigConnectionsViewName))
		}).
		Preload("ComponentConfigs.ComponentBuilds", func(db *gorm.DB) *gorm.DB {
			return db.Order("component_builds.created_at DESC")
		}).
		Preload("ComponentConfigs.ComponentBuilds.VCSConnectionCommit")
	if q != "" {
		tx = tx.Where("components.name ILIKE ? OR components.id = ?", "%"+q+"%", q)
	}

	if len(types) > 0 {
		tx = tx.Where("components.type IN ?", types)
	}

	if len(componentIDs) > 0 {
		tx = tx.Where("components.id IN ?", componentIDs)
	}

	res := tx.Find(&components)
	if res.Error != nil {
		return nil, fmt.Errorf("unable to get app: %w", res.Error)
	}

	cmps, err := db.HandlePaginatedResponse(ctx, components)
	if err != nil {
		return nil, fmt.Errorf("unable to handle paginated response: %w", err)
	}

	return cmps, nil
}

func (s *service) scopedAppConfig(ctx *gin.Context, appID, branchID string) (*app.AppConfig, error) {
	if branchID == "" {
		return s.appsHelpers.GetLatestActiveAppConfig(ctx, appID)
	}

	return s.appsHelpers.GetLatestActiveAppConfigForBranch(ctx, appID, branchID)
}
