package roles

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

// ScopeInput captures the CLI flags that specify where a role binding applies.
// The *Set fields distinguish an explicitly empty flag (such as --app-id="")
// from an omitted flag.
type ScopeInput struct {
	Org          bool
	AppID        string
	AppIDSet     bool
	InstallID    string
	InstallIDSet bool
	AllApps      bool
	AllInstalls  bool
	ScopeKind    string
	ScopeKindSet bool
	ScopeID      string
	ScopeIDSet   bool
}

// Any reports whether any scope flag was provided, including explicitly empty values.
func (s ScopeInput) Any() bool {
	return s.Org ||
		s.AppIDSet || s.AppID != "" ||
		s.InstallIDSet || s.InstallID != "" ||
		s.AllApps || s.AllInstalls ||
		s.ScopeKindSet || s.ScopeKind != "" ||
		s.ScopeIDSet || s.ScopeID != ""
}

// Resolve converts the provided scope flags into a binding scope. It returns
// (nil, nil) when no scope flag was set so callers can decide whether a scope
// is mandatory or falls back to a legacy preset.
func (s ScopeInput) Resolve(orgID string) (*models.PermissionsBindingScope, error) {
	if !s.Any() {
		return nil, nil
	}

	hasApp := s.AppIDSet || s.AppID != ""
	appID := strings.TrimSpace(s.AppID)
	if hasApp && appID == "" {
		return nil, &ui.CLIUserError{Msg: "--app-id cannot be empty"}
	}

	hasInstall := s.InstallIDSet || s.InstallID != ""
	installID := strings.TrimSpace(s.InstallID)
	if hasInstall && installID == "" {
		return nil, &ui.CLIUserError{Msg: "--install-id cannot be empty"}
	}

	hasScopeKind := s.ScopeKindSet || s.ScopeKind != ""
	hasScopeID := s.ScopeIDSet || s.ScopeID != ""
	scopeKind := strings.TrimSpace(s.ScopeKind)
	scopeID := strings.TrimSpace(s.ScopeID)
	hasExplicit := hasScopeKind || hasScopeID
	if hasScopeKind && scopeKind == "" {
		return nil, &ui.CLIUserError{Msg: "--scope-kind cannot be empty"}
	}
	if hasScopeID && scopeID == "" {
		return nil, &ui.CLIUserError{Msg: "--scope-id cannot be empty"}
	}

	selected := 0
	for _, set := range []bool{s.Org, hasApp, hasInstall, s.AllApps, s.AllInstalls, hasExplicit} {
		if set {
			selected++
		}
	}
	if selected > 1 {
		return nil, &ui.CLIUserError{Msg: "specify only one scope: --org, --app-id, --install-id, --all-apps, --all-installs, or --scope-kind/--scope-id"}
	}

	switch {
	case s.Org:
		if strings.TrimSpace(orgID) == "" {
			return nil, &ui.CLIUserError{Msg: "current org is not set, use orgs select to set one"}
		}
		return &models.PermissionsBindingScope{Kind: models.PermissionsResourceKindOrg, ID: orgID}, nil
	case hasApp:
		if appID == "*" {
			return nil, &ui.CLIUserError{Msg: "--app-id takes a specific app ID; use --all-apps for all current and future apps"}
		}
		return &models.PermissionsBindingScope{Kind: models.PermissionsResourceKindApp, ID: appID}, nil
	case hasInstall:
		if installID == "*" {
			return nil, &ui.CLIUserError{Msg: "--install-id takes a specific install ID; use --all-installs for all current and future installs"}
		}
		return &models.PermissionsBindingScope{Kind: models.PermissionsResourceKindInstall, ID: installID}, nil
	case s.AllApps:
		return &models.PermissionsBindingScope{Kind: models.PermissionsResourceKindApp, ID: "*"}, nil
	case s.AllInstalls:
		return &models.PermissionsBindingScope{Kind: models.PermissionsResourceKindInstall, ID: "*"}, nil
	default:
		if scopeKind == string(models.PermissionsResourceKindOrg) && !hasScopeID {
			scopeID = strings.TrimSpace(orgID)
		}
		if scopeKind == "" || scopeID == "" {
			return nil, &ui.CLIUserError{Msg: "--scope-kind and --scope-id are both required"}
		}
		return &models.PermissionsBindingScope{Kind: models.PermissionsResourceKind(scopeKind), ID: scopeID}, nil
	}
}

func ScopeRequiredError() error {
	return &ui.CLIUserError{Msg: "scope is required: pass --org, --app-id, --install-id, --all-apps, --all-installs, or --scope-kind and --scope-id"}
}

