package service

import (
	"context"
	"net/http"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

func (s *AdminDeleteOrgTestSuite) TestAdminForgetTombstonesNativeBindings() {
	ctx := cctx.SetOrgIDContext(cctx.SetAccountContext(context.Background(), s.testAcc), s.testOrg.ID)
	require.NoError(s.T(), s.orgsService.authzClient.EnsureStandardRoles(ctx, s.testOrg.ID))
	require.NoError(s.T(), s.orgsService.acctClient.AddOrgRole(ctx, s.testOrg.ID, s.testAcc.ID, app.RoleTypeOrgAdmin))
	_, err := s.orgsService.acctClient.CreateOrgServiceAccount(ctx, s.testOrg.ID, domains.NewAccountID(), "acme", app.RoleTypeOrgReadOnly)
	require.NoError(s.T(), err)
	foreignCtx, foreign := s.service.Seeder.EnsureOrg(ctx, s.T())
	require.NoError(s.T(), s.orgsService.authzClient.EnsureStandardRoles(foreignCtx, foreign.ID))
	require.NoError(s.T(), s.orgsService.acctClient.AddOrgRole(foreignCtx, foreign.ID, s.testAcc.ID, app.RoleTypeOrgReadOnly))
	var before []app.RoleBinding
	require.NoError(s.T(), s.service.DB.Where(app.RoleBinding{OrgID: s.testOrg.ID}).Find(&before).Error)
	require.Len(s.T(), before, 2)
	rr := s.makeRequest(http.MethodPost, "/v1/orgs/"+s.testOrg.ID+"/admin-forget", AdminForgetOrgRequest{})
	s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	require.Equal(s.T(), http.StatusAccepted, rr.Code)
	for _, binding := range before {
		var stored app.RoleBinding
		require.NoError(s.T(), s.service.DB.Unscoped().Where(app.RoleBinding{ID: binding.ID}).Take(&stored).Error)
		require.NotZero(s.T(), stored.DeletedAt)
	}
	var count int64
	require.NoError(s.T(), s.service.DB.Model(&app.RoleBinding{}).Where(app.RoleBinding{OrgID: foreign.ID}).Count(&count).Error)
	require.EqualValues(s.T(), 1, count)
	require.NoError(s.T(), s.service.DB.Unscoped().Model(&app.Org{}).Where(app.Org{ID: s.testOrg.ID}).UpdateColumn("deleted_at", 0).Error)
	grants, err := s.orgsService.authzClient.LoadBindingGrants(ctx, s.testOrg.ID, s.testAcc.ID)
	require.NoError(s.T(), err)
	require.Empty(s.T(), grants)
}
