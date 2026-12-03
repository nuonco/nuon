package cmd

import (
	"context"
	"os"
	"time"

	"github.com/spf13/cobra"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/ch"
	chmigrations "github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/ch/migrations"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/psql"
	psqlmigrations "github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/psql/migrations"
)

func (c *cli) registerStartup() error {
	runStartupCmd := &cobra.Command{
		Use:   "startup",
		Short: "startup hook that is run on deploy",
		Run:   c.runStartup,
	}
	rootCmd.AddCommand(runStartupCmd)
	return nil
}

// index builds on big tables can need more than this, hence the override
const defaultMigrationsTimeout = time.Minute * 5

func migrationsTimeout() time.Duration {
	raw := os.Getenv("DB_MIGRATIONS_TIMEOUT")
	if raw == "" {
		return defaultMigrationsTimeout
	}

	timeout, err := time.ParseDuration(raw)
	if err != nil || timeout <= 0 {
		zap.L().Warn("invalid DB_MIGRATIONS_TIMEOUT, using default",
			zap.String("value", raw),
			zap.Duration("default", defaultMigrationsTimeout))
		return defaultMigrationsTimeout
	}

	return timeout
}

func (c *cli) runStartup(cmd *cobra.Command, _ []string) {
	start := time.Now()

	// the logger has to come from fx: zap.L() here would be captured before the providers
	// replace the globals, so every line written through it goes to a nop logger
	providers := []fx.Option{
		fx.Provide(psqlmigrations.New),
		fx.Provide(chmigrations.New),
		fx.Provide(db.AsMigrator(psql.NewPSQLMigrator)),
		fx.Provide(db.AsMigrator(ch.NewCHMigrator)),
		fx.Invoke(fx.Annotate(func(migs []*migrations.Migrator, psqlDB *gorm.DB, shutdowner fx.Shutdowner, l *zap.Logger) {
			ctx := context.Background()
			ctx, cancelFn := context.WithTimeout(ctx, migrationsTimeout())
			defer cancelFn()

			code := 0
			for _, mig := range migs {
				if err := mig.Exec(ctx); err != nil {
					l.Error("unable to execute migrator", zap.Error(err))
					code = 1
				}
			}
			if err := authz.RequireNativeCutover(ctx, psqlDB); err != nil {
				l.Error("native RBAC conversion has not completed", zap.Error(err))
				code = 1
			}

			if err := shutdowner.Shutdown(fx.ExitCode(code)); err != nil {
				l.Error("unable to shut down", zap.Error(err))
			}
		}, fx.ParamTags(`group:"migrators"`, `name:"psql"`))),
	}
	providers = append(providers, c.providers()...)
	fx.New(providers...).Run()

	ensureMinRuntime(start)
}
