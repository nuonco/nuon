package account

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type BindingAssignment struct {
	RoleID string                   `json:"role_id"`
	Scope  permissions.BindingScope `json:"scope"`
}

func (c *Client) GrantBinding(ctx context.Context, orgID, accountID string, assignment BindingAssignment) (*app.RoleBinding, error) {
	ctx = cctx.Snapshot(ctx)
	var binding *app.RoleBinding
	err := c.manageBindings(ctx, orgID, accountID, func(tx *gorm.DB, grants []*permissions.CompiledGrant) error {
		var member app.RoleBinding
		if err := tx.Where(app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).Take(&member).Error; err != nil {
			return fmt.Errorf("principal is not an org member: %w", err)
		}
		var err error
		binding, err = c.withDB(tx).grantBinding(ctx, orgID, accountID, assignment, grants)
		return err
	})
	if err != nil {
		return nil, err
	}
	return binding, nil
}

func (c *Client) ReplaceBinding(ctx context.Context, orgID, accountID, bindingID string, assignment BindingAssignment) (*app.RoleBinding, error) {
	ctx = cctx.Snapshot(ctx)
	var replacement *app.RoleBinding
	err := c.manageBindings(ctx, orgID, accountID, func(tx *gorm.DB, grants []*permissions.CompiledGrant) error {
		binding, err := customerBinding(tx, orgID, accountID, bindingID, false)
		if err != nil {
			return err
		}
		if binding.RoleID == assignment.RoleID && binding.ScopeKind == assignment.Scope.Kind && binding.ScopeID == assignment.Scope.ID {
			replacement, err = c.withDB(tx).grantBinding(ctx, orgID, accountID, assignment, grants)
			return err
		}
		if err := tx.Delete(binding).Error; err != nil {
			return err
		}
		replacement, err = c.withDB(tx).grantBinding(ctx, orgID, accountID, assignment, grants)
		if err != nil {
			return err
		}
		return preserveBindingAdmin(tx, binding)
	})
	if err != nil {
		return nil, err
	}
	return replacement, nil
}

// RevokeBinding soft-deletes an assignment, retaining the account and credentials.
// Removing the final binding requires the explicit membership/account removal path.
func (c *Client) RevokeBinding(ctx context.Context, orgID, accountID, bindingID string) error {
	ctx = cctx.Snapshot(ctx)
	return c.manageBindings(ctx, orgID, accountID, func(tx *gorm.DB, _ []*permissions.CompiledGrant) error {
		binding, err := customerBinding(tx, orgID, accountID, bindingID, true)
		if err != nil {
			return err
		}
		if binding.DeletedAt != 0 {
			return nil
		}
		final, err := c.withDB(tx).finalEffectiveBinding(ctx, orgID, accountID, *binding)
		if err != nil {
			return err
		}
		if final {
			return stderr.NewInvalidRequest(fmt.Errorf("cannot revoke the last binding; remove the member from the organization or delete the service account instead"))
		}
		if err := tx.Delete(binding).Error; err != nil {
			return err
		}
		return preserveBindingAdmin(tx, binding)
	})
}

// finalEffectiveBinding reports whether binding is the account's only binding in
// the org that still grants authority. Stale bindings, whose role or scoped
// resource no longer exists, grant nothing: revoking one is always allowed, and
// they do not count as remaining access.
func (c *Client) finalEffectiveBinding(ctx context.Context, orgID, accountID string, binding app.RoleBinding) (bool, error) {
	effective := func(b app.RoleBinding) (bool, error) {
		err := c.authzClient.ValidateBindingScope(ctx, b)
		if errors.Is(err, app.ErrInvalidRoleBinding) || errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return err == nil, err
	}
	if ok, err := effective(binding); err != nil || !ok {
		return false, err
	}
	var others []app.RoleBinding
	if err := c.db.WithContext(ctx).Where(app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).
		Not(app.RoleBinding{ID: binding.ID}).Find(&others).Error; err != nil {
		return false, err
	}
	for _, other := range others {
		if ok, err := effective(other); err != nil || ok {
			return false, err
		}
	}
	return true, nil
}

