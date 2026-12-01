package migrations

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

type installDriftRefreshSource struct {
	table, op, refs, rows, targets string
}

var installDriftJobTargets = `SELECT ic.install_id FROM runner_jobs j JOIN install_deploys d ON j.owner_type = 'install_deploys' AND d.id = j.owner_id JOIN install_components ic ON ic.id = d.install_component_id WHERE j.id = r.runner_job_id
	UNION SELECT s.install_id FROM runner_jobs j JOIN install_sandbox_runs s ON j.owner_type = 'install_sandbox_runs' AND s.id = j.owner_id WHERE j.id = r.runner_job_id`

var installDriftRefreshSources = []installDriftRefreshSource{
	{"install_output_snapshots", "INSERT", "NEW TABLE AS new_rows", "SELECT install_id FROM new_rows", "SELECT r.install_id"},
	{"install_input_snapshots", "INSERT", "NEW TABLE AS new_rows", "SELECT install_id FROM new_rows", "SELECT r.install_id"},
	{"terraform_workspace_states", "INSERT", "NEW TABLE AS new_rows", "SELECT runner_job_id FROM new_rows WHERE runner_job_id IS NOT NULL", installDriftJobTargets},
	{"install_deploys", "UPDATE", "OLD TABLE AS old_rows NEW TABLE AS new_rows",
		`SELECT n.install_component_id FROM old_rows o JOIN new_rows n ON n.id = o.id
		WHERE (o.applied_at, o.applied_inputs_digest, o.planned_inputs_digest) IS DISTINCT FROM (n.applied_at, n.applied_inputs_digest, n.planned_inputs_digest)`,
		"SELECT ic.install_id FROM install_components ic WHERE ic.id = r.install_component_id"},
	{"install_sandbox_runs", "UPDATE", "OLD TABLE AS old_rows NEW TABLE AS new_rows",
		`SELECT n.install_id FROM old_rows o JOIN new_rows n ON n.id = o.id
		WHERE (o.applied_at, o.applied_inputs_digest, o.planned_inputs_digest) IS DISTINCT FROM (n.applied_at, n.applied_inputs_digest, n.planned_inputs_digest)`,
		"SELECT r.install_id"},
	{"install_components", "UPDATE", "OLD TABLE AS old_rows NEW TABLE AS new_rows",
		"SELECT n.install_id FROM old_rows o JOIN new_rows n ON n.id = o.id WHERE o.app_config_ref IS DISTINCT FROM n.app_config_ref",
		"SELECT r.install_id"},
	{"install_sandboxes", "UPDATE", "OLD TABLE AS old_rows NEW TABLE AS new_rows",
		"SELECT n.install_id FROM old_rows o JOIN new_rows n ON n.id = o.id WHERE o.app_config_ref IS DISTINCT FROM n.app_config_ref",
		"SELECT r.install_id"},
}

func (m *Migrations) installDriftRefreshMigrations() []migrations.Migration {
	stages := make([]migrations.Migration, 0, len(installDriftRefreshSources))
	for _, source := range installDriftRefreshSources {
		name := fmt.Sprintf("install_drift_refresh_%s_%s", source.table, map[string]string{"INSERT": "ins", "UPDATE": "upd"}[source.op])
		stages = append(stages, migrations.Migration{
			Name: "158-" + name,
			Fn: func(ctx context.Context, db *gorm.DB) error {
				return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
					if err := tx.Exec("SET LOCAL lock_timeout = '2s'").Error; err != nil {
						return err
					}
					return tx.Exec(fmt.Sprintf(`CREATE OR REPLACE FUNCTION %[1]s() RETURNS trigger AS $$
BEGIN
  INSERT INTO install_drift_refreshes AS pending (install_id, revision, observed_version, next_attempt_at, attempts)
  SELECT DISTINCT t.install_id, 1, '', now(), 0
  FROM (%[2]s) source CROSS JOIN LATERAL (SELECT source.*) r CROSS JOIN LATERAL (%[3]s) t
  WHERE t.install_id <> '' ORDER BY t.install_id
  ON CONFLICT (install_id) DO UPDATE SET revision = pending.revision + 1;
  RETURN NULL;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS %[1]s ON %[4]s;
CREATE TRIGGER %[1]s AFTER %[5]s ON %[4]s REFERENCING %[6]s FOR EACH STATEMENT EXECUTE FUNCTION %[1]s();`,
						name, source.rows, source.targets, source.table, source.op, source.refs)).Error
				})
			},
		})
	}
	return stages
}
