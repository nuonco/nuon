package migration

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"reflect"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/pkg/retry"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
)

const conversionBatchSize = 100

// Skip is a live legacy assignment, or one of its bindings, that conversion
// left without native authority and that needs review.
type Skip struct {
	AssignmentID string
	AccountID    string
	OrgID        string
	Reason       string
}

// Result summarizes a conversion. Stale counts bindings whose owning resource
// no longer exists; they would grant nothing, so they are not created.
type Result struct {
	Created  int64
	Existing int
	Stale    int
	Skips    []Skip
}

func (r *Result) add(other Result) {
	r.Created += other.Created
	r.Existing += other.Existing
	r.Stale += other.Stale
	r.Skips = append(r.Skips, other.Skips...)
}

// Convert runs with legacy and native writers stopped. It seeds every live org's
// standard role definitions, then converts live legacy assignments in account
// batches. Assignments that cannot be converted are logged and skipped,
// transient database errors retry the affected step, and any other error stops
// the conversion. Reruns leave existing live or revoked bindings untouched.
func Convert(ctx context.Context, db *gorm.DB, l *zap.Logger) error {
	db = db.WithContext(ctx)
	client := authz.New(authz.Params{DB: db})
	for lastID := ""; ; {
		var ids []string
		if err := withRetry(ctx, func(ctx context.Context) error {
			return db.WithContext(ctx).Model(&app.Org{}).Where("id > ?", lastID).Order("id").Limit(conversionBatchSize).Pluck("id", &ids).Error
		}); err != nil {
			return fmt.Errorf("list orgs: %w", err)
		}
		if len(ids) == 0 {
			break
		}
		for _, id := range ids {
			err := withRetry(ctx, func(ctx context.Context) error { return client.EnsureStandardRoles(ctx, id) })
			if errors.Is(err, authz.ErrStandardRoleDrift) {
				l.Warn("native RBAC conversion left drifted standard roles unchanged", zap.String("org_id", id), zap.Error(err))
				continue
			}
			if err != nil {
				return fmt.Errorf("seed org %s: %w", id, err)
			}
		}
		lastID = ids[len(ids)-1]
	}

	var total Result
	for lastID := ""; ; {
		var ids []string
		var batch Result
		if err := withRetry(ctx, func(ctx context.Context) error {
			ids = nil
			if err := liveAssignments(db.WithContext(ctx)).Distinct("ar.account_id").Where("ar.account_id > ?", lastID).
				Order("ar.account_id").Limit(conversionBatchSize).Pluck("ar.account_id", &ids).Error; err != nil {
				return err
			}
			if len(ids) == 0 {
				return nil
			}
			var err error
			batch, err = ConvertAccounts(ctx, db, ids)
			return err
		}); err != nil {
			return fmt.Errorf("convert accounts after %q: %w", lastID, err)
		}
		if len(ids) == 0 {
			break
		}
		for _, skip := range batch.Skips {
			l.Warn("native RBAC conversion skipped legacy assignment",
				zap.String("assignment_id", skip.AssignmentID),
				zap.String("account_id", skip.AccountID),
				zap.String("org_id", skip.OrgID),
				zap.String("reason", skip.Reason))
		}
		total.add(batch)
		lastID = ids[len(ids)-1]
	}
	l.Info("native RBAC conversion finished",
		zap.Int64("bindings_created", total.Created),
		zap.Int("bindings_existing", total.Existing),
		zap.Int("bindings_stale", total.Stale),
		zap.Int("skipped", len(total.Skips)))
	return nil
}

// liveAssignments selects legacy assignments whose account, role and org are
// live and whose role belongs to the assignment's org. Deleted history granted
// nothing, so it is not converted.
func liveAssignments(tx *gorm.DB) *gorm.DB {
	return tx.Table("account_roles AS ar").
		Joins("JOIN accounts a ON a.id = ar.account_id AND a.deleted_at = 0").
		Joins("JOIN roles r ON r.id = ar.role_id AND r.deleted_at = 0 AND r.org_id = ar.org_id").
		Joins("JOIN orgs o ON o.id = ar.org_id AND o.deleted_at = 0").
		Where("ar.deleted_at = 0")
}

