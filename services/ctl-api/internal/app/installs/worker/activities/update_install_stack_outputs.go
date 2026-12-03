package activities

import (
	"context"

	"gorm.io/gorm"

	pkggenerics "github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/generics"
)

type UpdateInstallStackOutputs struct {
	InstallStackID           string            `validate:"required"`
	InstallStackVersionRunID string            `validate:"required"`
	Data                     map[string]string `validate:"required"`
}

// @temporal-gen-v2 activity
func (a *Activities) UpdateInstallStackOutputs(ctx context.Context, req UpdateInstallStackOutputs) error {
	outputs := app.InstallStackOutputs{}
	res := a.db.WithContext(ctx).
		Model(&outputs).
		Where(app.InstallStackOutputs{
			InstallStackID: req.InstallStackID,
		}).
		Updates(app.InstallStackOutputs{
			Data:                     generics.ToHstore(req.Data),
			InstallStackVersionRunID: pkggenerics.NewNullString(req.InstallStackVersionRunID),
		})
	if res.Error != nil {
		return generics.TemporalGormError(res.Error)
	}
	if res.RowsAffected < 1 {
		return generics.TemporalGormError(gorm.ErrRecordNotFound)
	}

	return a.fillUnsetAWSRegion(ctx, req.InstallStackID, req.Data["region"])
}

// fillUnsetAWSRegion records the region a stack reported when the install was
// created without one. A region the caller already set is left alone, so a stack
// applied in some other region still fails the mismatch check.
func (a *Activities) fillUnsetAWSRegion(ctx context.Context, installStackID, region string) error {
	if region == "" {
		return nil
	}

	var stack app.InstallStack
	if err := a.db.WithContext(ctx).Select("install_id").
		Where(app.InstallStack{ID: installStackID}).First(&stack).Error; err != nil {
		return generics.TemporalGormError(err)
	}

	res := a.db.WithContext(ctx).Model(&app.AWSAccount{}).
		Where("install_id = ? AND region = ?", stack.InstallID, "").
		Update("region", region)
	return generics.TemporalGormError(res.Error)
}
