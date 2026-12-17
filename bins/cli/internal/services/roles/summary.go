package roles

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/go-openapi/runtime"

	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/bins/cli/internal/ui/bubbles"
	"github.com/nuonco/nuon/sdks/nuon-go"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

// BindingDisplay is a normalized view of an account or invite role binding used
// to render both compact list summaries and full binding tables.
type BindingDisplay struct {
	BindingID string
	Role      string
	ScopeKind models.PermissionsResourceKind
	ScopeID   string
}

// FormatResourceID renders the resource identifier for a multi-column binding
// table, making wildcard scopes conspicuous.
func FormatResourceID(kind models.PermissionsResourceKind, id string) string {
	if id == "*" {
		return fmt.Sprintf("* (%s)", FormatScope(kind, id))
	}
	return id
}

// RoleLabel returns the standard key or title for a role definition, falling
// back to roleID when the definition is absent.
func RoleLabel(def *models.AppRoleDefinition, roleID string) string {
	if def != nil {
		if def.SystemKey != "" {
			return string(def.SystemKey)
		}
		if def.Title != "" {
			return def.Title
		}
	}
	return roleID
}

// RoleBindingsToDisplay normalizes account role bindings for rendering.
func RoleBindingsToDisplay(bindings []*models.AppRoleBinding) []BindingDisplay {
	entries := make([]BindingDisplay, 0, len(bindings))
	for _, b := range bindings {
		if b == nil {
			continue
		}
		entries = append(entries, BindingDisplay{
			BindingID: b.ID,
			Role:      RoleLabel(b.Role, b.RoleID),
			ScopeKind: b.ScopeKind,
			ScopeID:   b.ScopeID,
		})
	}
	return entries
}

// InviteBindingsToDisplay normalizes invite bindings using roleLabels when
// available, falling back to role IDs.
func InviteBindingsToDisplay(bindings []*models.AppOrgInviteBinding, roleLabels map[string]string) []BindingDisplay {
	entries := make([]BindingDisplay, 0, len(bindings))
	for _, b := range bindings {
		if b == nil {
			continue
		}
		label := b.RoleID
		if mapped := roleLabels[b.RoleID]; mapped != "" {
			label = mapped
		}
		var kind models.PermissionsResourceKind
		var id string
		if b.Scope != nil {
			kind = b.Scope.Kind
			id = b.Scope.ID
		}
		entries = append(entries, BindingDisplay{
			Role:      label,
			ScopeKind: kind,
			ScopeID:   id,
		})
	}
	return entries
}

// FormatRoleBindings summarizes an account's role bindings for a single table
// cell without issuing extra API calls. When bindings is empty it falls back to
// deduplicated legacy Roles.
func FormatRoleBindings(bindings []*models.AppRoleBinding, fallbackRoles []*models.AppRole) string {
	entries := RoleBindingsToDisplay(bindings)
	if len(entries) > 0 {
		return FormatBindingSummary(entries, nil)
	}
	fallback := make([]string, 0, len(fallbackRoles))
	for _, r := range fallbackRoles {
		if r != nil && r.RoleType != "" {
			fallback = append(fallback, string(r.RoleType))
		}
	}
	return FormatBindingSummary(nil, fallback)
}

// FormatInviteBindings summarizes an invite's scoped bindings for a single
// table cell using roleLabels when available, falling back to role IDs or
// legacy RoleType.
func FormatInviteBindings(bindings []*models.AppOrgInviteBinding, fallbackRoleType models.AppRoleType, roleLabels map[string]string) string {
	entries := InviteBindingsToDisplay(bindings, roleLabels)
	if len(entries) > 0 {
		return FormatBindingSummary(entries, nil)
	}
	if fallbackRoleType == "" {
		return ""
	}
	return FormatBindingSummary(nil, []string{string(fallbackRoleType)})
}

// FormatBindingSummary produces a compact cell summary that stays within the
// table column cap while preserving broad (org and wildcard) scopes.
func FormatBindingSummary(entries []BindingDisplay, fallbackRoles []string) string {
	if len(entries) == 0 {
		seen := make(map[string]bool, len(fallbackRoles))
		out := make([]string, 0, len(fallbackRoles))
		for _, r := range fallbackRoles {
			if r != "" && !seen[r] {
				seen[r] = true
				out = append(out, r)
			}
		}
		return strings.Join(out, ", ")
	}

	if len(entries) == 1 {
		return formatSingleBindingSummary(entries[0])
	}

	return formatMultiBindingSummary(entries)
}

func formatSingleBindingSummary(e BindingDisplay) string {
	scope := FormatScope(e.ScopeKind, e.ScopeID)
	full := formatRoleScope(e.Role, scope)
	if utf8.RuneCountInString(full) <= bubbles.MaxTableColumnWidth {
		return full
	}
	if isBroadScope(e.ScopeKind, e.ScopeID) {
		return fmt.Sprintf("1 binding · %s", scope)
	}
	if e.ScopeKind != "" {
		compact := fmt.Sprintf("%s (1 %s)", e.Role, e.ScopeKind)
		if utf8.RuneCountInString(compact) <= bubbles.MaxTableColumnWidth {
			return compact
		}
		return fmt.Sprintf("1 binding · 1 %s", e.ScopeKind)
	}
	return "1 binding · specific resource"
}

