package service

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

// @ID						GetOrgMembers
// @Summary				Get current org members and pending invites
// @Description			Returns a paginated, searchable list of the current org's active members and pending invites.
// @Param					q			query	string	false	"search query to filter members by email or name"
// @Param					status		query	string	false	"comma-separated statuses: active and/or invited"
// @Param					role_type	query	string	false	"comma-separated role types"
// @Param					offset		query	int		false	"offset of results to return"	Default(0)
// @Param					limit		query	int		false	"limit of results to return"	Default(20)
// @Param					page		query	int		false	"page number of results to return"	Default(0)
// @Tags					orgs
// @Accept					json
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{array}		app.OrgMember
// @Router					/v1/orgs/current/members [GET]
func (s *service) GetOrgMembers(ctx *gin.Context) {
	org, err := cctx.OrgFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	pagination := cctx.OffsetPaginationFromContext(ctx)
	if ctx.Query("limit") == "" && pagination != nil {
		pagination.Limit = 20
		cctx.SetOffPaginationGinCtx(ctx, *pagination)
	}

	members, err := s.getOrgMembers(ctx, org.ID, ctx.Query("q"), ctx.Query("status"), ctx.Query("role_type"))
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, members)
}

func (s *service) getOrgMembers(ctx *gin.Context, orgID, q, status, roleType string) ([]app.OrgMember, error) {
	if err := authz.RequireRequestOrgOperation(ctx.Request.Context(), orgID, permissions.OrgMembersRead); err != nil {
		return nil, err
	}
	acct, err := cctx.AccountFromContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("unable to get account from context: %w", err)
	}

	statuses, err := parseOrgMemberStatuses(status)
	if err != nil {
		return nil, stderr.ErrUser{
			Err:         err,
			Description: err.Error(),
		}
	}

	roleTypes := parseOrgMemberRoleTypes(roleType)

	membersQuery := s.db.WithContext(ctx).
		Model(&app.Account{}).
		Select(`
			accounts.id AS id,
			accounts.id AS account_id,
			CAST('' AS text) AS invite_id,
			accounts.email AS email,
			COALESCE(accounts.name, '') AS name,
			CAST('active' AS text) AS status,
			CASE
				WHEN bool_or(role_definitions.system_key = 'org_admin' AND role_bindings.scope_kind = 'org' AND role_bindings.scope_id IN (role_bindings.org_id, '*')) THEN 'org_admin'
				WHEN bool_or(role_definitions.system_key = 'org_reader' AND role_bindings.scope_kind = 'org' AND role_bindings.scope_id IN (role_bindings.org_id, '*')) THEN 'org_read_only'
				ELSE '' END AS role_type,
			MIN(role_bindings.created_at) AS joined_at,
			accounts.created_at AS created_at,
			CAST(NULL AS jsonb) AS invite_bindings`).
		Joins("JOIN role_bindings ON role_bindings.principal_id = accounts.id AND role_bindings.principal_type = ? AND role_bindings.org_id = ? AND role_bindings.deleted_at = 0", app.BindingPrincipalAccount, orgID).
		Joins("LEFT JOIN role_definitions ON role_definitions.id = role_bindings.role_id AND role_definitions.org_id = role_bindings.org_id AND role_definitions.deleted_at = 0").
		Where("accounts.account_type != ?", app.AccountTypeService).
		Group("accounts.id")

	invitesQuery := s.db.WithContext(ctx).
		Model(&app.OrgInvite{}).
		Select(`org_invites.id AS id,
			CAST('' AS text) AS account_id,
			org_invites.id AS invite_id,
			org_invites.email AS email,
			CAST('' AS text) AS name,
			CAST('invited' AS text) AS status,
			org_invites.role_type AS role_type,
			CAST(NULL AS timestamp) AS joined_at,
			org_invites.created_at AS created_at,
			org_invites.bindings AS invite_bindings`).
		Where(app.OrgInvite{OrgID: orgID, Status: app.OrgInviteStatusPending}).
		Where(`NOT EXISTS (
			SELECT 1 FROM accounts
			JOIN role_bindings ON role_bindings.principal_id = accounts.id AND role_bindings.principal_type = 'account' AND role_bindings.org_id = org_invites.org_id AND role_bindings.deleted_at = 0
			WHERE accounts.email = org_invites.email
			AND accounts.account_type != ?
			AND accounts.deleted_at = 0
		)`, app.AccountTypeService)

	unionQuery := s.db.WithContext(ctx).Raw("(?) UNION ALL (?)", membersQuery, invitesQuery)

	members := []app.OrgMember{}
	tx := s.db.WithContext(ctx).
		Table("(?) AS org_members", unionQuery).
		Scopes(scopes.WithOffsetPagination).
		Order("org_members.email ASC").
		Order("org_members.id ASC")

	if !strings.HasSuffix(acct.Email, "nuon.co") {
		tx = tx.Where("org_members.email NOT LIKE ?", "%nuon.co")
	}

	if q != "" {
		queryPattern := "%" + q + "%"
		tx = tx.Where("org_members.email ILIKE ? OR org_members.name ILIKE ?", queryPattern, queryPattern)
	}

	if len(statuses) > 0 {
		tx = tx.Where("org_members.status IN ?", statuses)
	}

	if len(roleTypes) > 0 {
		tx = tx.Where("org_members.role_type IN ?", roleTypes)
	}

	if err := tx.Find(&members).Error; err != nil {
		return nil, fmt.Errorf("unable to get org members %s: %w", orgID, err)
	}

	members, err = db.HandlePaginatedResponse(ctx, members)
	if err != nil {
		return nil, fmt.Errorf("unable to handle paginated response: %w", err)
	}

	ids := make([]string, 0, len(members))
	for _, member := range members {
		if member.AccountID != "" {
			ids = append(ids, member.AccountID)
		}
	}
	bindings, err := s.accountsHelpers.AccountBindings(ctx, []string{orgID}, ids)
	if err != nil {
		return nil, err
	}
	for i := range members {
		members[i].RoleBindings = []app.RoleBinding{}
		if members[i].AccountID != "" {
			members[i].RoleBindings = bindings[members[i].AccountID]
		}
	}
	return members, nil
}

func parseOrgMemberStatuses(raw string) ([]app.OrgMemberStatus, error) {
	if raw == "" {
		return nil, nil
	}

	var statuses []app.OrgMemberStatus
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		status := app.OrgMemberStatus(p)
		switch status {
		case app.OrgMemberStatusActive, app.OrgMemberStatusInvited:
			statuses = append(statuses, status)
		default:
			return nil, fmt.Errorf("unrecognised status %q", p)
		}
	}

	return statuses, nil
}

func parseOrgMemberRoleTypes(raw string) []app.RoleType {
	if raw == "" {
		return nil
	}

	var roleTypes []app.RoleType
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		roleTypes = append(roleTypes, app.RoleType(p))
	}

	return roleTypes
}
