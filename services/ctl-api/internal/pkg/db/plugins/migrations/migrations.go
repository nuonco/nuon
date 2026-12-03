package migrations

import (
	"context"
	"database/sql/driver"
	"fmt"
	"time"

	"github.com/DataDog/datadog-go/v5/statsd"
	"github.com/jackc/pgx/v5"
	"github.com/pkg/errors"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	"github.com/nuonco/nuon/pkg/services/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins"
)

type Migration struct {
	Name      string
	Disabled  bool
	AlwaysRun bool

	Fn    func(context.Context, *gorm.DB) error
	SQL   string
	SQLFn func(context.Context, *gorm.DB) (string, error)
}

type migrationModel interface {
	Migrations() []Migration
}

func (m *Migrator) toMigrationMode(obj any) (migrationModel, bool) {
	jtm, ok := obj.(migrationModel)
	return jtm, ok
}

func (m *Migrator) applyMigrations(ctx context.Context, obj any) error {
	mm, ok := m.toMigrationMode(obj)
	if !ok {
		return nil
	}

	for _, idx := range mm.Migrations() {
		if err := m.applyMigration(ctx, obj, idx); err != nil {
			return MigrationErr{
				Model: plugins.TableName(m.db, obj),
				Name:  idx.Name,
				Err:   err,
			}
		}
	}

	return nil
}

func (m *Migrator) applyMigration(ctx context.Context, _ any, idx Migration) error {
	if err := m.execMigration(ctx, idx); err != nil {
		return errors.Wrap(err, "migration failed: "+idx.Name)
	}

	m.mw.Flush()

	return nil
}

func (a *Migrator) isMigrationApplied(ctx context.Context, name string) (bool, error) {
	var migration MigrationModel
	res := a.migrationDB.WithContext(ctx).
		First(&migration, "name = ?", name)
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrRecordNotFound) {
			return false, nil
		}

		return false, res.Error
	}

	// only applied counts. an error row used to read as applied and never retried.
	return migration.Status == MigrationStatusApplied, nil
}

// migrationLockKeepalive is how often a claim's lock session runs a query while
// its migration executes.
const migrationLockKeepalive = 30 * time.Second

// claimMigration takes a session advisory lock for the migration and marks it
// in progress. The lock lives as long as the claiming process's connection, so an
// in_progress row whose lock is free belongs to a process that died and is
// reclaimed at once. It reports false when another live process holds the claim
// or already applied the migration; otherwise the caller must call release.
func (a *Migrator) claimMigration(ctx context.Context, name string) (release func(), claimed bool, err error) {
	sqlDB, err := a.migrationDB.DB()
	if err != nil {
		return nil, false, err
	}
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return nil, false, err
	}
	var locked bool
	if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock(hashtext('migrations'), hashtext($1))", name).Scan(&locked); err != nil {
		conn.Close()
		return nil, false, err
	}
	if !locked {
		conn.Close()
		return nil, false, nil
	}
	// Keep the lock's session active so idle timeouts in a proxy or the server
	// cannot end it, and release the lock, during a long migration. Pings ignore
	// the migration's cancellation: a timed-out migration can leave a statement,
	// such as an index build, running until release.
	pingCtx := context.WithoutCancel(ctx)
	stop := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(migrationLockKeepalive)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(pingCtx, 10*time.Second)
				if _, err := conn.ExecContext(ctx, "SELECT 1"); err != nil {
					a.l.Warn("migration lock keepalive failed", zap.String("name", name), zap.Error(err))
				}
				cancel()
			}
		}
	}()
	release = func() {
		close(stop)
		<-stopped
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, err := conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock(hashtext('migrations'), hashtext($1))", name); err != nil {
			a.l.Warn("unable to release migration lock, closing its session", zap.String("name", name), zap.Error(err))
			// Returning the connection to a pgxpool keeps the session and its
			// lock alive, so close the underlying connection; ending the session
			// releases the lock and the pool discards the closed connection.
			_ = conn.Raw(func(dc any) error {
				if pc, ok := dc.(interface{ Conn() *pgx.Conn }); ok {
					_ = pc.Conn().Close(unlockCtx)
				}
				return driver.ErrBadConn
			})
		}
		conn.Close()
	}

	res := a.migrationDB.WithContext(ctx).
		Model(&MigrationModel{}).
		Where("name = ?", name).
		Where("status IN ?", []MigrationStatus{MigrationStatusError, MigrationStatusInProgress}).
		Updates(map[string]any{
			"status":     MigrationStatusInProgress,
			"updated_at": time.Now(),
		})
	if res.Error != nil {
		release()
		return nil, false, res.Error
	}
	if res.RowsAffected > 0 {
		return release, true, nil
	}

	// nothing to reclaim, first attempt
	migration := MigrationModel{
		Name:   name,
		Status: MigrationStatusInProgress,
	}
	if err := a.migrationDB.WithContext(ctx).Create(&migration).Error; err != nil {
		release()
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			// another run applied it after our applied check
			return nil, false, nil
		}

		return nil, false, err
	}

	return release, true, nil
}