func (c *Client) CreateScopedServiceAccount(ctx context.Context, orgID, subject, name string, assignments []BindingAssignment) (*app.Account, error) {
	ctx = cctx.Snapshot(ctx)
	if len(assignments) == 0 {
		return nil, stderr.NewInvalidRequest(fmt.Errorf("scoped service account requires at least one binding"))
	}
	var acct *app.Account
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		grants, err := c.withDB(tx).bindingManager(ctx, orgID, "", permissions.ServiceAccountCreate)
		if err != nil {
			return err
		}
		client := c.withDB(tx)
		acct, err = client.CreateServiceAccount(ctx, subject, name)
		if err != nil {
			return err
		}
		for _, assignment := range assignments {
			if _, err := client.grantBinding(ctx, orgID, acct.ID, assignment, grants); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return acct, nil
}

func (c *Client) manageBindings(ctx context.Context, orgID, accountID string, mutate func(*gorm.DB, []*permissions.CompiledGrant) error) error {
	callerID, err := cctx.AccountIDFromContext(ctx)
	if err != nil {
		return err
	}
	if callerID == accountID {
		return stderr.ErrAuthorization{Err: fmt.Errorf("cannot change your own bindings"), Description: "cannot change your own bindings"}
	}
	return c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		grants, err := c.withDB(tx).bindingManager(ctx, orgID, accountID, permissions.OrgMemberRoleUpdate)
		if err != nil {
			return err
		}
		if _, err := lockCustomerAccount(tx, orgID, accountID); err != nil {
			return err
		}
		return mutate(tx, grants)
	})
}

// bindingManager runs inside the mutation's transaction: lock the org, then
// accounts in ID order, then reload authority. This prevents concurrent
// revocation from racing the management check and the resulting assignment.
func (c *Client) bindingManager(ctx context.Context, orgID, accountID string, operation permissions.OperationID) ([]*permissions.CompiledGrant, error) {
	if err := (permissions.Scope{Kind: permissions.KindOrg, OrgID: orgID, ID: orgID}).ValidateShape(); err != nil {
		return nil, err
	}
	if err := validateContextOrg(ctx, orgID); err != nil {
		return nil, err
	}
	if err := lockOrgMembership(c.db, orgID); err != nil {
		return nil, err
	}
	callerID, err := cctx.AccountIDFromContext(ctx)
	if err != nil || callerID == "" {
		return nil, fmt.Errorf("binding management requires a caller")
	}
	ids := []string{callerID}
	if accountID != "" {
		ids = append(ids, accountID)
	}
	var accounts []struct {
		ID          string
		AccountType app.AccountType
	}
	if err := c.db.Model(&app.Account{}).Select("id", "account_type").Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id IN ?", ids).Order("id").Find(&accounts).Error; err != nil {
		return nil, err
	}
	if len(accounts) != len(ids) {
		return nil, stderr.ErrNotFound{Err: gorm.ErrRecordNotFound}
	}
	for _, acct := range accounts {
		if acct.ID == accountID && acct.AccountType == app.AccountTypeService {
			operation = permissions.ServiceAccountRoleUpdate
		}
	}
	grants, err := c.authzClient.LoadBindingGrants(ctx, orgID, callerID)
	if err != nil {
		return nil, err
	}
	catalog, err := permissions.DefaultCatalog()
	if err != nil {
		return nil, err
	}
	if !catalog.Match(permissions.Check{Operation: operation, Grants: grants,
		Target: permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindOrg, OrgID: orgID, ID: orgID}}}}).Matched {
		return nil, stderr.ErrAuthorization{Err: fmt.Errorf("binding management is not authorized"), Description: "organization access denied"}
	}
	return grants, nil
}