func formatMultiBindingSummary(entries []BindingDisplay) string {
	var hasOrg, hasAllApps, hasAllInstalls bool
	var otherBroad []string
	otherBroadSeen := map[string]bool{}
	broadBindings := 0
	specificKinds := map[models.PermissionsResourceKind]bool{}

	for _, e := range entries {
		switch {
		case e.ScopeKind == "org":
			hasOrg = true
			broadBindings++
		case e.ScopeKind == "app" && e.ScopeID == "*":
			hasAllApps = true
			broadBindings++
		case e.ScopeKind == "install" && e.ScopeID == "*":
			hasAllInstalls = true
			broadBindings++
		case e.ScopeID == "*":
			label := FormatScope(e.ScopeKind, e.ScopeID)
			if !otherBroadSeen[label] {
				otherBroadSeen[label] = true
				otherBroad = append(otherBroad, label)
			}
			broadBindings++
		default:
			specificKinds[e.ScopeKind] = true
		}
	}

	broad := make([]string, 0, 3+len(otherBroad))
	if hasOrg {
		broad = append(broad, "org")
	}
	if hasAllApps {
		broad = append(broad, "all apps")
	}
	if hasAllInstalls {
		broad = append(broad, "all installs")
	}
	broad = append(broad, otherBroad...)

	n := len(entries)
	scopedCount := n - broadBindings

	if len(broad) == 0 {
		if len(specificKinds) == 1 {
			if specificKinds["app"] {
				return fmt.Sprintf("%d bindings · specific apps", n)
			}
			if specificKinds["install"] {
				return fmt.Sprintf("%d bindings · specific installs", n)
			}
		}
		return fmt.Sprintf("%d bindings · specific resources", n)
	}

	broadText := strings.Join(broad, ", ")
	if scopedCount == 0 {
		candidate := fmt.Sprintf("%d bindings · %s", n, broadText)
		if utf8.RuneCountInString(candidate) <= bubbles.MaxTableColumnWidth {
			return candidate
		}
		return fmt.Sprintf("%d bindings · %s, +%d broad", n, broad[0], len(broad)-1)
	}

	candidate := fmt.Sprintf("%d bindings · %s + %d scoped", n, broadText, scopedCount)
	if utf8.RuneCountInString(candidate) <= bubbles.MaxTableColumnWidth {
		return candidate
	}
	if len(broad) > 1 {
		candidate = fmt.Sprintf("%d bindings · %s, +%d broad, %d scoped", n, broad[0], len(broad)-1, scopedCount)
		if utf8.RuneCountInString(candidate) <= bubbles.MaxTableColumnWidth {
			return candidate
		}
	}
	return fmt.Sprintf("%d bindings · %s +%d more", n, broad[0], n-1)
}

func isBroadScope(kind models.PermissionsResourceKind, id string) bool {
	return kind == "org" || id == "*"
}

// RenderBindingTable renders role bindings with separate columns so IDs, roles,
// and scopes remain untruncated after mutations.
func RenderBindingTable(entries []BindingDisplay, includeBindingID bool) {
	if len(entries) == 0 {
		return
	}
	fmt.Fprintln(os.Stdout)
	fmt.Fprintln(os.Stdout, "Role bindings:")
	var rows [][]string
	if includeBindingID {
		rows = make([][]string, 0, len(entries)+1)
		rows = append(rows, []string{"BINDING ID", "ROLE", "SCOPE", "RESOURCE ID"})
		for _, e := range entries {
			rows = append(rows, []string{
				e.BindingID,
				e.Role,
				string(e.ScopeKind),
				FormatResourceID(e.ScopeKind, e.ScopeID),
			})
		}
	} else {
		rows = make([][]string, 0, len(entries)+1)
		rows = append(rows, []string{"ROLE", "SCOPE", "RESOURCE ID"})
		for _, e := range entries {
			rows = append(rows, []string{
				e.Role,
				string(e.ScopeKind),
				FormatResourceID(e.ScopeKind, e.ScopeID),
			})
		}
	}
	ui.NewListView().Render(rows)
}

// LoadRoleLabelMap fetches the org's role definitions once to map role IDs to
// human-readable keys or titles. Context cancellation and deadline errors are
// propagated; forbidden and not-found responses degrade silently to role IDs;
// other errors warn on stderr and degrade to role IDs.
func LoadRoleLabelMap(ctx context.Context, api nuon.Client) (map[string]string, error) {
	views, err := api.ListRoleDefinitionViews(ctx)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return nil, err
		}
		if !isRoleCatalogUnavailable(err) {
			fmt.Fprintln(os.Stderr, "Warning: could not load role definitions; showing role IDs instead.")
		}
		return nil, nil
	}
	labels := make(map[string]string, len(views))
	for _, v := range views {
		if v == nil || v.ID == "" {
			continue
		}
		if v.SystemKey != "" {
			labels[v.ID] = string(v.SystemKey)
		} else if v.Title != "" {
			labels[v.ID] = v.Title
		}
	}
	return labels, nil
}

func isRoleCatalogUnavailable(err error) bool {
	if nuon.IsForbidden(err) || nuon.IsNotFound(err) {
		return true
	}
	var statusErr interface{ IsCode(int) bool }
	if errors.As(err, &statusErr) && (statusErr.IsCode(http.StatusForbidden) || statusErr.IsCode(http.StatusNotFound)) {
		return true
	}
	var apiErr *runtime.APIError
	return errors.As(err, &apiErr) && (apiErr.Code == http.StatusForbidden || apiErr.Code == http.StatusNotFound)
}

func formatRoleScope(label, scope string) string {
	if scope != "" {
		return fmt.Sprintf("%s (%s)", label, scope)
	}
	return label
}
