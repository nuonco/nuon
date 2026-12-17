package roles

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

var (
	roleGridRows = map[string]int{"org": 1, "app": 2, "install": 3}
	roleGridCols = map[string]int{"admin": 1, "editor": 2, "reader": 3}
)

// RoleSupportedScopes returns the scopes reported by the role's assignment
// metadata, falling back to the top-level scopes field when metadata is absent.
func RoleSupportedScopes(view *models.AuthzRoleDefinitionView) []string {
	if view == nil {
		return nil
	}
	raw := view.Scopes
	if view.Assignment != nil && len(view.Assignment.SupportedScopes) > 0 {
		raw = view.Assignment.SupportedScopes
	}
	scopes := make([]string, len(raw))
	for i, scope := range raw {
		scopes[i] = string(scope)
	}
	return scopes
}

// SortRoleViews orders role definitions by workload status, server presentation
// grid (org -> app -> install, admin -> editor -> reader), then key/title/ID.
func SortRoleViews(views []*models.AuthzRoleDefinitionView) {
	rank := func(v *models.AuthzRoleDefinitionView) (int, int, int) {
		if v == nil {
			return 2, 99, 99
		}
		wl := 0
		if v.WorkloadOnly {
			wl = 1
		}
		if v.Assignment == nil || v.Assignment.Presentation == nil || v.Assignment.Presentation.Grid == nil {
			return wl, 99, 99
		}
		g := v.Assignment.Presentation.Grid
		row, col := roleGridRows[g.Row], roleGridCols[g.Column]
		if row == 0 {
			row = 50
		}
		if col == 0 {
			col = 50
		}
		return wl, row, col
	}

	slices.SortStableFunc(views, func(a, b *models.AuthzRoleDefinitionView) int {
		aw, ar, ac := rank(a)
		bw, br, bc := rank(b)
		if c := cmp.Or(cmp.Compare(aw, bw), cmp.Compare(ar, br), cmp.Compare(ac, bc)); c != 0 {
			return c
		}
		if a == nil || b == nil {
			return 0
		}
		return cmp.Or(
			strings.Compare(string(a.SystemKey), string(b.SystemKey)),
			strings.Compare(a.Title, b.Title),
			strings.Compare(a.ID, b.ID),
		)
	})
}

func (s *Service) ListRoles(ctx context.Context, includeAll, asJSON bool) error {
	if err := s.requireOrg(); err != nil {
		return ui.PrintError(err)
	}

	allViews, err := s.api.ListRoleDefinitionViews(ctx)
	if err != nil {
		return ui.PrintError(err)
	}

	views := make([]*models.AuthzRoleDefinitionView, 0, len(allViews))
	for _, view := range allViews {
		if view == nil {
			continue
		}
		if !includeAll && view.WorkloadOnly {
			continue
		}
		views = append(views, view)
	}
	SortRoleViews(views)

	if asJSON {
		ui.PrintJSON(views)
		return nil
	}

	headers := []string{"ROLE", "TITLE", "SUPPORTED SCOPES", "ELIGIBLE"}
	if includeAll {
		headers = append(headers, "WORKLOAD ONLY")
	}
	rows := [][]string{headers}
	for _, view := range views {
		key := string(view.SystemKey)
		if key == "" {
			key = view.ID
		}
		eligible := ""
		if view.Assignment != nil {
			eligible = strconv.FormatBool(view.Assignment.Eligible)
		}
		row := []string{
			key,
			view.Title,
			strings.Join(RoleSupportedScopes(view), ", "),
			eligible,
		}
		if includeAll {
			row = append(row, strconv.FormatBool(view.WorkloadOnly))
		}
		rows = append(rows, row)
	}

	ui.NewListView().Render(rows)
	return nil
}

