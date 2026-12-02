package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/spf13/cobra"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"golang.org/x/term"

	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/adminops"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	runnershelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/runners/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

const (
	adminOperationTimeout = 5 * time.Minute
	adminResultMarker     = "ADMIN_RESULT"
)

type adminDeps struct {
	fx.In

	Ops *adminops.Ops
	Cfg *internal.Config
	L   *zap.Logger
}

type adminResult struct {
	Command string `json:"command"`
	Success bool   `json:"success"`
	Result  any    `json:"result,omitempty"`
	Error   string `json:"error,omitempty"`
}

type adminOperation func(ctx context.Context, deps *adminDeps) (any, error)

func (c *cli) registerAdmin() {
	adminCmd := &cobra.Command{
		Use:   "admin",
		Short: "run admin operations as one-off commands",
	}

	var force bool
	postPromotionCmd := &cobra.Command{
		Use:   "post-promotion",
		Short: "enqueue the promotion signal for the version in config, unless it is already the latest promotion",
		Args:  cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			c.runAdmin("post-promotion", func(ctx context.Context, deps *adminDeps) (any, error) {
				if force {
					return adminOutput(deps.Ops.Promote(ctx, deps.Cfg.Version))
				}
				return adminOutput(deps.Ops.PromoteOnce(ctx, deps.Cfg.Version))
			})
		},
	}
	postPromotionCmd.Flags().BoolVar(&force, "force", false, "enqueue a new promotion even if this version is already the latest")
	adminCmd.AddCommand(postPromotionCmd)

	runnersCmd := &cobra.Command{
		Use:   "runners",
		Short: "run admin operations on runners",
	}

	var updateOpts adminops.UpdateRunnersOptions
	runnersUpdateCmd := &cobra.Command{
		Use:   "update",
		Short: "set install runners to the runner image tag in config",
		Args:  cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			c.runAdmin("runners update", func(ctx context.Context, deps *adminDeps) (any, error) {
				return adminOutput(deps.Ops.UpdateInstallRunners(ctx, deps.Cfg.RunnerContainerImageTag, updateOpts))
			})
		},
	}
	runnersUpdateCmd.Flags().BoolVar(&updateOpts.DryRun, "dry-run", false, "report the runners that would be updated without changing them")
	runnersUpdateCmd.Flags().BoolVar(&updateOpts.Shutdown, "shutdown", true, "enqueue a graceful shutdown signal for each updated runner so it restarts on the new tag")
	runnersCmd.AddCommand(runnersUpdateCmd)
	adminCmd.AddCommand(runnersCmd)

	migrationsCmd := &cobra.Command{
		Use:   "migrations",
		Short: "inspect database migrations",
	}

	migrationsListCmd := &cobra.Command{
		Use:   "list",
		Short: "list recorded migrations and their status",
		Args:  cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			c.runAdmin("migrations list", func(ctx context.Context, deps *adminDeps) (any, error) {
				rows, err := deps.Ops.ListMigrations(ctx)
				if err != nil {
					return nil, err
				}

				writeMigrationsTable(os.Stdout, rows)
				return adminops.SummarizeMigrations(rows), nil
			})
		},
	}
	migrationsCmd.AddCommand(migrationsListCmd)
	adminCmd.AddCommand(migrationsCmd)

	allowedHostsCmd := &cobra.Command{
		Use:   "allowed-hosts",
		Short: "inspect app config URLs against the allowed hosts",
	}

	var scanOpts adminops.AllowedHostsScanOptions
	allowedHostsScanCmd := &cobra.Command{
		Use:   "scan",
		Short: "list every distinct app config URL by org and category, with its status under the allowed hosts in config",
		Args:  cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			c.runAdmin("allowed-hosts scan", func(ctx context.Context, deps *adminDeps) (any, error) {
				res, err := deps.Ops.ScanAllowedHosts(ctx, deps.Cfg.URLPolicy, scanOpts)
				if err != nil {
					return nil, err
				}

				writeAllowedHostsTable(os.Stdout, res.Rows)
				return res, nil
			})
		},
	}
	allowedHostsScanCmd.Flags().BoolVar(&scanOpts.AllConfigs, "all-configs", false, "scan every stored config instead of the latest per app and install")
	allowedHostsCmd.AddCommand(allowedHostsScanCmd)
	adminCmd.AddCommand(allowedHostsCmd)

	orgsCmd := &cobra.Command{
		Use:   "orgs",
		Short: "run admin operations on orgs",
	}

	var (
		deprovisionOrgID   string
		deprovisionForce   bool
		deprovisionConfirm bool
	)
	orgsDeprovisionCmd := &cobra.Command{
		Use:   "deprovision",
		Short: "enqueue the deprovision signal for an org, keeping the org in the database",
		Args:  cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			c.runAdmin("orgs deprovision", func(ctx context.Context, deps *adminDeps) (any, error) {
				org, err := deps.Ops.GetOrg(ctx, deprovisionOrgID)
				if err != nil {
					return nil, err
				}
				if err := confirmOrgOperation("deprovision", org, deprovisionConfirm); err != nil {
					return nil, err
				}
				return adminOutput(deps.Ops.DeprovisionOrg(ctx, org, deprovisionForce))
			})
		},
	}
	orgsDeprovisionCmd.Flags().StringVar(&deprovisionOrgID, "org-id", "", "The ID of the org to deprovision")
	orgsDeprovisionCmd.Flags().BoolVar(&deprovisionForce, "force", false, "Set force on the deprovision signal (the signal does not currently read it)")
	orgsDeprovisionCmd.Flags().BoolVar(&deprovisionConfirm, "confirm", false, "Confirm you want to deprovision the org, skipping the prompt")
	orgsDeprovisionCmd.MarkFlagRequired("org-id")
	orgsCmd.AddCommand(orgsDeprovisionCmd)

	var (
		forgetOrgID   string
		forgetConfirm bool
	)
	orgsForgetCmd := &cobra.Command{
		Use:   "forget",
		Short: "soft delete an org, its roles, and its service accounts without deprovisioning anything",
		Args:  cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			c.runAdmin("orgs forget", func(ctx context.Context, deps *adminDeps) (any, error) {
				org, err := deps.Ops.GetOrg(ctx, forgetOrgID)
				if err != nil {
					return nil, err
				}
				if err := confirmOrgOperation("forget", org, forgetConfirm); err != nil {
					return nil, err
				}
				return adminOutput(deps.Ops.ForgetOrg(ctx, org))
			})
		},
	}
	orgsForgetCmd.Flags().StringVar(&forgetOrgID, "org-id", "", "The ID of the org to forget")
	orgsForgetCmd.Flags().BoolVar(&forgetConfirm, "confirm", false, "Confirm you want to forget the org, skipping the prompt")
	orgsForgetCmd.MarkFlagRequired("org-id")
	orgsCmd.AddCommand(orgsForgetCmd)
	var (
		backfillOrgID string
		backfillOpts  runnershelpers.RunnerCloudIdentityBackfillOptions
	)
	orgsBackfillRunnerCloudIdentitiesCmd := &cobra.Command{
		Use:   "backfill-runner-cloud-identities",
		Short: "create the runner cloud identity binding for every AWS install runner in an org, or in one install, that does not have one",
		Args:  cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			c.runAdmin("orgs backfill-runner-cloud-identities", func(ctx context.Context, deps *adminDeps) (any, error) {
				return adminOutput(deps.Ops.BackfillRunnerCloudIdentities(ctx, backfillOrgID, backfillOpts))
			})
		},
	}
	orgsBackfillRunnerCloudIdentitiesCmd.Flags().StringVar(&backfillOrgID, "org-id", "", "The ID of the org to backfill")
	orgsBackfillRunnerCloudIdentitiesCmd.Flags().BoolVar(&backfillOpts.Reconcile, "reconcile", false, "rebind runners whose binding no longer matches the install's account or region")
	orgsBackfillRunnerCloudIdentitiesCmd.Flags().StringVar(&backfillOpts.InstallID, "install-id", "", "Limit the backfill to one install; --org-id is then optional")
	orgsBackfillRunnerCloudIdentitiesCmd.MarkFlagsOneRequired("org-id", "install-id")
	orgsCmd.AddCommand(orgsBackfillRunnerCloudIdentitiesCmd)
	adminCmd.AddCommand(orgsCmd)

	rootCmd.AddCommand(adminCmd)
}

