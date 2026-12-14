package account

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (c *Client) CreateOrgServiceAccount(ctx context.Context, orgID, subject, name string, role app.RoleType) (*app.Account, error) {
	ctx = cctx.Snapshot(ctx)
	var acct *app.Account
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockOrgMembership(tx, orgID); err != nil {
			return err
		}
		client := c.withDB(tx)
		var err error
		acct, err = client.EnsureServiceAccount(ctx, subject, name)
		if err != nil {
			return err
		}
		return client.AddOrgRole(ctx, orgID, acct.ID, role)
	})
	if err != nil {
		return nil, err
	}
	return acct, nil
}

func lockOrg(tx *gorm.DB, orgID string) error {
	if orgID == "" {
		return fmt.Errorf("org ID is required")
	}
	// KEY SHARE conflicts only with org cleanup's FOR UPDATE, not with org updates.
	return tx.Select("id").Clauses(clause.Locking{Strength: "KEY SHARE"}).Where(app.Org{ID: orgID}).Take(&app.Org{}).Error
}

// AddOrgRole assigns an org preset during trusted lifecycle operations.
// AddCustomerOrgRole adds the caller authorization required by customer endpoints.
func (c *Client) AddOrgRole(ctx context.Context, orgID, accountID string, role app.RoleType) error {
	ctx = cctx.Snapshot(ctx)
	return c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockOrgMembership(tx, orgID); err != nil {
			return err
		}
		if _, err := lockCustomerAccount(tx, orgID, accountID); err != nil {
			return err
		}
		return c.withDB(tx).auditAccess(ctx, orgID, accountID, "org_role_add", func(ctx context.Context, client *Client) error {
			return ensureOrgBinding(client.db, orgID, accountID, role)
		})
	})
}

// SetOrgRole replaces only org Admin/Reader presets, preserving other scoped
// assignments. Customer-facing entrypoints must use SetCustomerOrgRole to
// authorize management and verify that the caller may grant the selected role.
func (c *Client) SetOrgRole(ctx context.Context, orgID, accountID string, role app.RoleType) error {
	ctx = cctx.Snapshot(ctx)
	return c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockOrgMembership(tx, orgID); err != nil {
			return err
		}
		if _, err := lockCustomerAccount(tx, orgID, accountID); err != nil {
			return err
		}
		return c.withDB(tx).auditAccess(ctx, orgID, accountID, "org_role_set", func(ctx context.Context, client *Client) error {
			tx := client.db
			if err := ensureOrgBinding(tx, orgID, accountID, role); err != nil {
				return err
			}
			key, _ := orgRoleKey(role)
			selected, err := c.withDB(tx).authzClient.StandardRole(ctx, orgID, key)
			if err != nil {
				return err
			}
			var presets []string
			if err := tx.Model(&app.RoleDefinition{}).Where(app.RoleDefinition{OrgID: orgID}).
				Where("system_key IN ?", []roles.Key{roles.OrgAdmin, roles.OrgReader}).Pluck("id", &presets).Error; err != nil {
				return err
			}
			var replaced []app.RoleBinding
			if err := tx.Where(app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID, ScopeKind: permissions.KindOrg}).
				Where("role_id IN ?", presets).
				Where("scope_id IN ?", []string{orgID, "*"}).Find(&replaced).Error; err != nil {
				return err
			}
			for _, binding := range replaced {
				if binding.RoleID == selected.ID && binding.ScopeID == orgID {
					continue
				}
				if binding.Source == app.BindingSourceSystem {
					return stderr.ErrAuthorization{Err: fmt.Errorf("system bindings cannot be managed here"), Code: "managed_binding", Description: "manage this binding through its owning resource"}
				}
				if err := tx.Delete(&binding).Error; err != nil {
					return err
				}
				if err := preserveBindingAdmin(tx, &binding); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

func (c *Client) RenameServiceAccount(ctx context.Context, accountID, name string) error {
	ctx = cctx.Snapshot(ctx)
	return c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authz.RequireUserManaged(tx, accountID); err != nil {
			return err
		}
		return tx.Model(&app.Account{}).Where(app.Account{ID: accountID, AccountType: app.AccountTypeService}).Update("name", name).Error
	})
}

func (c *Client) RemoveOrgAccess(ctx context.Context, orgID, accountID string, revokeAll bool) error {
	ctx = cctx.Snapshot(ctx)
	return c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockOrgMembership(tx, orgID); err != nil {
			return err
		}
		acct, err := lockCustomerAccount(tx, orgID, accountID)
		if err != nil {
			return err
		}
		return c.withDB(tx).auditAccess(ctx, orgID, accountID, "org_access_remove", func(ctx context.Context, client *Client) error {
			tx := client.db
			var bindings []app.RoleBinding
			if err := tx.Where(app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).Find(&bindings).Error; err != nil {
				return err
			}
			for _, binding := range bindings {
				if _, err := customerBinding(tx, orgID, accountID, binding.ID, false); err != nil {
					return err
				}
			}
			if len(bindings) != 0 {
				if err := tx.Delete(&bindings).Error; err != nil {
					return err
				}
				for _, binding := range bindings {
					if err := preserveBindingAdmin(tx, &binding); err != nil {
						return err
					}
				}
			}
			if err := tx.Unscoped().Where(app.OrgInvite{OrgID: orgID, Email: acct.Email}).Delete(&app.OrgInvite{}).Error; err != nil {
				return err
			}
			if revokeAll {
				return revokeAccountCredentials(tx, accountID)
			}
			return c.withDB(tx).RevokeOrgTokens(ctx, orgID, accountID)
		})
	})
}

