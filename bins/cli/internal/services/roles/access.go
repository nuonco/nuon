package roles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/nuonco/nuon/bins/cli/internal/agentmode"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/bins/cli/internal/ui/bubbles"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

// AccessFile is the versioned JSON representation exported by `access get` and
// consumed by `access set --file`.
type AccessFile struct {
	OrgID           string              `json:"org_id"`
	AccountID       string              `json:"account_id"`
	ETag            string              `json:"etag"`
	CatalogRevision string              `json:"catalog_revision"`
	Bindings        []AccessFileBinding `json:"bindings"`

	// Manage and ProtectedBindings tell readers whether the account can be
	// edited and what access stays regardless; `access set` ignores both.
	Manage            *models.AccountAccessCapability `json:"manage,omitempty"`
	ProtectedBindings []*models.AccountAccessBinding  `json:"protected_bindings,omitempty"`
}

// AccessFileBinding represents one editable assignment in an AccessFile.
// Retained assignments carry BindingID; new assignments omit BindingID and set
// Scope plus either Role (standard key) or RoleID.
type AccessFileBinding struct {
	BindingID string                          `json:"binding_id,omitempty"`
	Role      string                          `json:"role,omitempty"`
	RoleID    string                          `json:"role_id,omitempty"`
	Scope     *models.PermissionsBindingScope `json:"scope,omitempty"`
}

var bindingIndexedAccessCodes = map[string]bool{
	"binding_not_found":             true,
	"retained_binding_changed":      true,
	"role_not_found":                true,
	"role_not_assignable":           true,
	"role_exceeds_caller_authority": true,
	"invalid_assignment":            true,
	"scope_not_found":               true,
}

func (s *Service) GetAccess(ctx context.Context, accountID string, asJSON bool) error {
	if err := s.requireOrg(); err != nil {
		return ui.PrintError(err)
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "account-id is required"})
	}
	snapshot, etag, err := s.api.GetAccountAccess(ctx, accountID)
	if err != nil {
		return ui.PrintError(formatAccessError(err, accountID, true))
	}
	if asJSON {
		ui.PrintJSON(toAccessFile(snapshot, etag))
		return nil
	}
	renderAccessSnapshot(snapshot)
	return nil
}

func (s *Service) SetAccessFromFile(ctx context.Context, accountID, filePath string, yes, asJSON bool) error {
	if err := s.requireOrg(); err != nil {
		return ui.PrintError(err)
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "account-id is required"})
	}
	filePath = strings.TrimSpace(filePath)
	if filePath == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "file is required"})
	}

	if !yes && (asJSON || agentmode.Enabled() || !s.cfg.Interactive) {
		return ui.PrintError(&ui.CLIUserError{Msg: "full access replacement requires --yes in non-interactive, JSON, or agent mode"})
	}

	file, err := readAccessFile(filePath, s.cfg.OrgID, accountID)
	if err != nil {
		return ui.PrintError(&ui.CLIUserError{Msg: err.Error()})
	}

	desired, err := s.buildDesiredAssignments(ctx, file.Bindings)
	if err != nil {
		return ui.PrintError(err)
	}

	if !yes {
		current, currentETag, err := s.api.GetAccountAccess(ctx, accountID)
		if err != nil {
			return ui.PrintError(formatAccessError(err, accountID, true))
		}
		if err := renderAccessDiff(current, file, desired, currentETag); err != nil {
			return ui.PrintError(err)
		}
		confirmed, err := bubbles.InlineConfirm("Apply these changes?", false, s.cfg.Interactive)
		if err != nil {
			return ui.PrintError(&ui.CLIUserError{Msg: err.Error()})
		}
		if !confirmed {
			return ui.PrintError(&ui.CLIUserError{Msg: "access update cancelled"})
		}
	}

	committed, newETag, err := s.api.SetAccountAccess(ctx, accountID, file.ETag, &models.AccountSetAccountAccessRequest{
		Bindings:        desired,
		CatalogRevision: file.CatalogRevision,
	})
	if err != nil {
		return ui.PrintError(formatAccessError(err, accountID, true))
	}

	if asJSON {
		ui.PrintJSON(toAccessFile(committed, newETag))
		return nil
	}
	renderAccessSnapshot(committed)
	return nil
}

