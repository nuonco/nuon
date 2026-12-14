package account

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

type AccessCapability struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason,omitempty"`
}

type AccessBinding struct {
	app.RoleBinding
	Status     string `json:"status"`
	ScopeLabel string `json:"scope_label,omitempty"`
	Editable   bool   `json:"editable"`
}

type AccountAccess struct {
	OrgID             string           `json:"org_id"`
	AccountID         string           `json:"account_id"`
	Bindings          []AccessBinding  `json:"bindings"`
	ProtectedBindings []AccessBinding  `json:"protected_bindings"`
	Manage            AccessCapability `json:"manage"`
	CatalogRevision   string           `json:"catalog_revision"`
	Revision          string           `json:"revision"`
}

type AccessAssignment struct {
	BindingID string                   `json:"binding_id,omitempty"`
	RoleID    string                   `json:"role_id,omitempty"`
	Scope     permissions.BindingScope `json:"scope"`
}

type SetAccountAccessRequest struct {
	Bindings        []AccessAssignment `json:"bindings"`
	CatalogRevision string             `json:"catalog_revision"`
}

type AccessError struct {
	Status             int                          `json:"-"`
	Code               string                       `json:"code"`
	Description        string                       `json:"description"`
	BindingIndex       *int                         `json:"binding_index,omitempty" extensions:"x-nullable"`
	RequiredPermission permissions.OperationID      `json:"required_permission,omitempty"`
	Authorization      *stderr.AuthorizationDetails `json:"authorization,omitempty"`
}

type AccessErrorResponse struct {
	Error     string `json:"error"`
	UserError bool   `json:"user_error"`
	AccessError
} // @name service.AccessErrorResponse

func (e AccessError) Error() string { return e.Description }

func (a *AccountAccess) ETag() string { return `"` + a.Revision + `"` }

func accessFailure(status int, code, description string) error {
	return AccessError{Status: status, Code: code, Description: description}
}

func (c *Client) GetAccountAccess(ctx context.Context, orgID, accountID string) (*AccountAccess, error) {
	ctx = cctx.Snapshot(ctx)
	if err := validateContextOrg(ctx, orgID); err != nil {
		return nil, err
	}
	var result *AccountAccess
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		client := c.withDB(tx)
		authority, err := client.authzClient.LoadManagementAuthority(ctx, orgID)
		if err != nil {
			return err
		}
		roleCatalog, err := client.authzClient.LoadRoleCatalog(ctx, orgID)
		if err != nil {
			return err
		}
		result, err = client.accessSnapshot(ctx, orgID, accountID, false, authority, roleCatalog)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return result, err
}

