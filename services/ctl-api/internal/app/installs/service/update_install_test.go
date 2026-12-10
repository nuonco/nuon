package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/generics"
	"github.com/nuonco/nuon/services/ctl-api/tests"
)

func (s *InstallsServiceTestSuite) TestUpdateInstallName() {
	install := s.createTestInstall()

	body := map[string]interface{}{
		"name": "updated-name",
	}

	path := fmt.Sprintf("/v1/installs/%s", install.ID)
	rr := s.makeRequest(http.MethodPatch, path, body)
	if rr.Code != http.StatusOK {
		s.T().Logf("Status: %d, Body: %s", rr.Code, rr.Body.String())
	}
	require.Equal(s.T(), http.StatusOK, rr.Code)

	var resp app.Install
	require.NoError(s.T(), json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(s.T(), "updated-name", resp.Name)

	var signalTypes []string
	for _, c := range tests.GetQueueSignals(s.T(), s.deps.DB) {
		signalTypes = append(signalTypes, string(c.Type))
	}
	assert.ElementsMatch(s.T(), []string{"updated", "appconfig-updated"}, signalTypes)
}

func (s *InstallsServiceTestSuite) TestUpdateInstallNotFound() {
	body := map[string]interface{}{
		"name": "updated-name",
	}

	rr := s.makeRequest(http.MethodPatch, "/v1/installs/ins_nonexistent_00000000", body)
	require.Equal(s.T(), http.StatusNotFound, rr.Code)
}

func (s *InstallsServiceTestSuite) TestUpdateInstallApprovalOption() {
	install := s.createTestInstall()

	body := map[string]interface{}{
		"install_config": map[string]interface{}{
			"approval_option": app.InstallApprovalOptionApproveAll,
		},
	}
	rr := s.makeRequest(http.MethodPatch, fmt.Sprintf("/v1/installs/%s", install.ID), body)
	require.Equal(s.T(), http.StatusOK, rr.Code, "body: %s", rr.Body.String())

	var cfg app.InstallConfig
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).
		Where(app.InstallConfig{InstallID: install.ID}).
		Order("created_at DESC").
		First(&cfg).Error)
	assert.Equal(s.T(), app.InstallApprovalOptionApproveAll, cfg.ApprovalOption)
	assert.Equal(s.T(), s.testOrg.ID, cfg.OrgID)
}

// TestUpdateInstallForeignOrgDenied exercises the handler without the installauth
// middleware (tests.NewTestRouter does not mount it), so the handler itself must
// refuse to touch an install owned by another org.
func (s *InstallsServiceTestSuite) TestUpdateInstallForeignOrgDenied() {
	victim := s.createTestInstall()

	ctx2, acc2 := s.deps.Seeder.EnsureAccount(context.Background(), s.T())
	ctx2, org2 := s.deps.Seeder.EnsureOrg(ctx2, s.T())
	seedOrgQueues(s.T(), s.deps.DB, org2)
	app2 := s.deps.Seeder.CreateApp(ctx2, s.T())
	s.deps.Seeder.CreateAppConfig(ctx2, s.T(), app2.ID)
	own := s.deps.Seeder.CreateInstall(ctx2, s.T(), app2)
	seedInstallQueues(s.T(), s.deps.DB, own)

	router2 := tests.NewTestRouter(tests.RouterOptions{
		L:       s.deps.L,
		DB:      s.deps.DB,
		TestOrg: org2,
		TestAcc: acc2,
	})
	router2.PATCH("/v1/installs/:install_id", s.installsService.UpdateInstall)

	body := map[string]interface{}{
		"name": "pwned",
		"install_config": map[string]interface{}{
			"approval_option": app.InstallApprovalOptionApproveAll,
		},
	}

	// positive control: org2 can update its own install, so RBAC is not what denies below
	rr := patchVia(s, router2, fmt.Sprintf("/v1/installs/%s", own.ID), body)
	require.Equal(s.T(), http.StatusOK, rr.Code, "body: %s", rr.Body.String())
	tests.ClearQueueSignals(s.T(), s.deps.DB)

	rr = patchVia(s, router2, fmt.Sprintf("/v1/installs/%s", victim.ID), body)
	require.Equal(s.T(), http.StatusNotFound, rr.Code, "body: %s", rr.Body.String())
	assert.NotContains(s.T(), rr.Body.String(), victim.Name)

	var after app.Install
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Where(app.Install{ID: victim.ID}).First(&after).Error)
	assert.Equal(s.T(), victim.Name, after.Name)

	var cfgCount int64
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.InstallConfig{}).
		Where(app.InstallConfig{InstallID: victim.ID}).Count(&cfgCount).Error)
	assert.Zero(s.T(), cfgCount, "foreign org wrote an install config for the victim install")

	assert.Empty(s.T(), tests.GetQueueSignals(s.T(), s.deps.DB))
}

// TestUpdateInstallForeignConfigRowNotRewritten guards the upsert itself: even if a
// config row for the install is owned by another org, it must not be rewritten.
func (s *InstallsServiceTestSuite) TestUpdateInstallForeignConfigRowNotRewritten() {
	install := s.createTestInstall()

	ctx2, _ := s.deps.Seeder.EnsureAccount(context.Background(), s.T())
	_, org2 := s.deps.Seeder.EnsureOrg(ctx2, s.T())

	foreign := app.InstallConfig{
		InstallID:      install.ID,
		ApprovalOption: app.InstallApprovalOptionPrompt,
	}
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Create(&foreign).Error)
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&foreign).
		UpdateColumn("org_id", org2.ID).Error)

	body := map[string]interface{}{
		"install_config": map[string]interface{}{
			"approval_option": app.InstallApprovalOptionApproveAll,
		},
	}
	rr := s.makeRequest(http.MethodPatch, fmt.Sprintf("/v1/installs/%s", install.ID), body)
	require.Equal(s.T(), http.StatusNotFound, rr.Code, "body: %s", rr.Body.String())

	var cfg app.InstallConfig
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Where(app.InstallConfig{ID: foreign.ID}).First(&cfg).Error)
	assert.Equal(s.T(), app.InstallApprovalOptionPrompt, cfg.ApprovalOption)
}

