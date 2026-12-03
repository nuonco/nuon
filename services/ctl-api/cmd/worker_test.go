package cmd

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"

	temporalclient "github.com/nuonco/nuon/pkg/temporal/client"
	"github.com/nuonco/nuon/pkg/workflows/worker"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func TestWorkerProviderGraphs(t *testing.T) {
	for _, ns := range []string{
		"all", "general", "orgs", "apps", "components", "installs", "install-crons",
		"runners", "runner-healthcheck-crons", "actions", "onboardings", "vcs",
	} {
		t.Run(ns, func(t *testing.T) {
			prev := namespace
			namespace = ns
			t.Cleanup(func() { namespace = prev })

			providers := append((&cli{}).workerProviders(), fx.NopLogger)
			require.NoError(t, fx.ValidateApp(providers...))
		})
	}
}

func TestWorkerCutoverAdmission(t *testing.T) {
	tests.SkipIfNotIntegration(t)
	var deps struct {
		fx.In
		DB   *gorm.DB `name:"psql"`
		CHDB *gorm.DB `name:"ch"`
		Cfg  *internal.Config
		TC   temporalclient.Client
	}
	app := fxtest.New(t, append(tests.CtlApiFXOptions(t), fx.Populate(&deps))...)
	app.RequireStart()
	defer app.RequireStop()
	prevNamespace, prevSkip := namespace, skipNamespaces
	namespace, skipNamespaces = "cutover-test", ""
	t.Cleanup(func() { namespace, skipNamespaces = prevNamespace, prevSkip })
	for name, status := range map[string]migrations.MigrationStatus{
		"missing": "", "in progress": migrations.MigrationStatusInProgress,
		"failed": migrations.MigrationStatusError, "complete": migrations.MigrationStatusApplied,
	} {
		t.Run(name, func(t *testing.T) {
			tx := deps.DB.Begin()
			require.NoError(t, tx.Error)
			defer tx.Rollback()
			if status == "" {
				require.NoError(t, tx.Unscoped().Where(migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Delete(&migrations.MigrationModel{}).Error)
			} else {
				require.NoError(t, tx.Where(migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Assign(migrations.MigrationModel{Status: status}).FirstOrCreate(&migrations.MigrationModel{Name: authz.NativeCutoverMigration}).Error)
			}
			cfg := *deps.Cfg
			cfg.WorkerHealthcheckEnabled = false
			started := false
			providers := append((&cli{}).workerProviders(),
				fx.NopLogger,
				fx.Replace(&cfg),
				fx.Replace(fx.Annotate(tx, fx.ResultTags(`name:"psql"`))),
				fx.Replace(fx.Annotate(deps.CHDB, fx.ResultTags(`name:"ch"`))),
				fx.Replace(fx.Annotate(deps.TC, fx.As(new(temporalclient.Client)))),
				fx.Provide(worker.AsWorker(func(lc fx.Lifecycle) worker.Worker {
					lc.Append(fx.Hook{OnStart: func(context.Context) error {
						started = true
						return nil
					}})
					return nil
				})),
			)
			workerApp := fx.New(providers...)
			require.NoError(t, workerApp.Err())
			err := workerApp.Start(context.Background())
			if status == migrations.MigrationStatusApplied {
				require.NoError(t, err)
				require.True(t, started)
				require.NoError(t, workerApp.Stop(context.Background()))
			} else {
				require.ErrorContains(t, err, "native RBAC cutover is not complete")
				require.False(t, started)
			}
		})
	}
}
