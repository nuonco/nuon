package lookup

import (
	"context"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

func Target(a *app.App) permissions.Target {
	return permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
		Scope: permissions.Scope{Kind: permissions.KindApp, OrgID: a.OrgID, ID: a.ID}, AppID: a.ID,
	}}
}

// Resources supplies live app ancestry for filtering app-owned collections.
func Resources(ctx context.Context, db *gorm.DB, orgID string) (*authz.Resources, error) {
	return authz.NewResources(db.WithContext(ctx).Model(&app.App{}).
		Select("id, org_id, id AS app_id").Where(app.App{OrgID: orgID}), permissions.KindApp, orgID)
}
