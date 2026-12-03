package service

import (
	"context"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (s *CreateOrgInviteTestSuite) TestReconcileNativeDefinitionsOnly() {
	ctx := cctx.SetAccountContext(context.Background(), s.testAcc)
	ctx, org := s.service.Seeder.EnsureOrg(ctx, s.T())
	db := s.service.DB.WithContext(ctx)
	var legacyRoles []app.Role
	var legacyPolicies []app.Policy
	var legacyAssignments []app.AccountRole
	require.NoError(s.T(), db.Model(&app.Role{}).Unscoped().Order("id").Scan(&legacyRoles).Error)
	require.NoError(s.T(), db.Model(&app.Policy{}).Unscoped().Order("id").Scan(&legacyPolicies).Error)
	require.NoError(s.T(), db.Model(&app.AccountRole{}).Unscoped().Order("account_id, role_id").Scan(&legacyAssignments).Error)
	for range 2 {
		count, err := reconcileOrgs(ctx, s.service.DB, []app.Org{*org})
		require.NoError(s.T(), err)
		require.Equal(s.T(), 1, count)
		var definitions []app.RoleDefinition
		require.NoError(s.T(), db.Where(app.RoleDefinition{OrgID: org.ID}).Find(&definitions).Error)
		require.Len(s.T(), definitions, len(roles.Definitions()))
		var bindings int64
		require.NoError(s.T(), db.Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: org.ID}).Count(&bindings).Error)
		require.Zero(s.T(), bindings)
	}
	var afterRoles []app.Role
	var afterPolicies []app.Policy
	var afterAssignments []app.AccountRole
	require.NoError(s.T(), db.Model(&app.Role{}).Unscoped().Order("id").Scan(&afterRoles).Error)
	require.NoError(s.T(), db.Model(&app.Policy{}).Unscoped().Order("id").Scan(&afterPolicies).Error)
	require.NoError(s.T(), db.Model(&app.AccountRole{}).Unscoped().Order("account_id, role_id").Scan(&afterAssignments).Error)
	require.Equal(s.T(), legacyRoles, afterRoles)
	require.Equal(s.T(), legacyPolicies, afterPolicies)
	require.Equal(s.T(), legacyAssignments, afterAssignments)
}

func (s *CreateOrgInviteTestSuite) TestReconcileRejectsNativeDrift() {
	for name, updates := range map[string]map[string]any{
		"metadata": {"title": "Acme divergent title"},
		"deleted":  {"deleted_at": 1},
		"managed":  {"managed": false},
	} {
		s.Run(name, func() {
			ctx := cctx.SetAccountContext(context.Background(), s.testAcc)
			ctx, org := s.service.Seeder.EnsureOrg(ctx, s.T())
			require.NoError(s.T(), s.service.AuthzClient.EnsureStandardRoles(ctx, org.ID))
			definition, err := s.service.AuthzClient.StandardRole(ctx, org.ID, roles.OrgAdmin)
			require.NoError(s.T(), err)
			db := s.service.DB.WithContext(ctx)
			require.NoError(s.T(), db.Session(&gorm.Session{SkipHooks: true}).Model(definition).Updates(updates).Error)
			var before app.RoleDefinition
			require.NoError(s.T(), db.Unscoped().Where(app.RoleDefinition{ID: definition.ID}).Take(&before).Error)
			count, err := reconcileOrgs(ctx, s.service.DB, []app.Org{*org})
			require.ErrorContains(s.T(), err, "explicit data migration")
			require.Zero(s.T(), count)
			var after app.RoleDefinition
			require.NoError(s.T(), db.Unscoped().Where(app.RoleDefinition{ID: definition.ID}).Take(&after).Error)
			require.Equal(s.T(), before, after)
		})
	}
}
