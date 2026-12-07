package service

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

const (
	installRolesConfigSourceActive       = "active"
	installRolesConfigSourceAppliedStack = "applied_stack"
)

// @ID						GetLatestInstallRoles
// @Summary				get latest install roles
// @Description			get install roles for the active app config, or for the app config the last applied stack version was applied with
// @Tags					installs
// @Param					install_id		path	string	true	"install ID"
// @Param					config_source	query	string	false	"active (default) returns roles for the active app config; applied_stack returns roles for the app config the last applied stack version was applied with"	Enums(active, applied_stack)	Default(active)
// @Param					offset			query	int		false	"offset of results to return"	Default(0)
// @Param					limit			query	int		false	"limit of results to return"	Default(10)
// @Param					page			query	int		false	"page number of results to return"	Default(0)
// @Param					q				query	string	false	"search query to filter roles by display name or ID"
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{array}		app.InstallRoles
// @Router					/v1/installs/{install_id}/roles/latest [get]
func (s *service) GetLatestInstallRoles(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	installID := ctx.Param("install_id")

	var install app.Install
	res := s.db.WithContext(ctx).
		Where("id = ? AND org_id = ?", installID, org.ID).
		First(&install)
	if res.Error != nil {
		ctx.Error(fmt.Errorf("unable to get install: %w", res.Error))
		return
	}

	source, err := installRolesConfigSource(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	q := ctx.Query("q")

	var roles []app.InstallRoles
	if source == installRolesConfigSourceAppliedStack {
		roles, err = s.installRolesForAppliedStack(ctx, org.ID, installID, q)
		if err != nil {
			ctx.Error(err)
			return
		}
	} else {
		tx := s.db.WithContext(ctx).
			Scopes(scopes.WithOffsetPagination).
			Preload("AppRoleConfig").
			Preload("AppRoleConfig.Policies").
			Where("install_roles.install_id = ? AND install_roles.org_id = ?", installID, org.ID).
			Order("install_roles.created_at DESC")

		if q != "" {
			tx = tx.Joins("JOIN app_awsiam_role_configs ON app_awsiam_role_configs.id = install_roles.app_role_config_id").
				Where("app_awsiam_role_configs.display_name ILIKE ? OR install_roles.id = ?", "%"+q+"%", q)
		}

		res = tx.Find(&roles)
		if res.Error != nil {
			ctx.Error(fmt.Errorf("unable to get install roles: %w", res.Error))
			return
		}
	}

	roles, err = db.HandlePaginatedResponse(ctx, roles)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to handle paginated response: %w", err))
		return
	}

	if len(roles) > 0 {
		roleIDs := make([]string, len(roles))
		for i := range roles {
			roleIDs[i] = roles[i].ID
		}

		type lastUsedRow struct {
			InstallRoleID string
			MaxCreatedAt  time.Time
		}
		var lastUsed []lastUsedRow
		res = s.db.WithContext(ctx).
			Model(&app.InstallRoleUsage{}).
			Select("install_role_id, MAX(created_at) AS max_created_at").
			Where(&app.InstallRoleUsage{OrgID: org.ID}).
			Where("install_role_id IN ?", roleIDs).
			Group("install_role_id").
			Find(&lastUsed)
		if res.Error != nil {
			ctx.Error(fmt.Errorf("unable to get install role last used: %w", res.Error))
			return
		}

		lastUsedByID := make(map[string]time.Time, len(lastUsed))
		for _, r := range lastUsed {
			lastUsedByID[r.InstallRoleID] = r.MaxCreatedAt
		}
		for i := range roles {
			if t, ok := lastUsedByID[roles[i].ID]; ok {
				roles[i].LastUsedAt = &t
			}
		}
	}

	ctx.JSON(http.StatusOK, roles)
}

func installRolesConfigSource(ctx *gin.Context) (string, error) {
	switch source := ctx.Query("config_source"); source {
	case "", installRolesConfigSourceActive:
		return installRolesConfigSourceActive, nil
	case installRolesConfigSourceAppliedStack:
		return installRolesConfigSourceAppliedStack, nil
	default:
		return "", stderr.ErrUser{
			Err:         fmt.Errorf("invalid config_source %q", source),
			Description: "config_source must be one of: active, applied_stack",
		}
	}
}

