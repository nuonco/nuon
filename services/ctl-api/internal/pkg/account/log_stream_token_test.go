package account_test

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
)

func (s *DeleteServiceAccountTestSuite) TestLogStreamNativeAdoptionPreservesLegacyEvidence() {
	t := s.T()
	ctx := context.Background()

	creatorCtx, creator := s.deps.Seeder.EnsureAccount(ctx, t)
	org := s.deps.Seeder.CreateOrg(ctx, t)
	ids := s.standardRoleIDs(creatorCtx, org.ID)
	stream := &app.LogStream{ID: domains.NewLogStreamID(), OrgID: org.ID, CreatedByID: creator.ID, Open: true}
	require.NoError(t, s.deps.DB.WithContext(creatorCtx).Create(stream).Error)

	acct := s.deps.Seeder.CreateServiceAccount(ctx, t, stream.ID)
	role := &app.Role{
		OrgID: generics.NewNullString(org.ID), RoleType: app.RoleTypeLogStream, Version: app.RoleVersionV2,
		Policies: []app.Policy{{OrgID: generics.NewNullString(org.ID), Name: app.PolicyNameLogStream, Permissions: pgtype.Hstore{
			permissions.APIPermissionKey:                                     generics.ToPtr(string(permissions.APICtl)),
			permissions.Object(org.ID, permissions.KindLogStream, stream.ID): permissions.PermissionCreate.ToStrPtr(),
		}}},
	}
	require.NoError(t, s.deps.DB.WithContext(creatorCtx).Create(role).Error)
	require.NoError(t, s.deps.DB.WithContext(creatorCtx).Create(&app.AccountRole{
		OrgID: generics.NewNullString(org.ID), AccountID: acct.ID, RoleID: role.ID,
	}).Error)

	_, err := s.deps.Client.IssueLogStreamToken(ctx, org.ID, stream.ID, time.Hour)
	require.NoError(t, err)

	var binding app.ManagedServiceAccount
	require.NoError(t, s.deps.DB.Where(app.ManagedServiceAccount{AccountID: acct.ID}).Take(&binding).Error)
	require.Nil(t, binding.PrivateRoleID)
	var assignments []app.RoleBinding
	require.NoError(t, s.deps.DB.Where(app.RoleBinding{PrincipalID: acct.ID, OrgID: org.ID}).Find(&assignments).Error)
	require.Len(t, assignments, 1)
	assert.Equal(t, ids[roles.LogStream], assignments[0].RoleID)
	assert.Equal(t, permissions.KindLogStream, assignments[0].ScopeKind)
	assert.Equal(t, stream.ID, assignments[0].ScopeID)
	assert.Equal(t, app.BindingSourceSystem, assignments[0].Source)

	var policy app.Policy
	require.NoError(t, s.deps.DB.Where(app.Policy{RoleID: role.ID}).Take(&policy).Error)
	api := policy.Permissions[permissions.APIPermissionKey]
	require.NotNil(t, api)
	assert.Equal(t, string(permissions.APICtl), *api, "adoption must not change the role's API restriction")
}
