package service

import (
	"context"
	"slices"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/require"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func componentTarget(c *app.Component) permissions.Target {
	return permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
		Scope: permissions.Scope{Kind: permissions.KindComponent, OrgID: c.OrgID, ID: c.ID}, AppID: c.AppID,
	}}
}

func (s *service) resolveComponent(ctx context.Context, authority *authz.Authority, orgID, appID, ref string) (*app.Component, error) {
	var candidates []app.Component
	query := s.db.WithContext(ctx).Where(app.Component{OrgID: orgID}).
		Where(s.db.Where(&app.Component{ID: ref}, "ID").Or(&app.Component{Name: ref}, "Name"))
	if appID != "" {
		query = query.Where(app.Component{AppID: appID})
	}
	if err := query.Order("id").Find(&candidates).Error; err != nil {
		return nil, err
	}
	if i := slices.IndexFunc(candidates, func(c app.Component) bool { return c.ID == ref }); i >= 0 {
		candidates = candidates[i : i+1]
	}
	c, err := require.VisibleMatch(authority, permissions.ComponentInspect, candidates, func(c app.Component) permissions.Target {
		return componentTarget(&c)
	})
	if err != nil {
		return nil, err
	}
	var parent app.App
	if err := s.db.WithContext(ctx).Where(app.App{ID: c.AppID, OrgID: orgID}).Take(&parent).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *service) routeApp(ctx *gin.Context) (*app.App, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	a, err := applookup.ByRef(ctx.Request.Context(), s.db, orgID, ctx.Param("app_id"))
	if err != nil {
		return nil, err
	}
	setRouteID(ctx, "app_id", a.ID)
	cctx.SetResolvedAppGinContext(ctx, a.ID, a)
	return a, nil
}

func setRouteID(ctx *gin.Context, key, id string) {
	for i := range ctx.Params {
		if ctx.Params[i].Key == key {
			ctx.Params[i].Value = id
		}
	}
}

func (s *service) appRule(operation permissions.OperationID) require.Rule {
	return require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		a, err := s.routeApp(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		return applookup.Target(a), nil
	})
}

func (s *service) routeComponent(ctx *gin.Context) (*app.Component, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	appID := ""
	if ctx.Param("app_id") != "" {
		a, err := s.routeApp(ctx)
		if err != nil {
			return nil, err
		}
		appID = a.ID
	}
	key := "component_id"
	if ctx.Param("component_name_or_id") != "" {
		key = "component_name_or_id"
	}
	authority, err := authz.RequestAuthority(ctx.Request.Context())
	if err != nil {
		return nil, err
	}
	c, err := s.resolveComponent(ctx.Request.Context(), authority, orgID, appID, ctx.Param(key))
	if err != nil {
		return nil, err
	}
	setRouteID(ctx, key, c.ID)
	return c, nil
}

func (s *service) componentRule(operations ...permissions.OperationID) require.Rule {
	return require.All(func(ctx *gin.Context) ([]authz.Requirement, error) {
		c, err := s.routeComponent(ctx)
		if err != nil {
			return nil, err
		}
		var requirements []authz.Requirement
		for _, op := range operations {
			requirements = append(requirements, authz.Requirement{Operation: op, Target: componentTarget(c)})
		}
		return requirements, nil
	}, operations...)
}

func (s *service) buildTarget(ctx context.Context, orgID, buildID string) (permissions.Target, error) {
	var b app.ComponentBuild
	if err := s.db.WithContext(ctx).Where(app.ComponentBuild{ID: buildID, OrgID: orgID}).
		Preload("ComponentConfigConnection").First(&b).Error; err != nil {
		return permissions.Target{}, err
	}
	if b.ComponentConfigConnection.ID == "" || b.ComponentConfigConnection.OrgID != orgID {
		return permissions.Target{}, gorm.ErrRecordNotFound
	}
	var c app.Component
	if err := s.db.WithContext(ctx).Where(app.Component{ID: b.ComponentConfigConnection.ComponentID, OrgID: orgID}).
		Joins("JOIN apps ON apps.id = components.app_id AND apps.org_id = components.org_id AND apps.deleted_at = 0").Take(&c).Error; err != nil {
		return permissions.Target{}, err
	}
	return permissions.Target{ResolvedTarget: permissions.ResolvedTarget{
		Scope: permissions.Scope{Kind: permissions.KindComponentBuild, OrgID: orgID, ID: b.ID}, AppID: c.AppID,
	}}, nil
}

