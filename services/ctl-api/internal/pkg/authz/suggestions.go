package authz

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (c *Client) SuggestBindings(ctx context.Context, err error) []stderr.SuggestedBinding {
	var denial PermissionDeniedError
	orgID, orgErr := cctx.OrgIDFromContext(ctx)
	if orgErr != nil || orgID == "" || !errors.As(err, &denial) {
		return nil
	}
	definitions, loadErr := app.FindRoleDefinitions(c.db.WithContext(ctx).Where(app.RoleDefinition{OrgID: orgID, Managed: true}))
	if loadErr != nil {
		return nil
	}
	return denial.Requirement.suggestions(orgID, definitions)
}

func (rc *RoleCatalog) ExplainDenial(orgID string, err error) error {
	var denial PermissionDeniedError
	var response stderr.ErrAuthorization
	if !errors.As(err, &denial) || !errors.As(err, &response) {
		return err
	}
	definitions := make([]app.RoleDefinition, 0, len(rc.Definitions))
	for _, def := range rc.Definitions {
		definitions = append(definitions, *def)
	}
	response.Authorization.SuggestedBindings = denial.Requirement.suggestions(orgID, definitions)
	return err
}

func (expr RequirementExpression) suggestions(orgID string, definitions []app.RoleDefinition) []stderr.SuggestedBinding {
	catalog, err := permissions.DefaultCatalog()
	if err != nil {
		return nil
	}
	scope := permissions.BindingScope{Kind: permissions.KindOrg, ID: orgID}
	candidates := make(map[roles.Key][]permissions.OperationID)
	for _, def := range definitions {
		if def.OrgID != orgID || !def.Managed || def.WorkloadOnly || def.ValidateIdentity() != nil {
			continue
		}
		grant, err := def.Definition().Compile(catalog, orgID, scope)
		if err == nil && expr.matches(catalog, grant) {
			candidates[*def.SystemKey] = grant.Operations()
		}
	}
	bindings := make([]stderr.SuggestedBinding, 0, len(candidates))
	for key, operations := range candidates {
		broader := false
		for _, other := range candidates {
			if strictSubset(other, operations) {
				broader = true
				break
			}
		}
		if !broader {
			bindings = append(bindings, stderr.SuggestedBinding{RoleKey: string(key), Scope: stderr.TargetReference{Kind: string(scope.Kind), ID: scope.ID}})
		}
	}
	slices.SortFunc(bindings, func(a, b stderr.SuggestedBinding) int { return strings.Compare(a.RoleKey, b.RoleKey) })
	return bindings
}

func strictSubset(smaller, larger []permissions.OperationID) bool {
	if len(smaller) >= len(larger) {
		return false
	}
	for _, op := range smaller {
		if _, found := slices.BinarySearch(larger, op); !found {
			return false
		}
	}
	return true
}

func (expr RequirementExpression) matches(catalog *permissions.Catalog, grant *permissions.CompiledGrant) bool {
	if expr.Check != nil {
		return catalog.Match(permissions.Check{Operation: expr.Check.Operation, Target: expr.Check.Target, Grants: []*permissions.CompiledGrant{grant}}).Matched
	}
	for _, child := range expr.Requirements {
		matched := child.matches(catalog, grant)
		if expr.Kind == "any_of" && matched {
			return true
		}
		if expr.Kind == "all_of" && !matched {
			return false
		}
	}
	return expr.Kind == "all_of"
}