// maxMigrationErrLen keeps a runaway error string from bloating the row
const maxMigrationErrLen = 2000

func (a *Migrator) updateMigrationStatus(ctx context.Context, name string, status MigrationStatus, cause error) error {
	updates := map[string]any{
		"status":     status,
		"updated_at": time.Now(),
		"error":      nil,
	}
	if cause != nil {
		msg := cause.Error()
		if len(msg) > maxMigrationErrLen {
			msg = msg[:maxMigrationErrLen]
		}
		updates["error"] = msg
	}

	res := a.migrationDB.WithContext(ctx).
		Model(&MigrationModel{}).
		Where("name = ?", name).
		Updates(updates)
	if res.Error != nil {
		return fmt.Errorf("unable to migration app: %w", res.Error)
	}
	if res.RowsAffected < 1 {
		return fmt.Errorf("migration not found: %s: %w", name, gorm.ErrRecordNotFound)
	}

	return nil
}

func (a *Migrator) execMigration(ctx context.Context, migration Migration) error {
	if migration.Disabled {
		return nil
	}

	if !migration.AlwaysRun {
		isApplied, err := a.isMigrationApplied(ctx, migration.Name)
		if err != nil {
			return fmt.Errorf("unable to see if %s was applied", migration.Name)
		}
		if isApplied {
			a.mw.Incr("migration.count", metrics.ToTags(map[string]string{
				"db_type": a.dbType,
				"status":  "already_applied",
			}))
			a.l.Debug("migration already applied", zap.String("name", migration.Name))
			return nil
		}
	} else {
		a.l.Info("running migration without checking because of `AlwaysRun`")
	}

	status := "error"
	statusDescription := ""
	defer func() {
		a.mw.Event(&statsd.Event{
			Title: "migration",
			Text:  fmt.Sprintf("migration %s", migration.Name),
			Tags: metrics.ToTags(map[string]string{
				"db_type":            a.dbType,
				"status":             status,
				"status_description": statusDescription,
			}),
		})
		a.mw.Incr("migration.count", metrics.ToTags(map[string]string{
			"db_type":            a.dbType,
			"status":             status,
			"status_description": statusDescription,
		}))
	}()

	if migration.AlwaysRun {
		// Note(jm): this is so we can re-run migrations, but not on every single deploy (to prevent killing the
		// database in a case where we are flapping)
		ts := time.Now().Round(time.Hour * 1)
		if a.cfg.Env == config.Development {
			ts = time.Now()
		}

		migration.Name = fmt.Sprintf("%s-%d", migration.Name, ts.Unix())
	}

	release, claimed, err := a.claimMigration(ctx, migration.Name)
	if err != nil {
		statusDescription = "db"
		return fmt.Errorf("unable to claim migration: %w", err)
	}
	if !claimed {
		a.l.Info("migration already in progress", zap.String("name", migration.Name))
		statusDescription = "already_in_progress"
		return nil
	}
	defer release()

	fail := func(cause error, desc string) error {
		statusDescription = desc
		a.l.Error("migration failed",
			zap.String("name", migration.Name),
			zap.String("db_type", a.dbType),
			zap.Error(cause))

		// Persist failure after a timeout so the next startup can retry immediately.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if updateErr := a.updateMigrationStatus(cleanup, migration.Name, MigrationStatusError, cause); updateErr != nil {
			a.l.Warn("unable to update migration status", zap.Error(updateErr))
		}

		return cause
	}

	if migration.Fn != nil {
		if err := migration.Fn(ctx, a.db); err != nil {
			return fail(err, "unable_to_exec_fn")
		}
	}

	if migration.SQLFn != nil {
		sql, err := migration.SQLFn(ctx, a.db)
		if err != nil {
			return fail(err, "unable_to_get_sql_sql_fn")
		}

		// this used to return the nil err from SQLFn above, reporting a failed migration
		// as a success
		if res := a.db.WithContext(ctx).Exec(sql); res.Error != nil {
			return fail(res.Error, "unable_to_exec_sql_fn_sql")
		}
	}

	if migration.SQL != "" {
		if res := a.db.WithContext(ctx).Exec(migration.SQL); res.Error != nil {
			return fail(errors.Wrap(res.Error, "unable to execute sql"), "unable_to_exec_sql")
		}
	}

	if err := a.updateMigrationStatus(ctx, migration.Name, MigrationStatusApplied, nil); err != nil {
		a.l.Info("unable to update migration status", zap.Error(err))
		statusDescription = "unable_to_update_migration_status"
	}

	status = "ok"
	statusDescription = "ok"
	return nil
}