func (s *Service) mutateAccess(
	ctx context.Context,
	accountID string,
	transform func(snapshot *models.AccountAccountAccess) ([]*models.AccountAccessAssignment, error),
) (*models.AccountAccountAccess, error) {
	before, etag, err := s.api.GetAccountAccess(ctx, accountID)
	if err != nil {
		return nil, formatAccessError(err, accountID, false)
	}
	if strings.TrimSpace(etag) == "" {
		return nil, fmt.Errorf("account access snapshot did not include an ETag")
	}
	desired, err := transform(before)
	if err != nil {
		return nil, err
	}
	if desired == nil {
		desired = []*models.AccountAccessAssignment{}
	}
	committed, _, err := s.api.SetAccountAccess(ctx, accountID, etag, &models.AccountSetAccountAccessRequest{
		Bindings:        desired,
		CatalogRevision: before.CatalogRevision,
	})
	if err != nil {
		return nil, formatAccessError(err, accountID, false)
	}
	return committed, nil
}

func toAccessFile(snapshot *models.AccountAccountAccess, etag string) AccessFile {
	out := AccessFile{
		Bindings: make([]AccessFileBinding, 0),
		ETag:     etag,
	}
	if snapshot == nil {
		return out
	}
	out.OrgID = snapshot.OrgID
	out.AccountID = snapshot.AccountID
	out.CatalogRevision = snapshot.CatalogRevision
	out.Manage = snapshot.Manage
	out.ProtectedBindings = snapshot.ProtectedBindings
	out.Bindings = make([]AccessFileBinding, 0, len(snapshot.Bindings))
	for _, b := range snapshot.Bindings {
		if b == nil {
			continue
		}
		out.Bindings = append(out.Bindings, AccessFileBinding{
			BindingID: b.ID,
			RoleID:    b.RoleID,
			Scope: &models.PermissionsBindingScope{
				Kind: b.ScopeKind,
				ID:   b.ScopeID,
			},
		})
	}
	return out
}

func readAccessFile(path, expectedOrgID, expectedAccountID string) (*AccessFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read access file: %w", err)
	}
	defer f.Close()

	decoder := json.NewDecoder(f)
	decoder.DisallowUnknownFields()

	var file AccessFile
	if err := decoder.Decode(&file); err != nil {
		return nil, fmt.Errorf("access file must be a JSON object with org_id, account_id, etag, catalog_revision, and bindings: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("access file must contain exactly one JSON object")
	}

	file.OrgID = strings.TrimSpace(file.OrgID)
	if file.OrgID == "" {
		return nil, fmt.Errorf("access file is missing org_id")
	}
	if file.OrgID != expectedOrgID {
		return nil, fmt.Errorf("access file targets org %q, but current org is %q", file.OrgID, expectedOrgID)
	}

	file.AccountID = strings.TrimSpace(file.AccountID)
	if file.AccountID == "" {
		return nil, fmt.Errorf("access file is missing account_id")
	}
	if file.AccountID != expectedAccountID {
		return nil, fmt.Errorf("access file targets account %q, but --account-id is %q", file.AccountID, expectedAccountID)
	}

	file.ETag = strings.TrimSpace(file.ETag)
	if file.ETag == "" {
		return nil, fmt.Errorf("access file is missing etag; export current access with `nuon access get --account-id %s --output json`", expectedAccountID)
	}
	if file.ETag == "*" {
		return nil, fmt.Errorf("access file etag cannot be a wildcard (*); export current access with `nuon access get --account-id %s --output json`", expectedAccountID)
	}

	file.CatalogRevision = strings.TrimSpace(file.CatalogRevision)
	if file.CatalogRevision == "" {
		return nil, fmt.Errorf("access file is missing catalog_revision; export current access with `nuon access get --account-id %s --output json`", expectedAccountID)
	}

	if file.Bindings == nil {
		return nil, fmt.Errorf("access file must include a bindings array (use [] for an empty editable set)")
	}

	for i, b := range file.Bindings {
		if strings.TrimSpace(b.Role) != "" && strings.TrimSpace(b.RoleID) != "" {
			return nil, fmt.Errorf("binding[%d]: specify either role or role_id, not both", i)
		}
		if strings.TrimSpace(b.BindingID) == "" {
			if strings.TrimSpace(b.Role) == "" && strings.TrimSpace(b.RoleID) == "" {
				return nil, fmt.Errorf("binding[%d]: new assignment requires role or role_id", i)
			}
			if b.Scope == nil || strings.TrimSpace(string(b.Scope.Kind)) == "" || strings.TrimSpace(b.Scope.ID) == "" {
				return nil, fmt.Errorf("binding[%d]: new assignment requires scope.kind and scope.id", i)
			}
		}
	}

	return &file, nil
}