// Serialize membership changes so concurrent removals cannot each observe the
// other account as the remaining admin. Acquire this before account locks.
func lockOrgMembership(tx *gorm.DB, orgID string) error {
	if orgID == "" {
		return fmt.Errorf("org ID is required")
	}
	err := tx.Select("id").Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Where(app.Org{ID: orgID}).Take(&app.Org{}).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return stderr.ErrNotFound{Err: err}
	}
	return err
}

func lockCustomerAccount(tx *gorm.DB, orgID, accountID string) (*app.Account, error) {
	if accountID == "" {
		return nil, stderr.ErrNotFound{Err: gorm.ErrRecordNotFound}
	}
	var acct app.Account
	if err := tx.Select("id", "account_type", "email").Clauses(clause.Locking{Strength: "UPDATE"}).Where(app.Account{ID: accountID}).Take(&acct).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, stderr.ErrNotFound{Err: err}
		}
		return nil, err
	}
	if err := authz.RequireUserManaged(tx, accountID); err != nil {
		return nil, err
	}
	if acct.AccountType == app.AccountTypeService {
		var foreign int64
		if err := tx.Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).
			Not(app.RoleBinding{OrgID: orgID}).Count(&foreign).Error; err != nil {
			return nil, err
		}
		if foreign != 0 {
			return nil, stderr.ErrAuthorization{Err: fmt.Errorf("service account has bindings outside its owning org"), Description: "service account belongs to another organization"}
		}
	}
	return &acct, nil
}

func orgRoleKey(role app.RoleType) (roles.Key, error) {
	switch role {
	case app.RoleTypeOrgAdmin:
		return roles.OrgAdmin, nil
	case app.RoleTypeOrgReadOnly:
		return roles.OrgReader, nil
	default:
		return "", fmt.Errorf("unsupported org role %q", role)
	}
}

func ensureOrgBinding(tx *gorm.DB, orgID, accountID string, role app.RoleType) error {
	key, err := orgRoleKey(role)
	if err != nil {
		return err
	}
	definition, err := authz.New(authz.Params{DB: tx}).StandardRole(tx.Statement.Context, orgID, key)
	if err != nil {
		return err
	}
	binding := app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID,
		RoleID: definition.ID, ScopeKind: permissions.KindOrg, ScopeID: orgID}
	var existing app.RoleBinding
	if err := tx.Where(binding).Take(&existing).Error; err == nil {
		if existing.Source == app.BindingSourceSystem {
			return stderr.ErrAuthorization{Err: fmt.Errorf("system bindings cannot be managed here"), Code: "managed_binding", Description: "manage this binding through its owning resource"}
		}
		return nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	binding.Source = app.BindingSourceCustomer
	return tx.Create(&binding).Error
}
