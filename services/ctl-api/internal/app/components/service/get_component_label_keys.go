package service

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// @ID						GetComponentLabelKeys
// @Summary				get distinct label key:value pairs across all components for an app
// @Description			Returns all distinct label key:value pairs for components in the given app.
// @Param					app_id	path	string	true	"app ID"
// @Tags					components
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Success				200	{object}	map[string][]string
// @Router					/v1/apps/{app_id}/components/label-keys [GET]
func (s *service) GetComponentLabelKeys(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	appID := ctx.Param("app_id")

	type kv struct {
		Key   string
		Value string
	}
	var rows []kv
	query := s.db.WithContext(ctx).Model(&app.Component{}).
		Select("DISTINCT label_entries.key, label_entries.value").
		Joins("CROSS JOIN LATERAL jsonb_each_text(components.labels) AS label_entries(key, value)").
		Where(app.Component{AppID: appID, OrgID: org.ID}).
		Scopes(require.CollectionScope(ctx, clause.Column{Table: "components", Name: "id"})).
		Order("label_entries.key, label_entries.value")

	if err := query.Find(&rows).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get component labels: %w", err))
		return
	}

	result := make(map[string][]string)
	for _, r := range rows {
		result[r.Key] = append(result[r.Key], r.Value)
	}

	ctx.JSON(http.StatusOK, result)
}
