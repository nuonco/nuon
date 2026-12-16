package authz

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (c *Client) ValidateBindingScope(ctx context.Context, binding app.RoleBinding) error {
	if _, err := binding.ResolveRole(c.db.WithContext(ctx)); err != nil {
		return err
	}
	return newBindingScopeLoader(c.db.WithContext(ctx), binding.OrgID).validate(binding)
}

// LoadBindingGrants compiles live assignments from a consistent database snapshot.
// Invalid or stale bindings contribute no authority but remain stored for inspection
// and restoration. Database errors fail the whole load instead of returning partial grants.
func (c *Client) LoadBindingGrants(ctx context.Context, orgID, accountID string) ([]*permissions.CompiledGrant, error) {
	ctx = cctx.Snapshot(ctx)
	if err := (permissions.Scope{Kind: permissions.KindOrg, OrgID: orgID, ID: orgID}).ValidateShape(); err != nil {
		return nil, err
	}
	if accountID == "" {
		return nil, fmt.Errorf("binding authority requires an account ID")
	}
	catalog, err := permissions.DefaultCatalog()
	if err != nil {
		return nil, err
	}
	grants := make([]*permissions.CompiledGrant, 0)
	err = c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var account struct {
			ID          string
			AccountType app.AccountType
		}
		liveOrg := tx.Model(&app.Org{}).Select("id").Where(app.Org{ID: orgID})
		if err := tx.Model(&app.Account{}).Select("id", "account_type").Where(app.Account{ID: accountID}).
			Where("EXISTS (?)", liveOrg).Take(&account).Error; err != nil {
			return fmt.Errorf("binding principal or org is not live: %w", err)
		}
		var bindings []app.RoleBinding
		if err := tx.Where(app.RoleBinding{OrgID: orgID, PrincipalType: app.BindingPrincipalAccount, PrincipalID: accountID}).Order("id").Find(&bindings).Error; err != nil {
			return fmt.Errorf("load native role bindings: %w", err)
		}
		definitions, err := bindingRoleDefinitions(tx, orgID, bindings)
		if err != nil {
			return fmt.Errorf("load binding role definitions: %w", err)
		}
		scopes := newBindingScopeLoader(tx, orgID)
		for _, binding := range bindings {
			role, ok := definitions[binding.RoleID]
			if !ok || binding.ValidateRoleIdentity(role) != nil {
				continue
			}
			if role.WorkloadOnly && account.AccountType != app.AccountTypeService {
				continue
			}
			grant, err := role.Definition().Compile(catalog, orgID, permissions.BindingScope{Kind: binding.ScopeKind, ID: binding.ScopeID})
			if err != nil {
				continue
			}
			if err := scopes.validate(binding); err != nil {
				if errors.Is(err, app.ErrInvalidRoleBinding) || errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				return fmt.Errorf("invalid scope for binding %s: %w", binding.ID, err)
			}
			grants = append(grants, grant)
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	return grants, nil
}

func bindingRoleDefinitions(db *gorm.DB, orgID string, bindings []app.RoleBinding) (map[string]app.RoleDefinition, error) {
	ids := make([]string, 0, len(bindings))
	seen := make(map[string]struct{})
	for _, binding := range bindings {
		if binding.RoleID == "" {
			continue
		}
		if _, ok := seen[binding.RoleID]; !ok {
			ids = append(ids, binding.RoleID)
			seen[binding.RoleID] = struct{}{}
		}
	}
	roles := make(map[string]app.RoleDefinition, len(ids))
	for batch := range slices.Chunk(ids, 500) {
		definitions, err := app.FindRoleDefinitions(db.Where(app.RoleDefinition{OrgID: orgID}).Where(map[string]any{"id": batch}))
		if err != nil {
			return nil, err
		}
		for _, role := range definitions {
			roles[role.ID] = role
		}
	}
	return roles, nil
}

type bindingResourceKey struct {
	model   reflect.Type
	id      string
	columns string
}

type bindingScopeLoader struct {
	db        *gorm.DB
	orgID     string
	resources map[bindingResourceKey]any
}

func newBindingScopeLoader(db *gorm.DB, orgID string) *bindingScopeLoader {
	return &bindingScopeLoader{db: db, orgID: orgID, resources: make(map[bindingResourceKey]any)}
}

func (s *bindingScopeLoader) validate(binding app.RoleBinding) error {
	if binding.ScopeID == "*" || binding.ScopeKind == permissions.KindOrg {
		return nil
	}
	id := binding.ScopeID
	switch binding.ScopeKind {
	case permissions.KindApp:
		_, err := bindingResource[app.App](s, id, "id")
		return err
	case permissions.KindInstall:
		return s.validateInstall(id)
	case permissions.KindComponent:
		return s.validateComponent(id)
	case permissions.KindComponentBuild:
		build, err := bindingResource[app.ComponentBuild](s, id, "id", "component_config_connection_id")
		if err != nil {
			return err
		}
		config, err := bindingResource[app.ComponentConfigConnection](s, build.ComponentConfigConnectionID, "id", "component_id")
		if err != nil {
			return err
		}
		return s.validateComponent(config.ComponentID)
	case permissions.KindRunner:
		return s.validateRunner(id)
	case permissions.KindRunnerJob:
		job, err := bindingResource[app.RunnerJob](s, id, "id", "runner_id", "executor")
		if err != nil {
			return err
		}
		if job.RunnerID == "" && job.Executor == app.RunnerJobExecutorControlPlane {
			return nil
		}
		return s.validateRunner(job.RunnerID)
	case permissions.KindPhoneHome:
		version, err := bindingResource[app.InstallStackVersion](s, id, "id", "install_id", "install_stack_id")
		if err != nil {
			return err
		}
		stack, err := bindingResource[app.InstallStack](s, version.InstallStackID, "id", "install_id")
		if err != nil {
			return err
		}
		if stack.InstallID != version.InstallID {
			return fmt.Errorf("%w: phone-home version and stack have different installs", app.ErrInvalidRoleBinding)
		}
		return s.validateInstall(version.InstallID)
	case permissions.KindLogStream:
		_, err := bindingResource[app.LogStream](s, id, "id")
		return err
	default:
		return fmt.Errorf("%w: unsupported scope %q", app.ErrInvalidRoleBinding, binding.ScopeKind)
	}
}

func (s *bindingScopeLoader) validateComponent(id string) error {
	component, err := bindingResource[app.Component](s, id, "id", "app_id")
	if err != nil {
		return err
	}
	_, err = bindingResource[app.App](s, component.AppID, "id")
	return err
}

func (s *bindingScopeLoader) validateInstall(id string) error {
	install, err := bindingResource[app.Install](s, id, "id", "app_id")
	if err != nil {
		return err
	}
	_, err = bindingResource[app.App](s, install.AppID, "id")
	return err
}

func (s *bindingScopeLoader) validateRunner(id string) error {
	runner, err := bindingResource[app.Runner](s, id, "id", "runner_group_id")
	if err != nil {
		return err
	}
	group, err := bindingResource[app.RunnerGroup](s, runner.RunnerGroupID, "id", "owner_id", "owner_type", "type")
	if err != nil {
		return err
	}
	switch group.Type {
	case app.RunnerGroupTypeOrg:
		if group.OwnerType == "orgs" && group.OwnerID == s.orgID {
			return nil
		}
	case app.RunnerGroupTypeInstall:
		if group.OwnerType == "installs" {
			return s.validateInstall(group.OwnerID)
		}
	}
	return fmt.Errorf("%w: runner group does not have a valid org or install owner", app.ErrInvalidRoleBinding)
}

func bindingResource[T any](s *bindingScopeLoader, id string, columns ...string) (*T, error) {
	key := bindingResourceKey{model: reflect.TypeFor[T](), id: id, columns: strings.Join(columns, ",")}
	if cached, ok := s.resources[key]; ok {
		resource := cached.(*T)
		if resource == nil {
			return nil, gorm.ErrRecordNotFound
		}
		return resource, nil
	}
	var resource T
	result := s.db.Model(&resource).Select(columns).Where(struct{ ID, OrgID string }{ID: id, OrgID: s.orgID}, "id", "org_id").Limit(1).Scan(&resource)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected != 1 {
		s.resources[key] = (*T)(nil)
		return nil, gorm.ErrRecordNotFound
	}
	s.resources[key] = &resource
	return &resource, nil
}