func (s *Service) buildDesiredAssignments(ctx context.Context, entries []AccessFileBinding) ([]*models.AccountAccessAssignment, error) {
	desired := make([]*models.AccountAccessAssignment, 0, len(entries))
	var catalog *standardRoleCatalog

	for i, entry := range entries {
		roleID := strings.TrimSpace(entry.RoleID)
		if key := strings.TrimSpace(entry.Role); key != "" {
			if catalog == nil {
				var err error
				catalog, err = loadStandardRoleCatalog(ctx, s.api)
				if err != nil {
					return nil, err
				}
			}
			resolved, err := catalog.resolveKey(key)
			if err != nil {
				var userErr *ui.CLIUserError
				if errors.As(err, &userErr) {
					return nil, &ui.CLIUserError{Msg: fmt.Sprintf("binding[%d]: %s", i, userErr.Msg)}
				}
				return nil, err
			}
			roleID = resolved
		}
		var scope *models.PermissionsBindingScope
		if entry.Scope != nil {
			scope = &models.PermissionsBindingScope{
				Kind: models.PermissionsResourceKind(strings.TrimSpace(string(entry.Scope.Kind))),
				ID:   strings.TrimSpace(entry.Scope.ID),
			}
		}
		desired = append(desired, &models.AccountAccessAssignment{
			BindingID: strings.TrimSpace(entry.BindingID),
			RoleID:    roleID,
			Scope:     scope,
		})
	}
	return desired, nil
}

func renderAccessSnapshot(snapshot *models.AccountAccountAccess) {
	out := os.Stdout
	if snapshot == nil {
		return
	}
	fmt.Fprintf(out, "Account:       %s\n", snapshot.AccountID)
	fmt.Fprintf(out, "Organization:  %s\n", snapshot.OrgID)
	if snapshot.Manage != nil {
		canEdit := "yes"
		if !snapshot.Manage.Allowed {
			canEdit = "no"
			if snapshot.Manage.Reason != "" {
				canEdit = fmt.Sprintf("no (%s)", snapshot.Manage.Reason)
			}
		}
		fmt.Fprintf(out, "Can edit:      %s\n", canEdit)
	}

	fmt.Fprintln(out)
	if len(snapshot.Bindings) == 0 {
		fmt.Fprintln(out, "Editable bindings: none")
	} else {
		fmt.Fprintln(out, "Editable bindings:")
		rows := [][]string{{"ROLE", "SCOPE", "RESOURCE ID", "RESOURCE", "STATUS", "BINDING ID"}}
		for _, b := range snapshot.Bindings {
			if b == nil {
				continue
			}
			rows = append(rows, []string{
				accessBindingRoleLabel(b),
				string(b.ScopeKind),
				b.ScopeID,
				accessBindingResourceName(b),
				b.Status,
				b.ID,
			})
		}
		ui.NewListView().Render(rows)
	}

	if len(snapshot.ProtectedBindings) > 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, "Protected bindings:")
		rows := [][]string{{"ROLE", "SCOPE", "RESOURCE ID", "RESOURCE", "SOURCE", "STATUS", "BINDING ID"}}
		for _, b := range snapshot.ProtectedBindings {
			if b == nil {
				continue
			}
			rows = append(rows, []string{
				accessBindingRoleLabel(b),
				string(b.ScopeKind),
				b.ScopeID,
				accessBindingResourceName(b),
				string(b.Source),
				b.Status,
				b.ID,
			})
		}
		ui.NewListView().Render(rows)
	}
}

type bindingTuple struct {
	roleID    string
	scopeKind models.PermissionsResourceKind
	scopeID   string
}

