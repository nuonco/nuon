package migrations

import (
	"context"

	"gorm.io/gorm"
)

func (m *Migrations) Migration162InstallReconcileCycles(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).Exec(`
ALTER TABLE install_reconcile_cycles
  ADD FOREIGN KEY (org_id) REFERENCES orgs(id),
  ADD FOREIGN KEY (install_id) REFERENCES installs(id) ON DELETE CASCADE,
  ADD FOREIGN KEY (predecessor_cycle_id) REFERENCES install_reconcile_cycles(id),
  ADD FOREIGN KEY (app_config_id) REFERENCES app_configs(id),
  ADD FOREIGN KEY (install_inputs_id) REFERENCES install_inputs(id),
  ADD FOREIGN KEY (app_branch_run_id) REFERENCES app_branch_runs(id),
  ADD FOREIGN KEY (requested_by_id) REFERENCES accounts(id),
  ADD UNIQUE (id, org_id, install_id);
CREATE UNIQUE INDEX idx_reconcile_successor ON install_reconcile_cycles(predecessor_cycle_id) WHERE predecessor_cycle_id IS NOT NULL;
CREATE INDEX idx_reconcile_history ON install_reconcile_cycles(org_id, install_id, created_at DESC, id DESC);
ALTER TABLE install_workflows
  ADD FOREIGN KEY (reconcile_cycle_id, org_id, owner_id) REFERENCES install_reconcile_cycles(id, org_id, install_id) NOT VALID,
  ADD CONSTRAINT reconcile_sequence_pair CHECK ((reconcile_cycle_id IS NULL AND cycle_sequence IS NULL) OR
    (type = 'reconcile' AND owner_type = 'installs' AND reconcile_cycle_id IS NOT NULL AND cycle_sequence IS NOT NULL AND cycle_sequence > 0)) NOT VALID;
`).Error
}