// accessSnapshot expects authority and roleCatalog read in the same transaction.
func (c *Client) accessSnapshot(ctx context.Context, orgID, accountID string, write bool, authority *authz.Authority, roleCatalog *authz.RoleCatalog) (*AccountAccess, error) {
	callerID, err := cctx.AccountIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	catalog, err := permissions.DefaultCatalog()
	if err != nil {
		return nil, err
	}
	canManage := func(operation permissions.OperationID) bool {
		return authority.Check(operation, permissions.Target{ResolvedTarget: permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindOrg, OrgID: orgID, ID: orgID}}}).Matched
	}
	memberOp, serviceOp := permissions.OrgMembersRead, permissions.ServiceAccountsRead
	if write {
		memberOp, serviceOp = permissions.OrgMemberRoleUpdate, permissions.ServiceAccountRoleUpdate
	}
	if !canManage(memberOp) && !canManage(serviceOp) {
		return nil, roleCatalog.ExplainDenial(orgID, authority.RequireAnyOrgOperation(orgID, memberOp, serviceOp))
	}
	if accountID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var principal app.Account
	if err := c.db.Where(app.Account{ID: accountID}).Take(&principal).Error; err != nil {
		return nil, err
	}
	var bindings []app.RoleBinding
	if err := c.db.Where(app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).Order("id").Find(&bindings).Error; err != nil {
		return nil, err
	}
	if len(bindings) == 0 && !write {
		return nil, gorm.ErrRecordNotFound
	}
	inspectOp, manageOp := memberOp, permissions.OrgMemberRoleUpdate
	if principal.AccountType == app.AccountTypeService {
		inspectOp, manageOp = serviceOp, permissions.ServiceAccountRoleUpdate
	}
	if !canManage(inspectOp) {
		return nil, roleCatalog.ExplainDenial(orgID, authority.RequireAnyOrgOperation(orgID, inspectOp))
	}
	var managed int64
	if err := c.db.Model(&app.ManagedServiceAccount{}).Where(app.ManagedServiceAccount{AccountID: accountID}).Count(&managed).Error; err != nil {
		return nil, err
	}
	var system int64
	if err := c.db.Model(&app.RoleBinding{}).
		Joins("LEFT JOIN role_definitions ON role_definitions.id = role_bindings.role_id AND role_definitions.org_id = role_bindings.org_id").
		Where(app.RoleBinding{PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).
		Where("role_bindings.source = ? OR role_definitions.workload_only", app.BindingSourceSystem).Count(&system).Error; err != nil {
		return nil, err
	}
	result := &AccountAccess{OrgID: orgID, AccountID: accountID, CatalogRevision: roleCatalog.Revision, Bindings: []AccessBinding{}, ProtectedBindings: []AccessBinding{}, Manage: AccessCapability{Allowed: true}}
	if !canManage(manageOp) {
		result.Manage = AccessCapability{Reason: "missing_management_permission"}
	}
	if callerID == accountID {
		result.Manage = AccessCapability{Reason: "self_edit_forbidden"}
	}
	if managed != 0 || system != 0 {
		result.Manage = AccessCapability{Reason: "resource_managed_account"}
	}
	if principal.AccountType == app.AccountTypeService {
		var foreign int64
		if err := c.db.Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).Not(app.RoleBinding{OrgID: orgID}).Count(&foreign).Error; err != nil {
			return nil, err
		}
		if foreign != 0 {
			result.Manage = AccessCapability{Reason: "service_account_org_mismatch"}
		}
	}
	scopes, err := c.accessScopes(orgID, bindings, write, authority)
	if err != nil {
		return nil, err
	}
	for _, binding := range bindings {
		binding.Role = roleCatalog.Definitions[binding.RoleID]
		entry := AccessBinding{RoleBinding: binding, Status: "valid", Editable: binding.Source != app.BindingSourceSystem && !roleCatalog.WorkloadOnly[binding.RoleID]}
		if binding.Role == nil {
			entry.Status = "missing_or_invalid_role"
		} else if binding.Role.ValidateIdentity() != nil || (binding.Role.WorkloadOnly && (binding.Source == app.BindingSourceCustomer || principal.AccountType != app.AccountTypeService)) {
			entry.Status = "invalid_role"
		}
		if binding.ScopeID == "*" {
			entry.ScopeLabel = "All resources (including future resources)"
		} else if scope, ok := scopes[permissions.BindingScope{Kind: binding.ScopeKind, ID: binding.ScopeID}]; ok {
			entry.ScopeLabel = scope.label
			if !scope.valid {
				entry.Status = "missing_scope"
			}
		} else if entry.Status == "valid" {
			if err := c.authzClient.ValidateBindingScope(ctx, binding); err != nil {
				if !errors.Is(err, app.ErrInvalidRoleBinding) && !errors.Is(err, gorm.ErrRecordNotFound) {
					return nil, err
				}
				entry.Status = "invalid_scope"
			}
		}
		if entry.Status == "valid" && binding.Role != nil {
			if _, err := binding.Role.Definition().Compile(catalog, orgID, permissions.BindingScope{Kind: binding.ScopeKind, ID: binding.ScopeID}); err != nil {
				entry.Status = "invalid_role"
			}
		}
		if entry.Editable {
			result.Bindings = append(result.Bindings, entry)
		} else {
			result.ProtectedBindings = append(result.ProtectedBindings, entry)
		}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(encoded)
	result.Revision = hex.EncodeToString(digest[:])
	return result, nil
}