// grantBinding requires org-wide authority for every candidate operation, even
// for a narrower assignment. Its caller separately authorizes management.
func (c *Client) grantBinding(ctx context.Context, orgID, accountID string, assignment BindingAssignment, grants []*permissions.CompiledGrant) (*app.RoleBinding, error) {
	binding := app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID,
		RoleID: assignment.RoleID, ScopeKind: assignment.Scope.Kind, ScopeID: assignment.Scope.ID, Source: app.BindingSourceCustomer}
	if err := c.withDB(c.db.Clauses(clause.Locking{Strength: "SHARE"})).authzClient.ValidateBindingScope(ctx, binding); err != nil {
		return nil, err
	}
	catalog, err := permissions.DefaultCatalog()
	if err != nil {
		return nil, err
	}
	role, err := binding.ResolveRole(c.db)
	if err != nil {
		return nil, err
	}
	candidate, err := role.Definition().Compile(catalog, orgID, assignment.Scope)
	if err != nil {
		return nil, err
	}
	operations := candidate.Operations()
	for _, operation := range catalog.Operations() {
		if !slices.Contains(operations, operation.ID) {
			continue
		}
		scopes, err := catalog.QueryScopes(operation.ID, operation.Targets[0], orgID, grants)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(scopes, func(scope permissions.BindingScope) bool {
			return scope.Kind == permissions.KindOrg && (scope.ID == orgID || scope.ID == "*")
		}) {
			return nil, stderr.ErrAuthorization{Err: fmt.Errorf("cannot grant %s without org-wide authority", operation.ID), Description: "role exceeds caller authority"}
		}
	}
	var existing app.RoleBinding
	err = c.db.Where(app.RoleBinding{OrgID: orgID, PrincipalType: binding.PrincipalType, PrincipalID: accountID,
		RoleID: binding.RoleID, ScopeKind: binding.ScopeKind, ScopeID: binding.ScopeID}).Take(&existing).Error
	if err == nil {
		if existing.Source == app.BindingSourceSystem {
			return nil, stderr.ErrAuthorization{Err: fmt.Errorf("system bindings cannot be managed here"), Description: "manage this binding through its owning resource"}
		}
		return &existing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err := c.db.Create(&binding).Error; err != nil {
		return nil, err
	}
	return &binding, nil
}

func customerBinding(tx *gorm.DB, orgID, accountID, bindingID string, revoked bool) (*app.RoleBinding, error) {
	if bindingID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	query := tx.Session(&gorm.Session{NewDB: true})
	if revoked {
		query = query.Unscoped()
	}
	var binding app.RoleBinding
	if err := query.Where(app.RoleBinding{ID: bindingID, OrgID: orgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).Take(&binding).Error; err != nil {
		return nil, err
	}
	// Eligibility depends on workload status, so stale permissions can still be
	// removed while retained workload definitions stay protected.
	var role app.RoleDefinition
	err := tx.Session(&gorm.Session{NewDB: true}).Unscoped().Select("workload_only").Where(app.RoleDefinition{ID: binding.RoleID, OrgID: orgID}, "id", "org_id").Take(&role).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if role.WorkloadOnly || binding.Source == app.BindingSourceSystem {
		return nil, stderr.ErrAuthorization{Err: fmt.Errorf("system bindings cannot be managed here"), Description: "manage this binding through its owning resource"}
	}
	return &binding, nil
}

// preserveBindingAdmin runs after the mutation, under the org membership lock.
// Returning an error rolls back removal of the last valid standard org admin.
func preserveBindingAdmin(tx *gorm.DB, removed *app.RoleBinding) error {
	role, err := removed.ResolveRole(tx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, app.ErrInvalidRoleBinding) {
			return nil
		}
		return err
	}
	if role.SystemKey == nil || *role.SystemKey != roles.OrgAdmin {
		return nil
	}
	var admins int64
	if err := tx.Model(&app.RoleBinding{}).
		Joins("JOIN accounts ON accounts.id = role_bindings.principal_id AND accounts.deleted_at = 0").
		Where(app.RoleBinding{OrgID: removed.OrgID, PrincipalType: app.BindingPrincipalAccount, RoleID: removed.RoleID, ScopeKind: permissions.KindOrg}).
		Where("scope_id IN ?", []string{removed.OrgID, "*"}).Count(&admins).Error; err != nil {
		return err
	}
	if admins == 0 {
		return stderr.ErrUser{
			Err:         fmt.Errorf("cannot remove the last org admin"),
			Description: "the org must have at least one admin; promote another member before changing this role",
		}
	}
	return nil
}