func confirmOrgOperation(action string, org *app.Org, confirmed bool) error {
	if confirmed {
		return nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return fmt.Errorf("refusing to %s org %s without --confirm: stdin is not a terminal", action, org.ID)
	}

	fmt.Fprintf(os.Stderr, "%s org %s (%s)? [y/N]: ", action, org.Name, org.ID)
	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("unable to read confirmation: %w", err)
	}

	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	default:
		return fmt.Errorf("%s of org %s was not confirmed", action, org.ID)
	}
}

func adminOutput[T any](out *T, err error) (any, error) {
	if out == nil {
		return nil, err
	}
	return out, err
}

func (c *cli) runAdmin(command string, op adminOperation) {
	start := time.Now()

	out, err := c.execAdmin(op)
	res := adminResult{Command: command, Success: err == nil, Result: out}
	if err != nil {
		zap.L().Error("admin command failed", zap.String("command", command), zap.Error(err))
		res.Error = err.Error()
	}

	code := writeAdminResult(res)

	ensureMinRuntime(start)

	os.Exit(code)
}

func (c *cli) execAdmin(op adminOperation) (any, error) {
	var deps adminDeps
	app := fx.New(append(c.providers(), fx.Populate(&deps))...)
	if err := app.Err(); err != nil {
		return nil, fmt.Errorf("unable to build app: %w", err)
	}

	startCtx, cancelStart := context.WithTimeout(context.Background(), app.StartTimeout())
	defer cancelStart()
	if err := app.Start(startCtx); err != nil {
		return nil, fmt.Errorf("unable to start app: %w", err)
	}

	defer func() {
		stopCtx, cancelStop := context.WithTimeout(context.Background(), app.StopTimeout())
		defer cancelStop()
		if err := app.Stop(stopCtx); err != nil {
			deps.L.Error("unable to stop app", zap.Error(err))
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), adminOperationTimeout)
	defer cancel()

	ctx, err := deps.Ops.WithActor(ctx)
	if err != nil {
		return nil, err
	}

	return op(ctx, &deps)
}