// FormatScope renders a binding scope compactly for CLI tables and summaries.
func FormatScope(kind models.PermissionsResourceKind, id string) string {
	switch {
	case kind == "org":
		return "org"
	case kind == "app" && id == "*":
		return "all apps"
	case kind == "install" && id == "*":
		return "all installs"
	case id == "*" && kind != "":
		return fmt.Sprintf("all %s", kind)
	case id == "":
		return string(kind)
	case kind == "":
		return id
	default:
		return fmt.Sprintf("%s/%s", kind, id)
	}
}

// standardRoleCatalog caches assignable standard role keys from a single
// ListRoleDefinitionViews response so callers can resolve one or many keys
// using the same rules without repeated API lookups.
type standardRoleCatalog struct {
	byKey map[string]string
	keys  []string
}

func loadStandardRoleCatalog(ctx context.Context, api nuon.Client) (*standardRoleCatalog, error) {
	views, err := api.ListRoleDefinitionViews(ctx)
	if err != nil {
		return nil, err
	}
	sorted := slices.Clone(views)
	SortRoleViews(sorted)

	cat := &standardRoleCatalog{
		byKey: make(map[string]string, len(sorted)),
		keys:  make([]string, 0, len(sorted)),
	}
	for _, view := range sorted {
		if view == nil || view.SystemKey == "" || view.WorkloadOnly {
			continue
		}
		key := string(view.SystemKey)
		cat.byKey[key] = view.ID
		cat.keys = append(cat.keys, key)
	}
	return cat, nil
}

func (c *standardRoleCatalog) resolveKey(roleKey string) (string, error) {
	if id, ok := c.byKey[roleKey]; ok {
		return id, nil
	}
	if len(c.keys) == 0 {
		return "", &ui.CLIUserError{Msg: fmt.Sprintf("unknown role %q; run `nuon roles list` to see available roles", roleKey)}
	}
	return "", &ui.CLIUserError{Msg: fmt.Sprintf("unknown role %q; use one of %s (run `nuon roles list` for details)", roleKey, strings.Join(c.keys, ", "))}
}

// IsLegacyOrgPreset reports whether role is one of the org-wide presets that
// older scripts pass without a scope flag.
func IsLegacyOrgPreset(role string) bool {
	switch models.AppRoleType(strings.TrimSpace(role)) {
	case models.AppRoleTypeOrgAdmin, models.AppRoleTypeOrgReadOnly:
		return true
	}
	return false
}

// RoleNeedsScopeError is returned when a standard role key such as org_reader
// is passed without a scope flag.
func RoleNeedsScopeError(role string) error {
	return &ui.CLIUserError{Msg: fmt.Sprintf("%s needs a scope: add --org, --app-id, --install-id, --all-apps, or --all-installs (see `nuon roles get %s`)", strings.TrimSpace(role), strings.TrimSpace(role))}
}

// ResolveRoleID resolves either a standard role key (--role) or a role
// definition ID (--role-id) into a role definition ID.
func ResolveRoleID(ctx context.Context, api nuon.Client, roleKey, roleID string) (string, error) {
	roleKey = strings.TrimSpace(roleKey)
	roleID = strings.TrimSpace(roleID)
	if roleKey != "" && roleID != "" {
		return "", &ui.CLIUserError{Msg: "specify either --role or --role-id, not both"}
	}
	if roleID != "" {
		return roleID, nil
	}
	if roleKey == "" {
		return "", &ui.CLIUserError{Msg: "role is required: pass --role or --role-id"}
	}

	cat, err := loadStandardRoleCatalog(ctx, api)
	if err != nil {
		return "", err
	}
	return cat.resolveKey(roleKey)
}

// ResolveBindingAssignment validates and resolves a role and required scope
// into a single binding assignment.
func ResolveBindingAssignment(ctx context.Context, api nuon.Client, orgID, roleKey, roleID string, scopeInput ScopeInput) (*models.AccountBindingAssignment, error) {
	scope, err := scopeInput.Resolve(orgID)
	if err != nil {
		return nil, err
	}
	if scope == nil {
		return nil, ScopeRequiredError()
	}
	resolvedRoleID, err := ResolveRoleID(ctx, api, roleKey, roleID)
	if err != nil {
		return nil, err
	}
	assignment := &models.AccountBindingAssignment{
		RoleID: resolvedRoleID,
		Scope:  scope,
	}
	if err := ValidateBindingAssignment(assignment); err != nil {
		return nil, &ui.CLIUserError{Msg: err.Error()}
	}
	return assignment, nil
}
