package authz

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (c *Client) ValidateBindingScope(ctx context.Context, binding app.RoleBinding) error {
	if _, err := binding.ResolveRole(c.db.WithContext(ctx)); err != nil {
		return err
	}
	_, err := validateBindingScope(c.db.WithContext(ctx), binding)
	return err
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
		if err := tx.Model(&app.Account{}).Select("id", "account_type").Where(app.Account{ID: accountID}).Take(&account).Error; err != nil {
			return fmt.Errorf("binding principal is not live: %w", err)
		}
		var org struct{ ID string }
		if err := tx.Model(&app.Org{}).Select("id").Where(app.Org{ID: orgID}).Take(&org).Error; err != nil {
			return fmt.Errorf("binding org is not live: %w", err)
		}
		var bindings []app.RoleBinding
		if err := tx.Where(app.RoleBinding{OrgID: orgID, PrincipalID: accountID}).Order("id").Find(&bindings).Error; err != nil {
			return fmt.Errorf("load native role bindings: %w", err)
		}
		for _, binding := range bindings {
			role, err := binding.ResolveRole(tx)
			if err != nil {
				if errors.Is(err, app.ErrInvalidRoleBinding) || errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				return fmt.Errorf("invalid binding %s: %w", binding.ID, err)
			}
			if role.WorkloadOnly && account.AccountType != app.AccountTypeService {
				continue
			}
			runnerID, err := validateBindingScope(tx, binding)
			if err != nil {
				if errors.Is(err, app.ErrInvalidRoleBinding) || errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				return fmt.Errorf("invalid scope for binding %s: %w", binding.ID, err)
			}
			grant, err := role.Definition().Compile(catalog, orgID, permissions.BindingScope{Kind: binding.ScopeKind, ID: binding.ScopeID})
			if err != nil {
				continue
			}
			if role.SystemKey != nil && *role.SystemKey == roles.RunnerJob {
				// Derive runner access from the job's current assignment rather than
				// persisting a second binding that could outlive reassignment.
				key := roles.JobRunner
				definitions, err := app.FindRoleDefinitions(tx.Where(app.RoleDefinition{OrgID: orgID, SystemKey: &key}))
				if err != nil {
					return err
				}
				if len(definitions) == 0 {
					continue
				}
				contextRole := definitions[0]
				if err := contextRole.ValidateIdentity(); err != nil {
					continue
				}
				contextGrant, err := contextRole.Definition().Compile(catalog, orgID, permissions.BindingScope{Kind: permissions.KindRunner, ID: runnerID})
				if err != nil {
					continue
				}
				grants = append(grants, contextGrant)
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

func validateBindingScope(db *gorm.DB, binding app.RoleBinding) (string, error) {
	if binding.ScopeID == "*" || binding.ScopeKind == permissions.KindOrg {
		return "", nil
	}
	orgID, id := binding.OrgID, binding.ScopeID
	switch binding.ScopeKind {
	case permissions.KindApp:
		_, err := bindingResource(db, app.App{ID: id, OrgID: orgID}, "id")
		return "", err
	case permissions.KindInstall:
		return "", validateBindingInstall(db, orgID, id)
	case permissions.KindComponent:
		return "", validateBindingComponent(db, orgID, id)
	case permissions.KindComponentBuild:
		build, err := bindingResource(db, app.ComponentBuild{ID: id, OrgID: orgID}, "id", "component_config_connection_id")
		if err != nil {
			return "", err
		}
		config, err := bindingResource(db, app.ComponentConfigConnection{ID: build.ComponentConfigConnectionID, OrgID: orgID}, "id", "component_id")
		if err != nil {
			return "", err
		}
		return "", validateBindingComponent(db, orgID, config.ComponentID)
	case permissions.KindRunner:
		return "", validateBindingRunner(db, orgID, id)
	case permissions.KindRunnerJob:
		job, err := bindingResource(db, app.RunnerJob{ID: id, OrgID: orgID}, "id", "runner_id")
		if err != nil {
			return "", err
		}
		return job.RunnerID, validateBindingRunner(db, orgID, job.RunnerID)
	case permissions.KindPhoneHome:
		version, err := bindingResource(db, app.InstallStackVersion{ID: id, OrgID: orgID}, "id", "install_id", "install_stack_id")
		if err != nil {
			return "", err
		}
		stack, err := bindingResource(db, app.InstallStack{ID: version.InstallStackID, OrgID: orgID}, "id", "install_id")
		if err != nil {
			return "", err
		}
		if stack.InstallID != version.InstallID {
			return "", fmt.Errorf("%w: phone-home version and stack have different installs", app.ErrInvalidRoleBinding)
		}
		return "", validateBindingInstall(db, orgID, version.InstallID)
	case permissions.KindLogStream:
		_, err := bindingResource(db, app.LogStream{ID: id, OrgID: orgID}, "id")
		return "", err
	default:
		return "", fmt.Errorf("%w: unsupported scope %q", app.ErrInvalidRoleBinding, binding.ScopeKind)
	}
}

func validateBindingComponent(db *gorm.DB, orgID, id string) error {
	component, err := bindingResource(db, app.Component{ID: id, OrgID: orgID}, "id", "app_id")
	if err != nil {
		return err
	}
	_, err = bindingResource(db, app.App{ID: component.AppID, OrgID: orgID}, "id")
	return err
}

func validateBindingInstall(db *gorm.DB, orgID, id string) error {
	install, err := bindingResource(db, app.Install{ID: id, OrgID: orgID}, "id", "app_id")
	if err != nil {
		return err
	}
	_, err = bindingResource(db, app.App{ID: install.AppID, OrgID: orgID}, "id")
	return err
}

func validateBindingRunner(db *gorm.DB, orgID, id string) error {
	runner, err := bindingResource(db, app.Runner{ID: id, OrgID: orgID}, "id", "runner_group_id")
	if err != nil {
		return err
	}
	group, err := bindingResource(db, app.RunnerGroup{ID: runner.RunnerGroupID, OrgID: orgID}, "id", "owner_id", "owner_type", "type")
	if err != nil {
		return err
	}
	switch group.Type {
	case app.RunnerGroupTypeOrg:
		if group.OwnerType == "orgs" && group.OwnerID == orgID {
			return nil
		}
	case app.RunnerGroupTypeInstall:
		if group.OwnerType == "installs" {
			return validateBindingInstall(db, orgID, group.OwnerID)
		}
	}
	return fmt.Errorf("%w: runner group does not have a valid org or install owner", app.ErrInvalidRoleBinding)
}

func bindingResource[T any](db *gorm.DB, key T, columns ...string) (*T, error) {
	var resource T
	result := db.Model(&key).Select(columns).Where(key, "id", "org_id").Limit(1).Scan(&resource)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected != 1 {
		return nil, gorm.ErrRecordNotFound
	}
	return &resource, nil
}