func (s *Service) GetRole(ctx context.Context, roleRef string, asJSON bool) error {
	if err := s.requireOrg(); err != nil {
		return ui.PrintError(err)
	}
	roleRef = strings.TrimSpace(roleRef)
	if roleRef == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "role key or ID is required"})
	}

	views, err := s.api.ListRoleDefinitionViews(ctx)
	if err != nil {
		return ui.PrintError(err)
	}

	var match *models.AuthzRoleDefinitionView
	for _, view := range views {
		if view == nil {
			continue
		}
		if string(view.SystemKey) == roleRef || view.ID == roleRef {
			match = view
			break
		}
	}
	if match == nil {
		return ui.PrintError(&ui.CLIUserError{Msg: fmt.Sprintf("role %q not found; run `nuon roles list` to see available roles", roleRef)})
	}

	if asJSON {
		ui.PrintJSON(match)
		return nil
	}

	renderRoleDetail(match)
	return nil
}

func renderRoleDetail(role *models.AuthzRoleDefinitionView) {
	out := os.Stdout
	title := role.Title
	if title == "" {
		title = string(role.SystemKey)
	}
	if title == "" {
		title = role.ID
	}
	fmt.Fprintln(out, title)
	fmt.Fprintln(out)

	writeField := func(label, value string) {
		if value == "" {
			return
		}
		fmt.Fprintf(out, "%-19s %s\n", label+":", value)
	}

	writeField("Key", string(role.SystemKey))
	writeField("ID", role.ID)
	writeField("Supported scopes", strings.Join(RoleSupportedScopes(role), ", "))
	if role.WorkloadOnly {
		writeField("Workload only", "true")
	}
	if role.Assignment != nil {
		eligible := "yes"
		if !role.Assignment.Eligible {
			eligible = "no"
			if role.Assignment.Reason != "" {
				eligible = fmt.Sprintf("no (%s)", role.Assignment.Reason)
			}
		}
		writeField("Eligible", eligible)
		if role.Assignment.Presentation != nil && role.Assignment.Presentation.Summary != "" {
			writeField("Summary", role.Assignment.Presentation.Summary)
		}
	}
	writeField("Description", role.Description)

	if role.Assignment != nil && role.Assignment.Presentation != nil && len(role.Assignment.Presentation.Exclusions) > 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, "Exclusions:")
		for _, item := range role.Assignment.Presentation.Exclusions {
			fmt.Fprintf(out, "  - %s\n", item)
		}
	}

	if role.Assignment != nil && len(role.Assignment.Warnings) > 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, "Warnings:")
		for _, warning := range role.Assignment.Warnings {
			fmt.Fprintf(out, "  - %s\n", warning)
		}
	}

	switch {
	case role.Assignment != nil && role.Assignment.PermissionDetails != nil && len(role.Assignment.PermissionDetails.Operations) > 0:
		ops := role.Assignment.PermissionDetails.Operations
		width := 0
		for _, op := range ops {
			if op != nil && len(string(op.ID)) > width {
				width = len(string(op.ID))
			}
		}
		fmt.Fprintln(out)
		fmt.Fprintf(out, "Permissions (%d):\n", len(ops))
		for _, op := range ops {
			if op == nil {
				continue
			}
			line := fmt.Sprintf("  %-*s  %s", width, string(op.ID), op.Title)
			if len(op.Cautions) > 0 {
				cautions := make([]string, 0, len(op.Cautions))
				for _, c := range op.Cautions {
					if c != nil && c.Description != "" {
						cautions = append(cautions, c.Description)
					}
				}
				if len(cautions) > 0 {
					line += fmt.Sprintf(" [caution: %s]", strings.Join(cautions, "; "))
				}
			}
			fmt.Fprintln(out, line)
		}
	case role.Assignment != nil && len(role.Assignment.Operations) > 0:
		fmt.Fprintln(out)
		fmt.Fprintf(out, "Permissions (%d):\n", len(role.Assignment.Operations))
		for _, op := range role.Assignment.Operations {
			fmt.Fprintf(out, "  %s\n", op)
		}
	case len(role.Permissions) > 0:
		fmt.Fprintln(out)
		fmt.Fprintf(out, "Permissions (%d):\n", len(role.Permissions))
		for _, perm := range role.Permissions {
			fmt.Fprintf(out, "  %s\n", perm)
		}
	}
}