type accessScope struct {
	label string
	valid bool
}

func (c *Client) accessScopes(orgID string, bindings []app.RoleBinding, lock bool, authority *authz.Authority) (map[permissions.BindingScope]accessScope, error) {
	result := map[permissions.BindingScope]accessScope{}
	resourceDB := func() *gorm.DB {
		db := c.db.Session(&gorm.Session{NewDB: true}).Scopes(scopes.WithDisableViews)
		if lock {
			db = db.Clauses(clause.Locking{Strength: "SHARE"})
		}
		return db
	}
	var appIDs, installIDs []string
	for _, binding := range bindings {
		scope := permissions.BindingScope{Kind: binding.ScopeKind, ID: binding.ScopeID}
		if binding.ScopeID == "*" {
			continue
		}
		switch binding.ScopeKind {
		case permissions.KindOrg:
			result[scope] = accessScope{valid: binding.ScopeID == orgID}
		case permissions.KindApp:
			appIDs = append(appIDs, binding.ScopeID)
			result[scope] = accessScope{}
		case permissions.KindInstall:
			installIDs = append(installIDs, binding.ScopeID)
			result[scope] = accessScope{}
		}
	}
	var installs []struct{ ID, AppID, Name string }
	if len(installIDs) != 0 {
		if err := resourceDB().Model(&app.Install{}).Select("id", "app_id", "name").Where(app.Install{OrgID: orgID}).Where("id IN ?", installIDs).Order("id").Find(&installs).Error; err != nil {
			return nil, err
		}
		for _, install := range installs {
			appIDs = append(appIDs, install.AppID)
		}
	}
	var apps []struct{ ID, Name string }
	if len(appIDs) != 0 {
		if err := resourceDB().Model(&app.App{}).Select("id", "name").Where(app.App{OrgID: orgID}).Where("id IN ?", appIDs).Order("id").Find(&apps).Error; err != nil {
			return nil, err
		}
	}
	canRead := func(operation permissions.OperationID, target permissions.ResolvedTarget) bool {
		return authority.Check(operation, permissions.Target{ResolvedTarget: target}).Matched
	}
	parents := map[string]bool{}
	for _, resource := range apps {
		parents[resource.ID] = true
		entry := accessScope{valid: true}
		if canRead(permissions.AppInspect, permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindApp, OrgID: orgID, ID: resource.ID}, AppID: resource.ID}) {
			entry.label = resource.Name
		}
		result[permissions.BindingScope{Kind: permissions.KindApp, ID: resource.ID}] = entry
	}
	for _, resource := range installs {
		entry := accessScope{valid: parents[resource.AppID]}
		if entry.valid && canRead(permissions.InstallInspect, permissions.ResolvedTarget{Scope: permissions.Scope{Kind: permissions.KindInstall, OrgID: orgID, ID: resource.ID}, AppID: resource.AppID, InstallID: resource.ID}) {
			entry.label = resource.Name
		}
		result[permissions.BindingScope{Kind: permissions.KindInstall, ID: resource.ID}] = entry
	}
	return result, nil
}