// renderAccessDiff prints the preview and returns an error when the server is
// certain to reject the file, so the caller stops before asking to apply it.
func renderAccessDiff(current *models.AccountAccountAccess, file *AccessFile, desired []*models.AccountAccessAssignment, currentETag string) error {
	if current != nil && current.Manage != nil && !current.Manage.Allowed {
		return &ui.CLIUserError{Msg: fmt.Sprintf("access cannot be edited: %s", current.Manage.Reason)}
	}
	out := os.Stdout
	fmt.Fprintf(out, "Access changes for %s\n\n", file.AccountID)

	currentByID := map[string]*models.AccountAccessBinding{}
	currentByTuple := map[bindingTuple]*models.AccountAccessBinding{}
	if current != nil {
		for _, b := range current.Bindings {
			if b == nil {
				continue
			}
			currentByID[b.ID] = b
			if b.Status == "valid" {
				currentByTuple[bindingTuple{roleID: b.RoleID, scopeKind: b.ScopeKind, scopeID: b.ScopeID}] = b
			}
		}
	}

	retained := map[string]bool{}
	flaggedRetained := map[string]bool{}
	var warnings []string
	for i, d := range desired {
		if d == nil || d.BindingID == "" {
			continue
		}
		existing, ok := currentByID[d.BindingID]
		if !ok {
			if isProtectedBinding(current, d.BindingID) {
				warnings = append(warnings, fmt.Sprintf("  ! binding[%d]: %s is a protected binding and cannot be submitted in editable bindings", i, d.BindingID))
			} else {
				warnings = append(warnings, fmt.Sprintf("  ! binding[%d]: %s is not an editable binding of this account; reload with `nuon access get --account-id %s`", i, d.BindingID, file.AccountID))
			}
			continue
		}
		roleChanged := d.RoleID != "" && d.RoleID != existing.RoleID
		scopeChanged := d.Scope != nil && (d.Scope.Kind != "" || d.Scope.ID != "") &&
			(d.Scope.Kind != existing.ScopeKind || d.Scope.ID != existing.ScopeID)
		if roleChanged || scopeChanged {
			flaggedRetained[existing.ID] = true
			warnings = append(warnings, fmt.Sprintf("  ! binding[%d]: %s was modified; retained bindings must stay unchanged (remove binding_id to submit a replacement)", i, d.BindingID))
			continue
		}
		retained[existing.ID] = true
	}

	seenNew := map[bindingTuple]bool{}
	var added, removed, unchanged int
	for i, d := range desired {
		if d == nil || d.BindingID != "" {
			continue
		}
		if d.Scope != nil {
			tuple := bindingTuple{roleID: d.RoleID, scopeKind: d.Scope.Kind, scopeID: d.Scope.ID}
			if existing, ok := currentByTuple[tuple]; ok {
				retained[existing.ID] = true
				continue
			}
			if seenNew[tuple] {
				continue
			}
			seenNew[tuple] = true
		}
		label := d.RoleID
		if i < len(file.Bindings) && strings.TrimSpace(file.Bindings[i].Role) != "" {
			label = strings.TrimSpace(file.Bindings[i].Role)
		}
		scope := ""
		if d.Scope != nil {
			scope = formatAccessDiffScope(d.Scope.Kind, d.Scope.ID, "")
		}
		fmt.Fprintf(out, "  + %-20s %s\n", label, scope)
		added++
	}

	hasRetainedValid := false
	if current != nil {
		for _, b := range current.Bindings {
			if b == nil || flaggedRetained[b.ID] {
				continue
			}
			scope := formatAccessDiffScope(b.ScopeKind, b.ScopeID, b.ScopeLabel)
			if retained[b.ID] {
				fmt.Fprintf(out, "    %-20s %-30s unchanged (%s)\n", accessBindingRoleLabel(b), scope, b.ID)
				unchanged++
				if b.Status == "valid" {
					hasRetainedValid = true
				}
			} else {
				fmt.Fprintf(out, "  - %-20s %-30s (%s)\n", accessBindingRoleLabel(b), scope, b.ID)
				removed++
			}
		}
	}

	for _, line := range warnings {
		fmt.Fprintln(out, line)
	}

	fmt.Fprintf(out, "\n%d added, %d removed, %d unchanged.\n", added, removed, unchanged)
	if removed > 0 && added == 0 {
		hasValidProtected := current != nil && slices.ContainsFunc(current.ProtectedBindings, func(b *models.AccountAccessBinding) bool {
			return b != nil && b.Status == "valid"
		})
		if !hasRetainedValid && !hasValidProtected {
			fmt.Fprintln(out, "Warning: no valid editable or protected bindings will remain; the server may reject removing an account's final effective access. Clearing bindings does not remove the member, delete the service account, or revoke API tokens.")
		} else if len(desired) == 0 {
			fmt.Fprintln(out, "Note: clearing editable bindings does not remove the member or delete the service account; protected access and API tokens remain until changed separately.")
		}
	}
	fmt.Fprintln(out)

	reload := fmt.Sprintf("export it again with `nuon access get --account-id %s --output json`", file.AccountID)
	switch {
	case currentETag != "" && currentETag != file.ETag:
		return &ui.CLIUserError{Msg: "account access changed since this file was exported; " + reload + " and reapply your edits"}
	case current != nil && current.CatalogRevision != "" && current.CatalogRevision != file.CatalogRevision:
		return &ui.CLIUserError{Msg: "role definitions changed since this file was exported; review `nuon roles list`, then " + reload}
	case len(warnings) == 1:
		return &ui.CLIUserError{Msg: "fix the problem marked ! above before applying"}
	case len(warnings) > 1:
		return &ui.CLIUserError{Msg: fmt.Sprintf("fix the %d problems marked ! above before applying", len(warnings))}
	}
	return nil
}

