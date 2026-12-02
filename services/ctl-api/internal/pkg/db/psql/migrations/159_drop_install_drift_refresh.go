package migrations

import (
	"context"

	"gorm.io/gorm"
)

type installDriftRefreshDrop struct {
	table string
	op    string
}

func (m *Migrations) Migration159DropInstallDriftRefresh(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL lock_timeout = '2s'").Error; err != nil {
			return err
		}
		for _, source := range []installDriftRefreshDrop{
			{"install_output_snapshots", "ins"},
			{"install_input_snapshots", "ins"},
			{"terraform_workspace_states", "ins"},
			{"install_deploys", "upd"},
			{"install_sandbox_runs", "upd"},
			{"install_components", "upd"},
			{"install_sandboxes", "upd"},
		} {
			name := "install_drift_refresh_" + source.table + "_" + source.op
			if err := tx.Exec("DROP TRIGGER IF EXISTS " + name + " ON " + source.table).Error; err != nil {
				return err
			}
			if err := tx.Exec("DROP FUNCTION IF EXISTS " + name).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec("DROP TABLE IF EXISTS install_drift_observations").Error; err != nil {
			return err
		}
		return tx.Exec("DROP TABLE IF EXISTS install_drift_refreshes").Error
	})
}