func (c *Client) SetAccountAccess(ctx context.Context, orgID, accountID, ifMatch string, req SetAccountAccessRequest) (*AccountAccess, error) {
	ctx = cctx.Snapshot(ctx)
	if err := validateContextOrg(ctx, orgID); err != nil {
		return nil, err
	}
	switch {
	case ifMatch == "":
		return nil, accessFailure(http.StatusPreconditionRequired, "access_precondition_required", "read the account access and supply its ETag in If-Match")
	case ifMatch == "*":
		return nil, accessFailure(http.StatusBadRequest, "concrete_access_precondition_required", "If-Match must contain the reviewed access ETag, not a wildcard")
	case req.CatalogRevision == "":
		return nil, accessFailure(http.StatusBadRequest, "catalog_revision_required", "supply the role catalog revision reviewed before saving")
	case req.Bindings == nil:
		return nil, accessFailure(http.StatusBadRequest, "bindings_required", "supply the complete desired editable bindings array")
	case accountID == "":
		return nil, gorm.ErrRecordNotFound
	}
	var result *AccountAccess
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		client := c.withDB(tx)
		if err := client.authzClient.RequireAnyOrgOperation(ctx, orgID, permissions.OrgMemberRoleUpdate, permissions.ServiceAccountRoleUpdate); err != nil {
			return err
		}
		if err := lockOrgMembership(tx, orgID); err != nil {
			return err
		}
		var membership app.RoleBinding
		if err := tx.Where(app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).Take(&membership).Error; err != nil {
			return err
		}
		authority, err := client.bindingManager(ctx, orgID, accountID, permissions.OrgMemberRoleUpdate)
		if err != nil {
			var denial authz.PermissionDeniedError
			var denied stderr.ErrAuthorization
			if !errors.As(err, &denial) || denial.Requirement.Check == nil || !errors.As(err, &denied) || denied.Authorization == nil {
				return err
			}
			details := *denied.Authorization
			details.SuggestedBindings = client.authzClient.SuggestBindings(ctx, err)
			return AccessError{Status: http.StatusForbidden, Code: "missing_management_permission", Description: denied.Description, RequiredPermission: denial.Requirement.Check.Operation, Authorization: &details}
		}
		roleCatalog, err := client.withDB(tx.Clauses(clause.Locking{Strength: "SHARE"})).authzClient.LoadRoleCatalog(ctx, orgID)
		if err != nil {
			return err
		}
		before, err := client.accessSnapshot(ctx, orgID, accountID, true, authority, roleCatalog)
		if err != nil {
			return err
		}
		if len(before.Bindings)+len(before.ProtectedBindings) == 0 {
			return gorm.ErrRecordNotFound
		}
		if !before.Manage.Allowed {
			description := "access cannot be edited: " + before.Manage.Reason
			switch before.Manage.Reason {
			case "self_edit_forbidden":
				description = "you cannot change your own access; ask another organization administrator to make this change"
			case "resource_managed_account":
				description = "manage this account through its owning resource"
			case "service_account_org_mismatch":
				description = "this service account cannot be managed from the selected organization"
			}
			return accessFailure(http.StatusForbidden, before.Manage.Reason, description)
		}
		if req.CatalogRevision != before.CatalogRevision {
			return accessFailure(http.StatusConflict, "role_catalog_changed", "role definitions have changed; review the current roles before saving")
		}
		if ifMatch != before.ETag() {
			return accessFailure(http.StatusPreconditionFailed, "access_changed", "account access has changed; review it again before saving")
		}
		if _, err := lockCustomerAccount(tx, orgID, accountID); err != nil {
			return err
		}
		return client.auditAccess(ctx, orgID, accountID, "account_access_replace", func(ctx context.Context, client *Client) error {
			if err := client.replaceAccess(ctx, orgID, accountID, before, req.Bindings, authority); err != nil {
				return err
			}
			result, err = client.accessSnapshot(ctx, orgID, accountID, true, authority, roleCatalog)
			return err
		})
	})
	return result, err
}

