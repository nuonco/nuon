package service

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// @ID						GetInstallLabelKeys
// @Summary				get distinct label key:value pairs across all installs for an org
// @Description			Returns all distinct label key:value pairs for installs in the current org.
// @Tags					installs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Success				200	{object}	map[string][]string
// @Router					/v1/installs/label-keys [GET]
func (s *service) GetInstallLabelKeys(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	result, err := s.getDistinctLabels(ctx, org.ID)
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, result)
}

// getDistinctLabels queries visible installs for distinct label key→values.
// Returns map[string][]string where keys are label keys and values are sorted distinct values.
func (s *service) getDistinctLabels(ctx *gin.Context, orgID string) (map[string][]string, error) {
	type kv struct {
		Key   string
		Value string
	}

	var rows []kv
	query := s.db.WithContext(ctx).
		Table("installs").
		Select("DISTINCT kv.key, kv.value").
		Joins("CROSS JOIN LATERAL jsonb_each_text(installs.labels) AS kv").
		Where("installs.org_id = ? AND installs.deleted_at = 0", orgID).
		Scopes(require.CollectionScope(ctx, clause.Column{Table: "installs", Name: "id"})).
		Order("kv.key, kv.value")

	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}

	result := make(map[string][]string)
	for _, r := range rows {
		result[r.Key] = append(result[r.Key], r.Value)
	}

	return result, nil
}