type assignment struct {
	ID          string
	AccountID   string
	AccountType app.AccountType
	Subject     string
	OrgID       string
	RoleID      string
	RoleType    app.RoleType
}

// ConvertAccounts converts the accounts' live legacy assignments in one
// transaction. Bindings are derived from each workload account's owning
// resource, as the runtime provisioning paths do, and validated against the
// live resource. Missing standard role definitions are seeded first.
func ConvertAccounts(ctx context.Context, db *gorm.DB, accountIDs []string) (Result, error) {
	var result Result
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result = Result{}
		var rows []assignment
		if err := liveAssignments(tx).
			Select("ar.id, ar.account_id, a.account_type, a.subject, ar.org_id, r.id AS role_id, r.role_type").
			Where("ar.account_id IN ?", accountIDs).Order("ar.id").Scan(&rows).Error; err != nil {
			return fmt.Errorf("load assignments: %w", err)
		}
		c, err := newConverter(ctx, tx, accountIDs, rows)
		if err != nil {
			return err
		}
		var bindings []app.RoleBinding
		for _, row := range rows {
			candidates, reason := c.candidates(row)
			if reason != "" {
				result.Skips = append(result.Skips, Skip{AssignmentID: row.ID, AccountID: row.AccountID, OrgID: row.OrgID, Reason: reason})
				continue
			}
			if len(candidates) == 0 && row.RoleType != app.RoleTypeHostedInstaller {
				result.Stale++
			}
			for _, candidate := range candidates {
				definition := c.definitions[row.OrgID][candidate.role]
				if definition == nil {
					result.Skips = append(result.Skips, Skip{AssignmentID: row.ID, AccountID: row.AccountID, OrgID: row.OrgID,
						Reason: fmt.Sprintf("standard_role_unavailable:%s: %s", candidate.role, authz.ErrStandardRoleDrift)})
					continue
				}
				binding := app.RoleBinding{OrgID: row.OrgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: row.AccountID,
					RoleID: definition.ID, Source: app.BindingSourceBackfill, ScopeKind: candidate.kind, ScopeID: candidate.id}
				key := bindingKey(binding)
				if revoked, ok := c.existing[key]; ok {
					if revoked {
						result.Skips = append(result.Skips, Skip{AssignmentID: row.ID, AccountID: row.AccountID, OrgID: row.OrgID,
							Reason: "revoked_native_binding:" + string(candidate.role)})
					} else {
						result.Existing++
					}
					continue
				}
				if err := c.client.ValidateBindingScope(ctx, binding); err != nil {
					if errors.Is(err, app.ErrInvalidRoleBinding) || errors.Is(err, gorm.ErrRecordNotFound) {
						result.Stale++
						continue
					}
					return err
				}
				c.existing[key] = false
				bindings = append(bindings, binding)
			}
		}
		if len(bindings) == 0 {
			return nil
		}
		// An earlier attempt may have committed before its acknowledgement was lost.
		insert := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&bindings)
		result.Created = insert.RowsAffected
		return insert.Error
	})
	return result, err
}

type candidate struct {
	role roles.Key
	kind permissions.ResourceKind
	id   string
}

// converter holds the batch's legacy roles, owning resources, standard
// definitions and existing native bindings, each loaded with one query.
type converter struct {
	client      *authz.Client
	roles       map[string]*app.Role
	jobs        map[string]string // job ID to runner ID
	runners     map[string]string // runner ID to runner group ID
	groups      map[string]app.RunnerGroup
	stacks      map[string]string // stack ID to install ID
	collectors  map[string]string // account ID to install ID
	definitions map[string]map[roles.Key]*app.RoleDefinition
	existing    map[[4]string]bool // binding key to revoked
}