func (s *InstallsServiceTestSuite) seedInstallMetadata(install *app.Install, metadata map[string]string) {
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Model(&app.Install{}).
		Where(app.Install{ID: install.ID}).
		Update("metadata", generics.ToHstore(metadata)).Error)
}

func (s *InstallsServiceTestSuite) loadInstallMetadata(installID string) pgtype.Hstore {
	var after app.Install
	require.NoError(s.T(), s.deps.DB.WithContext(s.ctx).Where(app.Install{ID: installID}).First(&after).Error)
	return after.Metadata
}

func (s *InstallsServiceTestSuite) TestUpdateInstall_MergesMetadata() {
	install := s.createTestInstall()
	s.seedInstallMetadata(install, map[string]string{
		"managed_by":          "nuon/dashboard",
		"previous_managed_by": "nuon/cli/install-config",
	})

	body := map[string]interface{}{
		"metadata": map[string]interface{}{
			"managed_by": "nuon/git/install-config",
		},
	}
	rr := s.makeRequest(http.MethodPatch, fmt.Sprintf("/v1/installs/%s", install.ID), body)
	require.Equal(s.T(), http.StatusOK, rr.Code, "body: %s", rr.Body.String())

	md := s.loadInstallMetadata(install.ID)
	assert.Equal(s.T(), "nuon/git/install-config", generics.HstoreValue(md, "managed_by"))
	assert.Equal(s.T(), "nuon/cli/install-config", generics.HstoreValue(md, "previous_managed_by"), "PATCH with only managed_by must keep previous_managed_by")
}

func (s *InstallsServiceTestSuite) TestUpdateInstall_SetsPreviousManagedBy() {
	install := s.createTestInstall()
	s.seedInstallMetadata(install, map[string]string{
		"managed_by": "nuon/git/install-config",
	})

	body := map[string]interface{}{
		"metadata": map[string]interface{}{
			"managed_by":          "nuon/git/install-config",
			"previous_managed_by": "nuon/dashboard",
		},
	}
	rr := s.makeRequest(http.MethodPatch, fmt.Sprintf("/v1/installs/%s", install.ID), body)
	require.Equal(s.T(), http.StatusOK, rr.Code, "body: %s", rr.Body.String())

	md := s.loadInstallMetadata(install.ID)
	assert.Equal(s.T(), "nuon/dashboard", generics.HstoreValue(md, "previous_managed_by"))
	assert.Equal(s.T(), "nuon/git/install-config", generics.HstoreValue(md, "managed_by"))
}

func (s *InstallsServiceTestSuite) TestUpdateInstall_EmptyPreviousManagedByDeletesKey() {
	install := s.createTestInstall()
	s.seedInstallMetadata(install, map[string]string{
		"managed_by":          "nuon/git/install-config",
		"previous_managed_by": "nuon/dashboard",
		"team":                "platform",
	})

	body := map[string]interface{}{
		"metadata": map[string]interface{}{
			"managed_by":          "nuon/git/install-config",
			"previous_managed_by": "",
		},
	}
	rr := s.makeRequest(http.MethodPatch, fmt.Sprintf("/v1/installs/%s", install.ID), body)
	require.Equal(s.T(), http.StatusOK, rr.Code, "body: %s", rr.Body.String())

	md := s.loadInstallMetadata(install.ID)
	_, ok := md["previous_managed_by"]
	assert.False(s.T(), ok, "empty previous_managed_by must delete the key")
	assert.Equal(s.T(), "platform", generics.HstoreValue(md, "team"), "other keys must be untouched")
	assert.Equal(s.T(), "nuon/git/install-config", generics.HstoreValue(md, "managed_by"))
}

func patchVia(s *InstallsServiceTestSuite, router *gin.Engine, path string, body interface{}) *httptest.ResponseRecorder {
	b, err := json.Marshal(body)
	require.NoError(s.T(), err)
	req, err := http.NewRequest(http.MethodPatch, path, bytes.NewBuffer(b))
	require.NoError(s.T(), err)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	return rr
}

func (s *InstallsServiceTestSuite) TestUpdateInstall_EmptyManagedByKeepsExisting() {
	install := s.createTestInstall()
	s.seedInstallMetadata(install, map[string]string{
		"managed_by":          "nuon/cli/install-config",
		"previous_managed_by": "x",
	})

	body := map[string]interface{}{
		"metadata": map[string]interface{}{
			"managed_by": "",
		},
	}
	rr := s.makeRequest(http.MethodPatch, fmt.Sprintf("/v1/installs/%s", install.ID), body)
	require.Equal(s.T(), http.StatusOK, rr.Code, "body: %s", rr.Body.String())

	md := s.loadInstallMetadata(install.ID)
	assert.Equal(s.T(), "nuon/cli/install-config", generics.HstoreValue(md, "managed_by"), "empty managed_by must not overwrite the existing value")
	assert.Equal(s.T(), "x", generics.HstoreValue(md, "previous_managed_by"), "empty managed_by must not touch previous_managed_by")
}