func (s *service) buildRule(operation permissions.OperationID) require.Rule {
	return require.Point(operation, func(ctx *gin.Context) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		target, err := s.buildTarget(ctx.Request.Context(), orgID, ctx.Param("build_id"))
		if err != nil {
			return permissions.Target{}, err
		}
		if ctx.Param("component_id") != "" {
			c, err := s.routeComponent(ctx)
			if err != nil {
				return permissions.Target{}, err
			}
			var count int64
			err = s.db.WithContext(ctx.Request.Context()).Model(&app.ComponentBuild{}).
				Where(app.ComponentBuild{ID: target.ID}).Where("component_config_connection_id IN (?)",
				s.db.Model(&app.ComponentConfigConnection{}).Select("id").Where(app.ComponentConfigConnection{ComponentID: c.ID, OrgID: orgID})).Count(&count).Error
			if err != nil {
				return permissions.Target{}, err
			}
			if count != 1 {
				return permissions.Target{}, gorm.ErrRecordNotFound
			}
		}
		return target, nil
	})
}

// Collection ancestry follows live app/component/config rows, including for builds.
func (s *service) resources(ctx context.Context, orgID string, builds bool) (*authz.Resources, error) {
	query := s.db.WithContext(ctx).Model(&app.Component{}).
		Select("components.id, components.org_id, components.app_id").
		Joins("JOIN apps ON apps.id = components.app_id AND apps.org_id = components.org_id AND apps.deleted_at = 0").
		Where(app.Component{OrgID: orgID})
	kind := permissions.KindComponent
	if builds {
		kind = permissions.KindComponentBuild
		query = s.db.WithContext(ctx).Model(&app.ComponentBuild{}).
			Select("component_builds.id, component_builds.org_id, components.app_id").
			Joins("JOIN component_config_connections configs ON configs.id = component_builds.component_config_connection_id AND configs.org_id = component_builds.org_id AND configs.deleted_at = 0").
			Joins("JOIN components ON components.id = configs.component_id AND components.org_id = configs.org_id AND components.deleted_at = 0").
			Joins("JOIN apps ON apps.id = components.app_id AND apps.org_id = components.org_id AND apps.deleted_at = 0").
			Where(app.ComponentBuild{OrgID: orgID})
	}
	return authz.NewResources(query, kind, orgID)
}

func (s *service) collectionRule(operation permissions.OperationID, builds bool) require.Rule {
	return require.Collection(operation, s.collection(builds))
}

// collection resolves the route's app or component, then returns the org's
// components or builds for selection.
func (s *service) collection(builds bool) func(*gin.Context) (*authz.Resources, error) {
	return func(ctx *gin.Context) (*authz.Resources, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return nil, err
		}
		if ctx.Param("component_id") != "" {
			if _, err := s.routeComponent(ctx); err != nil {
				return nil, err
			}
		} else if ctx.Param("app_id") != "" {
			if _, err := s.routeApp(ctx); err != nil {
				return nil, err
			}
		}
		return s.resources(ctx.Request.Context(), orgID, builds)
	}
}

// appComponentsParent admits an app's component lists to readers of the app or
// of at least one of its components.
func (s *service) appComponentsParent() require.Rule {
	return require.ParentOrChild(permissions.AppInspect, func(ctx *gin.Context) (permissions.Target, error) {
		a, err := s.routeApp(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		return applookup.Target(a), nil
	}, permissions.ComponentInspect, s.collection(false), func(ctx *gin.Context, selection *authz.Selection) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		var c app.Component
		if err := s.db.WithContext(ctx.Request.Context()).Scopes(selection.Scope(clause.Column{Table: "components", Name: "id"})).
			Where(app.Component{OrgID: orgID, AppID: ctx.Param("app_id")}).Take(&c).Error; err != nil {
			return permissions.Target{}, err
		}
		return componentTarget(&c), nil
	})
}

// componentBuildsParent admits a component's build lists to readers of the
// component or of at least one of its builds.
func (s *service) componentBuildsParent() require.Rule {
	return require.ParentOrChild(permissions.ComponentInspect, func(ctx *gin.Context) (permissions.Target, error) {
		c, err := s.routeComponent(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		return componentTarget(c), nil
	}, permissions.ComponentBuildInspect, s.collection(true), func(ctx *gin.Context, selection *authz.Selection) (permissions.Target, error) {
		orgID, err := cctx.OrgIDFromContext(ctx)
		if err != nil {
			return permissions.Target{}, err
		}
		return s.visibleBuild(ctx.Request.Context(), orgID, ctx.Param("component_id"), selection)
	})
}

// visibleBuild returns the target of one of the component's builds that the
// selection admits, or gorm.ErrRecordNotFound.
func (s *service) visibleBuild(ctx context.Context, orgID, componentID string, selection *authz.Selection) (permissions.Target, error) {
	var b app.ComponentBuild
	if err := s.db.WithContext(ctx).Scopes(selection.Scope(clause.Column{Table: "component_builds", Name: "id"})).
		Where(app.ComponentBuild{OrgID: orgID}).Where("component_config_connection_id IN (?)",
		s.db.Model(&app.ComponentConfigConnection{}).Select("id").Where(app.ComponentConfigConnection{ComponentID: componentID, OrgID: orgID})).
		Take(&b).Error; err != nil {
		return permissions.Target{}, err
	}
	return s.buildTarget(ctx, orgID, b.ID)
}
