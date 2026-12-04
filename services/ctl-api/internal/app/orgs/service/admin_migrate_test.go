package service

import (
	"net/http"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
)

func (s *RestartOrgTestSuite) TestMigrateInitializesNativeDefinitionsOnly() {
	db := s.service.DB
	for range 2 {
		rr := s.makeRequest(http.MethodPost, "/v1/orgs/"+s.testOrg.ID+"/admin-migrate", AdminMigrateOrg{})
		require.Equal(s.T(), http.StatusCreated, rr.Code, rr.Body.String())
		var definitions []app.RoleDefinition
		require.NoError(s.T(), db.Where(app.RoleDefinition{OrgID: s.testOrg.ID}).Find(&definitions).Error)
		require.Len(s.T(), definitions, len(roles.Definitions()))
		var org app.Org
		require.NoError(s.T(), db.First(&org, "id = ?", s.testOrg.ID).Error)
		require.Equal(s.T(), app.OrgTypeDefault, org.OrgType)
	}
	for _, model := range []any{&app.Role{}, &app.Policy{}, &app.AccountRole{}, &app.RoleBinding{}} {
		var count int64
		require.NoError(s.T(), db.Unscoped().Model(model).Where("org_id = ?", s.testOrg.ID).Count(&count).Error)
		require.Zero(s.T(), count)
	}
}
