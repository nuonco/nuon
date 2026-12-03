package lookup

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

func Target(ctx context.Context, db *gorm.DB, install *app.Install) (permissions.Target, error) {
	var parent app.App
	if err := db.WithContext(ctx).Where(&app.App{ID: install.AppID, OrgID: install.OrgID}, "ID", "OrgID").Take(&parent).Error; err != nil {
		return permissions.Target{}, err
	}
	return permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
		Scope: permissions.Scope{Kind: permissions.KindInstall, OrgID: install.OrgID, ID: install.ID},
		AppID: parent.ID, InstallID: install.ID,
	}}, nil
}

// HistoryTarget keeps retained records readable by org-wide grants after their
// install or app disappears. Scoped grants require live, same-org ancestry.
func HistoryTarget(ctx context.Context, db *gorm.DB, orgID, installID, recordID string) (permissions.Target, error) {
	target := permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
		Scope: permissions.Scope{Kind: permissions.KindOperation, OrgID: orgID, ID: recordID},
	}}
	var install app.Install
	err := db.WithContext(ctx).Where(&app.Install{ID: installID, OrgID: orgID}, "ID", "OrgID").Take(&install).Error
	if err == nil {
		var parent permissions.Target
		parent, err = Target(ctx, db, &install)
		if err == nil {
			target.AppID, target.InstallID = parent.AppID, parent.InstallID
			return target, nil
		}
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return permissions.Target{}, err
	}
	return target, nil
}

// Resources projects live install ancestry for both point-equivalent selection
// and filtering collections before pagination or aggregation.
func Resources(ctx context.Context, db *gorm.DB, orgID string) (*authz.Resources, error) {
	return authz.NewResources(db.WithContext(ctx).Model(&app.Install{}).Scopes(scopes.WithDisableViews).
		Select("installs.id, installs.org_id, installs.app_id, installs.id AS install_id").
		Joins("JOIN apps ON apps.id = installs.app_id AND apps.org_id = installs.org_id AND apps.deleted_at = 0").
		Where(&app.Install{OrgID: orgID}), permissions.KindInstall, orgID)
}