func writeMigrationsTable(w io.Writer, rows []migrations.MigrationModel) {
	t := table.New().
		Border(lipgloss.NormalBorder()).
		Headers("NAME", "STATUS", "CREATED", "UPDATED", "ERROR").
		StyleFunc(func(int, int) lipgloss.Style {
			return lipgloss.NewStyle().Padding(0, 1)
		})

	for _, row := range rows {
		t.Row(
			row.Name,
			string(row.Status),
			row.CreatedAt.UTC().Format(time.RFC3339),
			row.UpdatedAt.UTC().Format(time.RFC3339),
			firstLine(row.Error),
		)
	}

	lipgloss.Fprintln(w, t)
}

func writeAllowedHostsTable(w io.Writer, rows []adminops.AllowedHostsScanRow) {
	t := table.New().
		Border(lipgloss.NormalBorder()).
		Headers("ORG", "CATEGORY", "VALUE", "STATUS", "APPS", "FIELDS").
		StyleFunc(func(int, int) lipgloss.Style {
			return lipgloss.NewStyle().Padding(0, 1)
		})

	for _, row := range rows {
		t.Row(
			row.OrgID,
			row.Category,
			row.Value,
			row.Status,
			fmt.Sprintf("%d", len(row.AppIDs)),
			strings.Join(row.Fields, ", "),
		)
	}

	lipgloss.Fprintln(w, t)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func writeAdminResult(res adminResult) int {
	code := 0
	if !res.Success {
		code = 1
	}

	body, err := json.Marshal(res)
	if err != nil {
		code = 1
		body, _ = json.Marshal(adminResult{
			Command: res.Command,
			Error:   fmt.Sprintf("unable to encode result: %s", err),
		})
	}
	fmt.Fprintf(os.Stdout, "%s %s\n", adminResultMarker, body)

	return code
}
