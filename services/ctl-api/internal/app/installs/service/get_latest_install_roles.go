package service

import (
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
		roles, err = s.installRolesForAppliedStack(ctx, org.ID, install.AppID, installID, q)
		if err != nil {
			ctx.Error(err)
			return
		}
	} else {
		res = s.installRolesQuery(ctx, org.ID, installID, q, true).
			Scopes(scopes.WithOffsetPagination).
			Find(&roles)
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

	roleIDs := make([]string, 0, len(roles))
	for i := range roles {
		if roles[i].ID != "" {
			roleIDs = append(roleIDs, roles[i].ID)
		}
	}

	if len(roleIDs) > 0 {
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
			if roles[i].ID == "" {
				continue
			}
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

func (s *service) installRolesQuery(ctx *gin.Context, orgID, installID, q string, policies bool) *gorm.DB {
	tx := s.db.WithContext(ctx).
		Preload("AppRoleConfig").
		Where("install_roles.install_id = ? AND install_roles.org_id = ?", installID, orgID).
		Order("install_roles.created_at DESC")
	if policies {
		tx = tx.Preload("AppRoleConfig.Policies")
	}
	if q != "" {
		tx = tx.Joins("JOIN app_awsiam_role_configs ON app_awsiam_role_configs.id = install_roles.app_role_config_id").
			Where("app_awsiam_role_configs.display_name ILIKE ? OR install_roles.id = ?", "%"+q+"%", q)
	}
	return tx
}

func filterRoleConfigs(tx *gorm.DB, q, roleName string) *gorm.DB {
	if q == "" {
		return tx
	}
	if roleName != "" {
		return tx.Where("display_name ILIKE ? OR id = ? OR name = ?", "%"+q+"%", q, roleName)
	}
	return tx.Where("display_name ILIKE ? OR id = ?", "%"+q+"%", q)
}

func (s *service) installRolesForAppliedStack(ctx *gin.Context, orgID, appID, installID, q string) ([]app.InstallRoles, error) {
	appConfigID, err := s.helpers.AppliedStackAppConfigID(ctx, orgID, installID)
	if err != nil {
		return nil, err
	}
	if appConfigID == "" {
		return []app.InstallRoles{}, nil
	}

	var live []app.InstallRoles
	if err := s.installRolesQuery(ctx, orgID, installID, "", false).Find(&live).Error; err != nil {
		return nil, fmt.Errorf("unable to get install roles: %w", err)
	}
	var matchedRoleName string
	for i := range live {
		if q != "" && live[i].ID == q {
			matchedRoleName = live[i].AppRoleConfig.Name
			break
		}
	}

	latestPerm := s.db.WithContext(ctx).
		Model(&app.AppPermissionsConfig{}).
		Select("id").
		Where(app.AppPermissionsConfig{AppID: appID, AppConfigID: appConfigID, OrgID: orgID}).
		Order("created_at DESC").
		Limit(1)

	var configs []app.AppAWSIAMRoleConfig
	tx := s.db.WithContext(ctx).
		Scopes(scopes.WithOffsetPagination).
		Preload("Policies").
		Where("owner_id = (?)", latestPerm).
		Where(app.AppAWSIAMRoleConfig{AppConfigID: appConfigID, OrgID: orgID, OwnerType: "app_permissions_configs"}).
		Order("created_at DESC")
	if err := filterRoleConfigs(tx, q, matchedRoleName).Find(&configs).Error; err != nil {
		return nil, fmt.Errorf("unable to get app role configs: %w", err)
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