func newConverter(ctx context.Context, tx *gorm.DB, accountIDs []string, rows []assignment) (*converter, error) {
	c := &converter{client: authz.New(authz.Params{DB: tx}), roles: map[string]*app.Role{}, jobs: map[string]string{},
		runners: map[string]string{}, groups: map[string]app.RunnerGroup{}, stacks: map[string]string{},
		collectors: map[string]string{}, definitions: map[string]map[roles.Key]*app.RoleDefinition{}, existing: map[[4]string]bool{}}
	var roleIDs, orgIDs, jobIDs, runnerIDs, stackIDs, collectorIDs []string
	for _, row := range rows {
		roleIDs, orgIDs = append(roleIDs, row.RoleID), append(orgIDs, row.OrgID)
		switch row.RoleType {
		case app.RoleTypeRunner, app.RoleTypeRunnerIdentity:
			runnerIDs = append(runnerIDs, row.Subject)
		case app.RoleTypeRunnerInstall:
			// Job accounts held an install role before job bindings carried their install.
			runnerIDs, jobIDs = append(runnerIDs, row.Subject), append(jobIDs, row.Subject)
		case app.RoleTypeRunnerJob:
			jobIDs = append(jobIDs, row.Subject)
		case app.RoleTypeStack:
			stackIDs = append(stackIDs, row.Subject)
		case app.RoleTypeTelemetryCollector:
			collectorIDs = append(collectorIDs, row.AccountID)
		}
	}

	var legacyRoles []app.Role
	if err := tx.Model(&app.Role{}).Select("id", "org_id", "role_type", "version").Where(map[string]any{"id": roleIDs}).Scan(&legacyRoles).Error; err != nil {
		return nil, fmt.Errorf("load roles: %w", err)
	}
	for i := range legacyRoles {
		c.roles[legacyRoles[i].ID] = &legacyRoles[i]
	}
	// Scanned without hooks, so a malformed policy skips its role instead of
	// failing the batch.
	var policies []app.Policy
	if err := tx.Model(&app.Policy{}).Select("id", "role_id", "org_id", "permissions", "document").
		Where(map[string]any{"role_id": roleIDs}).Where("deleted_at = 0").Scan(&policies).Error; err != nil {
		return nil, fmt.Errorf("load policies: %w", err)
	}
	for _, policy := range policies {
		role := c.roles[policy.RoleID]
		role.Policies = append(role.Policies, policy)
	}
	var jobs []app.RunnerJob
	if err := tx.Model(&app.RunnerJob{}).Select("id", "runner_id").Where(map[string]any{"id": jobIDs}).Scan(&jobs).Error; err != nil {
		return nil, fmt.Errorf("load jobs: %w", err)
	}
	for _, job := range jobs {
		c.jobs[job.ID] = job.RunnerID
		runnerIDs = append(runnerIDs, job.RunnerID)
	}
	var runners []app.Runner
	if err := tx.Model(&app.Runner{}).Select("id", "runner_group_id").Where(map[string]any{"id": runnerIDs}).Scan(&runners).Error; err != nil {
		return nil, fmt.Errorf("load runners: %w", err)
	}
	groupIDs := make([]string, 0, len(runners))
	for _, runner := range runners {
		c.runners[runner.ID] = runner.RunnerGroupID
		groupIDs = append(groupIDs, runner.RunnerGroupID)
	}
	var groups []app.RunnerGroup
	if err := tx.Model(&app.RunnerGroup{}).Select("id", "type", "owner_id").Where(map[string]any{"id": groupIDs}).Scan(&groups).Error; err != nil {
		return nil, fmt.Errorf("load runner groups: %w", err)
	}
	for _, group := range groups {
		c.groups[group.ID] = group
	}
	var stacks []app.InstallStack
	if err := tx.Model(&app.InstallStack{}).Select("id", "install_id").Where(map[string]any{"id": stackIDs}).Scan(&stacks).Error; err != nil {
		return nil, fmt.Errorf("load stacks: %w", err)
	}
	for _, stack := range stacks {
		c.stacks[stack.ID] = stack.InstallID
	}
	var collectors []app.ManagedServiceAccount
	if err := tx.Where(app.ManagedServiceAccount{Purpose: app.ManagedServiceAccountPurposeTelemetryCollector}).
		Where(map[string]any{"account_id": collectorIDs}).Find(&collectors).Error; err != nil {
		return nil, fmt.Errorf("load telemetry collectors: %w", err)
	}
	for _, collector := range collectors {
		c.collectors[collector.AccountID] = collector.OwnerID
	}

	// Convert seeds every org first; this covers orgs created since and direct callers.
	var seeded []struct {
		OrgID string
		Count int
	}
	if err := tx.Unscoped().Model(&app.RoleDefinition{}).Select("org_id, count(*) AS count").
		Where(map[string]any{"org_id": orgIDs}).Where("system_key IS NOT NULL").Group("org_id").Scan(&seeded).Error; err != nil {
		return nil, fmt.Errorf("count standard roles: %w", err)
	}
	complete := map[string]bool{}
	for _, org := range seeded {
		complete[org.OrgID] = org.Count >= len(roles.Definitions())
	}
	for _, orgID := range orgIDs {
		if complete[orgID] {
			continue
		}
		if err := c.client.EnsureStandardRoles(ctx, orgID); err != nil && !errors.Is(err, authz.ErrStandardRoleDrift) {
			return nil, fmt.Errorf("seed org %s: %w", orgID, err)
		}
		complete[orgID] = true
	}
	definitions, err := app.FindRoleDefinitions(tx.Where(map[string]any{"org_id": orgIDs}).Where("system_key IS NOT NULL"))
	if err != nil {
		return nil, fmt.Errorf("load standard roles: %w", err)
	}
	for i := range definitions {
		definition := &definitions[i]
		template, err := roles.Lookup(*definition.SystemKey)
		// Drifted definitions are left for an explicit data migration.
		if err != nil || !definition.Managed || !reflect.DeepEqual(definition.Definition(), template) {
			continue
		}
		if c.definitions[definition.OrgID] == nil {
			c.definitions[definition.OrgID] = map[roles.Key]*app.RoleDefinition{}
		}
		c.definitions[definition.OrgID][template.Key] = definition
	}
	// An existing binding came from an earlier run or a deliberate native
	// change; a revoked one is never recreated.
	var existing []app.RoleBinding
	if err := tx.Unscoped().Where(app.RoleBinding{PrincipalType: app.BindingPrincipalAccount}).
		Where(map[string]any{"principal_id": accountIDs}).Find(&existing).Error; err != nil {
		return nil, fmt.Errorf("load native bindings: %w", err)
	}
	for _, binding := range existing {
		c.existing[bindingKey(binding)] = binding.DeletedAt != 0
	}
	return c, nil
}