func (s *service) appliedStackAppConfigID(ctx *gin.Context, orgID, installID string) (string, error) {
	var version app.InstallStackVersion
	err := s.db.WithContext(ctx).
		Scopes(scopes.WithOverrideTable("install_stack_versions_live_view_v1")).
		Select("app_config_id").
		Where(app.InstallStackVersion{InstallID: installID, OrgID: orgID}).
		First(&version).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", fmt.Errorf("unable to get applied stack version: %w", err)
	}
	if version.AppConfigID != "" {
		return version.AppConfigID, nil
	}

	var stack app.InstallStack
	err = s.db.WithContext(ctx).
		Select("app_config_ref").
		Where(app.InstallStack{InstallID: installID, OrgID: orgID}).
		Take(&stack).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("unable to get install stack: %w", err)
	}
	return stack.AppConfigRef.AppliedConfigID, nil
}

func (s *service) installRolesForAppliedStack(ctx *gin.Context, orgID, installID, q string) ([]app.InstallRoles, error) {
	appConfigID, err := s.appliedStackAppConfigID(ctx, orgID, installID)
	if err != nil {
		return nil, err
	}
	if appConfigID == "" {
		return []app.InstallRoles{}, nil
	}

	var perm app.AppPermissionsConfig
	err = s.db.WithContext(ctx).
		Where(app.AppPermissionsConfig{AppConfigID: appConfigID, OrgID: orgID}).
		Order("created_at DESC").
		First(&perm).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return []app.InstallRoles{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("unable to get app permissions config: %w", err)
	}

	var matchedRoleName string
	if q != "" {
		var match app.InstallRoles
		err = s.db.WithContext(ctx).
			Preload("AppRoleConfig").
			Where(app.InstallRoles{ID: q, InstallID: installID, OrgID: orgID}).
			First(&match).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("unable to get install role: %w", err)
		}
		if err == nil {
			matchedRoleName = match.AppRoleConfig.Name
		}
	}

	var configs []app.AppAWSIAMRoleConfig
	tx := s.db.WithContext(ctx).
		Scopes(scopes.WithOffsetPagination).
		Preload("Policies").
		Where(app.AppAWSIAMRoleConfig{
			AppConfigID: appConfigID,
			OrgID:       orgID,
			OwnerID:     perm.ID,
		}).
		Order("created_at DESC")
	if q != "" {
		if matchedRoleName != "" {
			tx = tx.Where("display_name ILIKE ? OR id = ? OR name = ?", "%"+q+"%", q, matchedRoleName)
		} else {
			tx = tx.Where("display_name ILIKE ? OR id = ?", "%"+q+"%", q)
		}
	}
	if err := tx.Find(&configs).Error; err != nil {
		return nil, fmt.Errorf("unable to get app role configs: %w", err)
	}

	var live []app.InstallRoles
	if err := s.db.WithContext(ctx).
		Preload("AppRoleConfig").
		Where(app.InstallRoles{InstallID: installID, OrgID: orgID}).
		Find(&live).Error; err != nil {
		return nil, fmt.Errorf("unable to get install roles: %w", err)
	}
	liveByName := make(map[string]app.InstallRoles, len(live))
	for _, role := range live {
		liveByName[role.AppRoleConfig.Name] = role
	}

	roles := make([]app.InstallRoles, 0, len(configs))
	for _, cfg := range configs {
		if existing, ok := liveByName[cfg.Name]; ok {
			existing.AppRoleConfigID = cfg.ID
			existing.AppRoleConfig = cfg
			roles = append(roles, existing)
			continue
		}
		roles = append(roles, app.InstallRoles{
			InstallID:       installID,
			OrgID:           orgID,
			AppRoleConfigID: cfg.ID,
			AppRoleConfig:   cfg,
		})
	}
	return roles, nil
}
