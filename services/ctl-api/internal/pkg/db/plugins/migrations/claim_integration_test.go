package migrations_test

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/pkg/metrics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func TestMigrationClaims(t *testing.T) {
	tests.SkipIfNotIntegration(t)
	cfg, err := tests.LoadDBConfig()
	require.NoError(t, err)
	db, err := gorm.Open(postgres.Open(fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		cfg.DBHost, cfg.DBPort, cfg.DBUser, cfg.DBPassword, cfg.DBName, cfg.DBSSLMode)), &gorm.Config{TranslateError: true})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&migrations.MigrationModel{}))
	mw, err := metrics.New(validator.New(), metrics.WithDisable(true), metrics.WithLogger(zap.NewNop()))
	require.NoError(t, err)
	ctx := context.Background()

	cases := map[string]struct {
		row        migrations.MigrationStatus
		liveHolder bool
		fail       bool
		wantRan    bool
		wantStatus string
	}{
		"recent in_progress row without a live claimant is reclaimed": {row: migrations.MigrationStatusInProgress, wantRan: true, wantStatus: "applied"},
		"in_progress row with a live claimant is left alone":          {row: migrations.MigrationStatusInProgress, liveHolder: true, wantStatus: "in_progress"},
		"first attempt waits for a live claimant":                     {liveHolder: true, wantStatus: "missing"},
		"errored row is retried":                                      {row: migrations.MigrationStatusError, wantRan: true, wantStatus: "applied"},
		"failure is recorded and releases the claim":                  {fail: true, wantRan: true, wantStatus: "error"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			migrationName := "test-claim-" + domains.NewMigrationID()
			if tc.row != "" {
				require.NoError(t, db.Create(&migrations.MigrationModel{Name: migrationName, Status: tc.row}).Error)
			}
			if tc.liveHolder {
				holder, err := sqlDB.Conn(ctx)
				require.NoError(t, err)
				t.Cleanup(func() {
					_ = holder.Raw(func(any) error { return driver.ErrBadConn })
					holder.Close()
				})
				_, err = holder.ExecContext(ctx, "SELECT pg_advisory_lock(hashtext('migrations'), hashtext($1))", migrationName)
				require.NoError(t, err)
			}

			ran := false
			migrator := migrations.New(migrations.Params{
				MigrationsDB: db, DB: db, DBType: "postgres", L: zap.NewNop(), Cfg: &internal.Config{}, MW: mw,
				Opts: migrations.NewOpts(),
				Migrations: []migrations.Migration{{Name: migrationName, Fn: func(context.Context, *gorm.DB) error {
					ran = true
					if tc.fail {
						return errors.New("migration failed")
					}
					return nil
				}}},
			})
			err := migrator.Exec(ctx)
			require.Equal(t, tc.fail, err != nil, err)
			require.Equal(t, tc.wantRan, ran)

			status := "missing"
			var row migrations.MigrationModel
			if err := db.Where(migrations.MigrationModel{Name: migrationName}).Take(&row).Error; err == nil {
				status = string(row.Status)
			}
			require.Equal(t, tc.wantStatus, status)

			if !tc.liveHolder {
				probe, err := sqlDB.Conn(ctx)
				require.NoError(t, err)
				defer probe.Close()
				var free bool
				require.NoError(t, probe.QueryRowContext(ctx, "SELECT pg_try_advisory_lock(hashtext('migrations'), hashtext($1))", migrationName).Scan(&free))
				require.True(t, free, "claim lock was not released")
				_, err = probe.ExecContext(ctx, "SELECT pg_advisory_unlock(hashtext('migrations'), hashtext($1))", migrationName)
				require.NoError(t, err)
			}
		})
	}
}