func (c *Client) replaceAccess(ctx context.Context, orgID, accountID string, before *AccountAccess, desired []AccessAssignment, authority *authz.Authority) error {
	existing := map[string]AccessBinding{}
	for _, binding := range before.Bindings {
		existing[binding.ID] = binding
	}
	retained := map[string]bool{}
	for index, assignment := range desired {
		if assignment.BindingID != "" {
			binding, ok := existing[assignment.BindingID]
			if !ok {
				return AccessError{Status: http.StatusNotFound, Code: "binding_not_found", Description: "binding is not an editable binding of this account; reload access and review again", BindingIndex: &index}
			}
			if (assignment.RoleID != "" && assignment.RoleID != binding.RoleID) || (assignment.Scope != (permissions.BindingScope{}) && assignment.Scope != (permissions.BindingScope{Kind: binding.ScopeKind, ID: binding.ScopeID})) {
				return AccessError{Status: http.StatusBadRequest, Code: "retained_binding_changed", Description: "a retained binding must be unchanged; submit a new assignment to replace it", BindingIndex: &index}
			}
			retained[binding.ID] = true
			continue
		}
		if err := c.requireStandardRole(orgID, index, assignment.RoleID); err != nil {
			return err
		}
		binding, err := c.grantBinding(ctx, orgID, accountID, BindingAssignment{RoleID: assignment.RoleID, Scope: assignment.Scope}, authority)
		if err != nil {
			return assignmentError(err, index)
		}
		retained[binding.ID] = true
	}
	var removed []app.RoleBinding
	for _, binding := range before.Bindings {
		if retained[binding.ID] {
			continue
		}
		if _, err := customerBinding(c.db, orgID, accountID, binding.ID, false); err != nil {
			return err
		}
		if err := c.db.Delete(&binding.RoleBinding).Error; err != nil {
			return err
		}
		removed = append(removed, binding.RoleBinding)
	}
	for _, binding := range removed {
		if err := preserveBindingAdmin(c.db, &binding); err != nil {
			var userError stderr.ErrUser
			if errors.As(err, &userError) {
				return accessFailure(http.StatusBadRequest, "final_org_admin_required", userError.Description)
			}
			return err
		}
	}
	beforeEffective := slices.ContainsFunc(append(slices.Clone(before.Bindings), before.ProtectedBindings...), func(b AccessBinding) bool { return b.Status == "valid" })
	if beforeEffective {
		remaining, err := c.authzClient.LoadBindingGrants(ctx, orgID, accountID)
		if err != nil {
			return err
		}
		if len(remaining) == 0 {
			return accessFailure(http.StatusBadRequest, "effective_access_required", "remove the member or delete the service account to remove its final effective access")
		}
	}
	return nil
}

func (c *Client) requireStandardRole(orgID string, index int, roleID string) error {
	definitions, err := app.FindRoleDefinitions(c.db.Where(app.RoleDefinition{ID: roleID, OrgID: orgID}, "id", "org_id"))
	if err != nil {
		return err
	}
	if len(definitions) == 0 {
		return AccessError{Status: http.StatusNotFound, Code: "role_not_found", Description: "role is not defined in this org", BindingIndex: &index}
	}
	role := definitions[0]
	if !role.Managed || role.SystemKey == nil || role.WorkloadOnly {
		return AccessError{Status: http.StatusBadRequest, Code: "role_not_assignable", Description: "new assignments require a standard, non-workload role", BindingIndex: &index}
	}
	return nil
}

func assignmentError(err error, index int) error {
	var denied stderr.ErrAuthorization
	if errors.As(err, &denied) {
		code := denied.Code
		if code == "" || code == "missing_permission" {
			code = "role_exceeds_caller_authority"
		}
		return AccessError{Status: http.StatusForbidden, Code: code, Description: denied.Description, BindingIndex: &index,
			RequiredPermission: permissions.OperationID(denied.RequiredPermission), Authorization: denied.Authorization}
	}
	if errors.Is(err, app.ErrInvalidRoleBinding) {
		return AccessError{Status: http.StatusBadRequest, Code: "invalid_assignment", Description: err.Error(), BindingIndex: &index}
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AccessError{Status: http.StatusNotFound, Code: "scope_not_found", Description: "scope resource is not in this org", BindingIndex: &index}
	}
	return err
}
