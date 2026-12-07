package authz

import (
	"fmt"
	"sync/atomic"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

// Resources describes a domain-owned query of live resources and their verified
// ancestry. The query projects id, org_id, app_id, install_id, runner_job_id and
// runner_id, using NULL for absent relationships and one row per association.
// Callers apply pagination and aggregation to the filtered consumer query.
type Resources struct {
	query *gorm.DB
	kind  permissions.ResourceKind
	orgID string
}

func NewResources(query *gorm.DB, kind permissions.ResourceKind, orgID string) (*Resources, error) {
	if query == nil || query.Error != nil {
		return nil, fmt.Errorf("collection requires a valid resource query")
	}
	if err := kind.Validate(); err != nil {
		return nil, err
	}
	if err := (permissions.Scope{Kind: permissions.KindOrg, OrgID: orgID, ID: orgID}).ValidateShape(); err != nil {
		return nil, err
	}
	if _, paginated := query.Statement.Clauses["LIMIT"]; paginated {
		return nil, fmt.Errorf("resource query must precede pagination")
	}
	return &Resources{query: query.Session(&gorm.Session{}), kind: kind, orgID: orgID}, nil
}

// Selection applies authorized resource IDs to a consumer query. Applying its
// scope during query execution records consumption for the transport guard.
type Selection struct {
	ids     *gorm.DB
	applied atomic.Bool
}

func (a *Authority) Select(operation permissions.OperationID, resources *Resources) (*Selection, error) {
	if a == nil || a.catalog == nil || resources == nil || resources.orgID != a.identity.OrgID {
		return nil, fmt.Errorf("%w: collection does not match request authority", ErrDenied)
	}
	scopes, err := a.catalog.QueryScopes(operation, resources.kind, resources.orgID, a.grants)
	if err != nil {
		return nil, err
	}
	var alternatives []clause.Expression
	seen := make(map[permissions.BindingScope]bool)
	orgWide := false
	for _, scope := range scopes {
		if scope.Kind == permissions.KindOrg {
			// This operation's org grant covers every row in the tenant-filtered
			// resource projection; narrower alternatives add no visibility.
			orgWide = true
			break
		}
		if seen[scope] {
			continue
		}
		seen[scope] = true
		column := ""
		switch scope.Kind {
		case permissions.KindApp:
			column = "app_id"
		case permissions.KindInstall:
			column = "install_id"
		default:
			if scope.Kind == resources.kind {
				column = "id"
			} else if permissions.RelatedScopeSupports(scope.Kind, resources.kind, operation) {
				if scope.Kind == permissions.KindRunnerJob {
					column = "runner_job_id"
				} else {
					column = "runner_id"
				}
			}
		}
		if column == "" {
			continue
		}
		col := clause.Column{Table: "authz_targets", Name: column}
		if scope.ID == "*" {
			alternatives = append(alternatives, clause.And(clause.Neq{Column: col, Value: nil}, clause.Neq{Column: col, Value: ""}))
		} else {
			alternatives = append(alternatives, clause.Eq{Column: col, Value: scope.ID})
		}
	}
	query := resources.query.Session(&gorm.Session{NewDB: true}).
		Table("(?) AS authz_targets", resources.query).
		Select("authz_targets.id").
		Where(clause.Eq{Column: clause.Column{Table: "authz_targets", Name: "org_id"}, Value: resources.orgID})
	if !orgWide {
		if len(alternatives) == 0 {
			query = query.Where("1 = 0")
		} else {
			query = query.Where(clause.Or(alternatives...))
		}
	}
	return &Selection{ids: query}, nil
}

// Scope filters the consumer's ID column before its count, pagination or aggregate.
// Pass a qualified column when the consumer selects a child or joins other tables.
func (s *Selection) Scope(column clause.Column) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if s == nil || s.ids == nil || column.Name == "" || column.Raw {
			db.AddError(fmt.Errorf("invalid collection selection or ID column"))
			return db
		}
		// GORM skips WHERE clauses on prebuilt SQL. Raw subqueries remain usable
		// inside a filterable outer query.
		if db.Statement.SQL.Len() != 0 {
			db.AddError(fmt.Errorf("collection selection requires a filterable consumer query"))
			return db
		}
		filtered := db.Where(clause.Expr{SQL: "? IN (?)", Vars: []any{column, s.ids.Session(&gorm.Session{})}})
		if !filtered.DryRun && filtered.Error == nil {
			s.applied.Store(true)
		}
		return filtered
	}
}

func (s *Selection) Applied() bool {
	return s != nil && s.applied.Load()
}

func (a *AccessContext) Select(operation permissions.OperationID, resources *Resources) (*AccessContext, error) {
	if a.selection != nil {
		return nil, fmt.Errorf("a request can declare only one collection")
	}
	selection, err := a.authority.Select(operation, resources)
	if err != nil {
		return nil, err
	}
	return &AccessContext{authority: a.authority, requirements: a.Requirements(), selection: selection}, nil
}

func (a *AccessContext) Collection() (*Selection, error) {
	if a == nil || a.selection == nil {
		return nil, fmt.Errorf("request has no authorized collection")
	}
	return a.selection, nil
}
