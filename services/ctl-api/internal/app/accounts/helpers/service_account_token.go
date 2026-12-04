package helpers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/account"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

const DefaultTokenDuration = "8760h"

// IsOrgAdmin reports whether acct has the org-admin role for orgID.
func (h *Helpers) IsOrgAdmin(acct *app.Account, orgID string) bool {
	return OrgRoleType(acct, orgID) == app.RoleTypeOrgAdmin
}

// RequireOrgAdmin loads the request's org and account and ensures the account
// is an org admin for that org.
func (h *Helpers) RequireOrgAdmin(ctx *gin.Context) (*app.Org, error) {
	return h.RequireOrgOperation(ctx, permissions.OrgMemberRoleUpdate)
}

func (h *Helpers) RequireOrgOperation(ctx *gin.Context, operation permissions.OperationID) (*app.Org, error) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := authz.RequireRequestOrgOperation(ctx.Request.Context(), org.ID, operation); err != nil {
		return nil, err
	}
	return org, nil
}

// OrgRoleType reports the account's org role for display only.
func OrgRoleType(acct *app.Account, orgID string) app.RoleType {
	var result app.RoleType
	for _, binding := range acct.RoleBindings {
		if binding.OrgID != orgID || binding.PrincipalID != acct.ID || binding.PrincipalType != app.BindingPrincipalAccount ||
			binding.DeletedAt != 0 || binding.ScopeKind != permissions.KindOrg || (binding.ScopeID != orgID && binding.ScopeID != "*") ||
			binding.Role == nil || binding.Role.OrgID != orgID || binding.Role.DeletedAt != 0 || binding.Role.SystemKey == nil {
			continue
		}
		switch *binding.Role.SystemKey {
		case roles.OrgAdmin:
			return app.RoleTypeOrgAdmin
		case roles.OrgReader:
			result = app.RoleTypeOrgReadOnly
		}
	}
	return result
}

// GetOrgServiceAccount looks up an account by ID and ensures it is a service
// account that belongs to the given org.
func (h *Helpers) GetOrgServiceAccount(ctx context.Context, orgID, accountID string) (*app.Account, error) {
	var acct app.Account
	if err := h.db.WithContext(ctx).Where(app.Account{ID: accountID}, "id").First(&acct).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, stderr.ErrNotFound{
				Err:         fmt.Errorf("service account %q not found", accountID),
				Description: "service account not found",
			}
		}
		return nil, fmt.Errorf("unable to find account: %w", err)
	}

	if acct.AccountType != app.AccountTypeService {
		return nil, stderr.ErrNotFound{
			Err:         fmt.Errorf("account %q is not a service account", accountID),
			Description: "service account not found",
		}
	}

	accounts := []app.Account{acct}
	if err := h.HydrateAccountBindings(ctx, orgID, accounts); err != nil {
		return nil, err
	}
	if len(accounts[0].RoleBindings) == 0 {
		return nil, stderr.ErrAuthorization{
			Err:         fmt.Errorf("service account %q does not belong to org %q", accountID, orgID),
			Description: "service account not found for this org",
		}
	}

	return &accounts[0], nil
}

func (h *Helpers) OrgServiceAccountIDs(ctx context.Context, orgID string, includeRunners, includeStacks bool) ([]string, error) {
	accountIDs := []string{}
	if err := h.OrgServiceAccounts(ctx, orgID, includeRunners, includeStacks).Pluck("role_bindings.principal_id", &accountIDs).Error; err != nil {
		return nil, fmt.Errorf("unable to list service account ids for org %s: %w", orgID, err)
	}

	return accountIDs, nil
}

func (h *Helpers) OrgServiceAccounts(ctx context.Context, orgID string, includeRunners, includeStacks bool) *gorm.DB {
	tx := h.db.WithContext(ctx).
		Model(&app.RoleBinding{}).
		Joins("JOIN accounts ON accounts.id = role_bindings.principal_id AND accounts.deleted_at = 0 AND accounts.account_type = ?", app.AccountTypeService).
		Where(app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount})

	excludedRoleTypes := []roles.Key{}
	if !includeRunners {
		excludedRoleTypes = append(excludedRoleTypes, roles.Runner, roles.RunnerInstall, roles.RunnerJob, roles.JobRunner, roles.JobInstall)
	}
	if !includeStacks {
		excludedRoleTypes = append(excludedRoleTypes, roles.Stack)
	}
	if len(excludedRoleTypes) > 0 {
		excludedAccounts := h.db.WithContext(ctx).Model(&app.RoleBinding{}).
			Select("role_bindings.principal_id").
			Joins("JOIN role_definitions ON role_definitions.id = role_bindings.role_id AND role_definitions.org_id = role_bindings.org_id AND role_definitions.deleted_at = 0").
			Where(app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount}).
			Where("role_definitions.system_key IN ?", excludedRoleTypes)
		tx = tx.Where("role_bindings.principal_id NOT IN (?)", excludedAccounts)
	}

	return tx.Distinct("role_bindings.principal_id")
}

// CreateServiceAccountToken creates a static token for the org's service account
// identified by accountID, optionally invalidating its existing tokens first.
func (h *Helpers) CreateServiceAccountToken(ctx *gin.Context, org *app.Org, accountID, name, duration string, invalidate bool) (*app.Token, error) {
	if duration == "" {
		duration = DefaultTokenDuration
	}

	dur, err := time.ParseDuration(duration)
	if err != nil {
		return nil, stderr.ErrUser{
			Err:         fmt.Errorf("invalid duration: %w", err),
			Description: fmt.Sprintf("invalid duration: %s", err.Error()),
		}
	}

	acct, err := h.GetOrgServiceAccount(ctx, org.ID, accountID)
	if err != nil {
		return nil, err
	}

	caller, err := cctx.AccountFromGinContext(ctx)
	if err != nil {
		return nil, err
	}

	name = strings.TrimSpace(name)
	if name == "" {
		name = acct.Email
	}

	token, err := h.acctClient.IssueCustomerStaticToken(ctx, account.StaticTokenRequest{AccountID: acct.ID, OrgID: org.ID, CreatedByID: caller.ID, Name: name, Role: OrgRoleType(acct, org.ID), Duration: dur, Invalidate: invalidate})
	if err != nil {
		return nil, fmt.Errorf("unable to create token: %w", err)
	}

	return token, nil
}
