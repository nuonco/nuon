package account

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (c *Client) lockManagementCaller(ctx context.Context, orgID, accountID string) error {
	contextOrg, err := cctx.OrgIDFromContext(ctx)
	if err != nil || contextOrg != orgID {
		return stderr.ErrAuthorization{Err: fmt.Errorf("organization context does not match"), Description: "organization access denied"}
	}
	callerID, err := cctx.AccountIDFromContext(ctx)
	if err != nil || callerID == "" {
		return stderr.ErrAuthorization{Err: fmt.Errorf("account context is required"), Description: "organization access denied"}
	}
	if err := lockOrgMembership(c.db, orgID); err != nil {
		return err
	}
	ids := []string{callerID}
	if accountID != "" && accountID != callerID {
		ids = append(ids, accountID)
	}
	slices.Sort(ids)
	var accounts []app.Account
	if err := c.db.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", ids).Order("id").Find(&accounts).Error; err != nil {
		return err
	}
	if len(accounts) != len(ids) {
		return stderr.ErrNotFound{Err: gorm.ErrRecordNotFound}
	}
	return nil
}

func (c *Client) requirePresetGrant(ctx context.Context, orgID string, role app.RoleType, authority *authz.Authority) error {
	key, err := orgRoleKey(role)
	if err != nil {
		return err
	}
	definition, err := c.authzClient.StandardRole(ctx, orgID, key)
	if err != nil {
		return err
	}
	return authority.RequireOrgRoleGrant(*definition)
}

func (c *Client) CreateCustomerServiceAccount(ctx context.Context, orgID, subject, name string, role app.RoleType) (*app.Account, error) {
	ctx = cctx.Snapshot(ctx)
	var acct *app.Account
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		client := c.withDB(tx)
		if err := client.lockManagementCaller(ctx, orgID, ""); err != nil {
			return err
		}
		authority, err := client.authzClient.LoadManagementAuthority(ctx, orgID)
		if err != nil {
			return err
		}
		if err := authority.RequireAnyOrgOperation(orgID, permissions.ServiceAccountCreate); err != nil {
			return err
		}
		if err := client.requirePresetGrant(ctx, orgID, role, authority); err != nil {
			return err
		}
		acct, err = client.CreateOrgServiceAccount(ctx, orgID, subject, name, role)
		return err
	})
	if err != nil {
		return nil, err
	}
	return acct, nil
}

func (c *Client) AddCustomerOrgRole(ctx context.Context, orgID, accountID string, role app.RoleType) error {
	ctx = cctx.Snapshot(ctx)
	return c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		client := c.withDB(tx)
		if err := client.lockManagementCaller(ctx, orgID, accountID); err != nil {
			return err
		}
		authority, err := client.authzClient.LoadManagementAuthority(ctx, orgID)
		if err != nil {
			return err
		}
		if err := authority.RequireAnyOrgOperation(orgID, permissions.OrgMemberAdd); err != nil {
			return err
		}
		if err := client.requirePresetGrant(ctx, orgID, role, authority); err != nil {
			return err
		}
		return client.AddOrgRole(ctx, orgID, accountID, role)
	})
}

func (c *Client) SetCustomerOrgRole(ctx context.Context, orgID, accountID string, role app.RoleType) error {
	ctx = cctx.Snapshot(ctx)
	return c.manageBindings(ctx, orgID, accountID, "org_role_set", func(tx *gorm.DB, authority *authz.Authority) error {
		client := c.withDB(tx)
		var member app.RoleBinding
		if err := tx.Where(app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).Take(&member).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return stderr.ErrNotFound{Err: err}
			}
			return err
		}
		if err := client.requirePresetGrant(ctx, orgID, role, authority); err != nil {
			return err
		}
		return client.SetOrgRole(tx.Statement.Context, orgID, accountID, role)
	})
}

func (c *Client) RemoveCustomerOrgAccess(ctx context.Context, orgID, accountID string, revokeAll bool) error {
	ctx = cctx.Snapshot(ctx)
	return c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		client := c.withDB(tx)
		if err := client.lockManagementCaller(ctx, orgID, accountID); err != nil {
			return err
		}
		callerID, _ := cctx.AccountIDFromContext(ctx)
		if callerID == accountID {
			return stderr.ErrAuthorization{Err: fmt.Errorf("cannot remove your own access"), Code: "self_edit_forbidden", Description: "cannot remove your own access; ask another organization administrator to make this change"}
		}
		acct, err := lockCustomerAccount(tx, orgID, accountID)
		if err != nil {
			return err
		}
		operation := permissions.OrgMemberRemove
		if acct.AccountType == app.AccountTypeService {
			operation = permissions.ServiceAccountDelete
		}
		if err := client.authzClient.RequireOrgOperation(ctx, orgID, operation); err != nil {
			return err
		}
		var member app.RoleBinding
		if err := tx.Where(app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).Take(&member).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return stderr.ErrNotFound{Err: err}
			}
			return err
		}
		return client.RemoveOrgAccess(ctx, orgID, accountID, revokeAll)
	})
}

func (c *Client) createDedicatedTokenAccount(ctx context.Context, req StaticTokenRequest) (*app.Account, error) {
	if err := c.lockManagementCaller(ctx, req.OrgID, ""); err != nil {
		return nil, err
	}
	authority, err := c.authzClient.LoadManagementAuthority(ctx, req.OrgID)
	if err != nil {
		return nil, err
	}
	if err := authority.RequireAnyOrgOperation(req.OrgID, permissions.TokenCreate); err != nil {
		return nil, err
	}
	if err := c.requirePresetGrant(ctx, req.OrgID, req.Role, authority); err != nil {
		return nil, err
	}
	return c.CreateOrgServiceAccount(ctx, req.OrgID, DedicatedTokenSubjectPrefix(req.OrgID)+domains.NewAccountID(), req.Name, req.Role)
}