// runnerInstall returns the install a live runner serves, or "" for org
// runners and runners whose group is gone.
func (c *converter) runnerInstall(runnerID string) string {
	group, ok := c.groups[c.runners[runnerID]]
	if !ok || group.Type != app.RunnerGroupTypeInstall {
		return ""
	}
	return group.OwnerID
}

// candidates maps a legacy assignment to native bindings. An empty result
// without a reason means the owning resource no longer exists.
func (c *converter) candidates(row assignment) ([]candidate, string) {
	if row.RoleType == app.RoleTypeHostedInstaller {
		// Deprecated and unused; it maps to no native role.
		return nil, ""
	}
	role := c.roles[row.RoleID]
	if len(role.Policies) != 1 {
		return nil, "expected_one_live_policy"
	}
	api, enforced, err := authz.APIFromRole(role)
	if err != nil {
		return nil, "invalid_policy: " + err.Error()
	}
	switch row.RoleType {
	case app.RoleTypeOrgAdmin, app.RoleTypeOrgReadOnly:
		key, verb := roles.OrgAdmin, "all"
		if row.RoleType == app.RoleTypeOrgReadOnly {
			key, verb = roles.OrgReader, "read"
		}
		// A customer role must keep its preset shape; a narrowed or
		// workload-restricted role would gain access as a standard role.
		projection, err := role.Policies[0].PermissionProjection()
		if err != nil {
			return nil, "invalid_policy: " + err.Error()
		}
		delete(projection, permissions.APIPermissionKey)
		granted := projection[row.OrgID]
		if len(projection) != 1 || granted == nil || *granted != verb || (enforced && api != permissions.APICtl) {
			return nil, "modified_customer_policy"
		}
		return []candidate{{key, permissions.KindOrg, row.OrgID}}, ""
	}
	if row.AccountType != app.AccountTypeService {
		return nil, "workload_requires_service_account"
	}
	switch row.RoleType {
	case app.RoleTypeRunner, app.RoleTypeRunnerIdentity:
		result := []candidate{{roles.Runner, permissions.KindRunner, row.Subject}}
		if install := c.runnerInstall(row.Subject); install != "" {
			result = append(result, candidate{roles.RunnerInstall, permissions.KindInstall, install})
		}
		return result, ""
	case app.RoleTypeRunnerInstall:
		if runnerID, ok := c.jobs[row.Subject]; ok {
			if install := c.runnerInstall(runnerID); install != "" {
				return []candidate{{roles.JobInstall, permissions.KindInstall, install}}, ""
			}
			return nil, ""
		}
		if install := c.runnerInstall(row.Subject); install != "" {
			return []candidate{{roles.RunnerInstall, permissions.KindInstall, install}}, ""
		}
		return nil, ""
	case app.RoleTypeRunnerJob:
		result := []candidate{{roles.RunnerJob, permissions.KindRunnerJob, row.Subject}}
		runnerID := c.jobs[row.Subject]
		if runnerID != "" {
			result = append(result, candidate{roles.JobRunner, permissions.KindRunner, runnerID})
		}
		if install := c.runnerInstall(runnerID); install != "" {
			result = append(result, candidate{roles.JobInstall, permissions.KindInstall, install})
		}
		return result, ""
	case app.RoleTypeStack:
		if install := c.stacks[row.Subject]; install != "" {
			return []candidate{{roles.Stack, permissions.KindInstall, install}}, ""
		}
		return nil, ""
	case app.RoleTypeTelemetryCollector:
		if install := c.collectors[row.AccountID]; install != "" {
			return []candidate{{roles.TelemetryCollector, permissions.KindInstall, install}}, ""
		}
		return nil, ""
	case app.RoleTypePhoneHome:
		return []candidate{{roles.PhoneHome, permissions.KindPhoneHome, row.Subject}}, ""
	case app.RoleTypeLogStream:
		return []candidate{{roles.LogStream, permissions.KindLogStream, row.Subject}}, ""
	}
	return nil, "unsupported_role_type:" + string(row.RoleType)
}

func bindingKey(binding app.RoleBinding) [4]string {
	return [4]string{binding.PrincipalID, binding.RoleID, string(binding.ScopeKind), binding.ScopeID}
}

func withRetry(ctx context.Context, fn func(context.Context) error) error {
	return retry.Retry(ctx, func(ctx context.Context) error {
		err := fn(ctx)
		if err != nil && !transient(err) {
			return retry.AsNonRetryable(err)
		}
		return err
	}, retry.WithMaxAttempts(3), retry.WithSleep(2*time.Second))
}

// transient reports database errors that can succeed when the whole
// transaction is retried. Retrying is safe because conversion is idempotent.
func transient(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "40001", "40P01", "55P03", "57P01":
			return true
		}
		return strings.HasPrefix(pgErr.Code, "08")
	}
	var netErr net.Error
	return errors.Is(err, driver.ErrBadConn) || errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &netErr) || pgconn.SafeToRetry(err)
}