func accessBindingRoleLabel(b *models.AccountAccessBinding) string {
	if b.Role != nil {
		if b.Role.Title != "" {
			return b.Role.Title
		}
		if b.Role.SystemKey != "" {
			return string(b.Role.SystemKey)
		}
	}
	return b.RoleID
}

func accessBindingResourceName(b *models.AccountAccessBinding) string {
	if b.ScopeID == "*" {
		return FormatScope(b.ScopeKind, b.ScopeID)
	}
	if b.ScopeLabel != "" && b.ScopeLabel != b.ScopeID {
		return b.ScopeLabel
	}
	return "-"
}

func formatAccessDiffScope(kind models.PermissionsResourceKind, id, label string) string {
	if id == "*" {
		return fmt.Sprintf("%s/* (%s)", kind, FormatScope(kind, id))
	}
	base := fmt.Sprintf("%s/%s", kind, id)
	if label != "" && label != id {
		return fmt.Sprintf("%s (%s)", base, label)
	}
	return base
}

// formatAccessError adds the server's binding index only when withIndex is
// set: grant, replace, and revoke build the binding list themselves, so an
// index into it would not match anything the user typed.
func formatAccessError(err error, accountID string, withIndex bool) error {
	var accessErr interface {
		IsCode(int) bool
		GetPayload() *models.ServiceAccessErrorResponse
	}
	if !errors.As(err, &accessErr) {
		return err
	}
	payload := accessErr.GetPayload()
	if payload == nil {
		return err
	}

	msg := strings.TrimSpace(payload.Description)
	if msg == "" {
		msg = strings.TrimSpace(payload.Error)
	}
	if msg == "" {
		msg = err.Error()
	}

	if withIndex && (payload.BindingIndex > 0 || bindingIndexedAccessCodes[payload.Code]) {
		msg = fmt.Sprintf("binding[%d]: %s", payload.BindingIndex, msg)
	}
	if perm := string(payload.RequiredPermission); perm != "" && !strings.Contains(msg, perm) {
		msg = fmt.Sprintf("%s (required permission: %s)", msg, perm)
	}

	switch {
	case accessErr.IsCode(http.StatusPreconditionFailed) || payload.Code == "access_changed":
		msg = fmt.Sprintf("%s. Run `nuon access get --account-id %s` to reload and review the latest access before saving again", strings.TrimSuffix(msg, "."), accountID)
	case accessErr.IsCode(http.StatusConflict) || payload.Code == "role_catalog_changed":
		msg = fmt.Sprintf("%s. Run `nuon roles list` and `nuon access get --account-id %s` to review the updated roles before saving again", strings.TrimSuffix(msg, "."), accountID)
	}

	code := "api_error"
	switch {
	case accessErr.IsCode(http.StatusForbidden):
		code = "forbidden"
	case accessErr.IsCode(http.StatusNotFound):
		code = "not_found"
	case accessErr.IsCode(http.StatusBadRequest):
		code = "invalid_request"
	case accessErr.IsCode(http.StatusConflict), accessErr.IsCode(http.StatusPreconditionFailed):
		code = "conflict"
	}

	return &ui.ErrExitCode{
		Err:  errors.New(msg),
		Code: code,
		Exit: 1,
	}
}

func findCommittedBinding(committed *models.AccountAccountAccess, roleID string, scope *models.PermissionsBindingScope) *models.AccountAccessBinding {
	if committed == nil || scope == nil {
		return nil
	}
	for _, b := range committed.Bindings {
		if b != nil && b.RoleID == roleID && b.ScopeKind == scope.Kind && b.ScopeID == scope.ID {
			return b
		}
	}
	return nil
}

func isProtectedBinding(snapshot *models.AccountAccountAccess, bindingID string) bool {
	if snapshot == nil {
		return false
	}
	return slices.ContainsFunc(snapshot.ProtectedBindings, func(b *models.AccountAccessBinding) bool {
		return b != nil && b.ID == bindingID
	})
}
