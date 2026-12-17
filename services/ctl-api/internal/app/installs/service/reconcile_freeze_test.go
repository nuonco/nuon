package service

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/syncstatus"
)

func (s *InstallsServiceTestSuite) TestReconcileFreezeLifecycle() {
	t := s.T()
	s.setOrgFeatures(app.OrgFeatureReconcile)
	install := s.createTestInstallWithActiveRunner()
	path := "/v1/installs/" + install.ID + "/reconcile"
	request := func(method, url string, body, dest any) {
		rr := s.makeRequest(method, url, body)
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), dest))
	}
	var initial InstallReconcile
	request(http.MethodGet, path, nil, &initial)
	require.NotNil(t, initial.Stack)
	require.NotEmpty(t, initial.Resources)
	freezes := path + "/freezes"
	create := map[string]any{"resource_id": initial.Stack.ID, "scope": "dependents", "reason": "Maintenance", "reminder": ""}
	create["expires_at"] = time.Now().Add(-time.Minute)
	require.Equal(t, http.StatusBadRequest, s.makeRequest(http.MethodPost, freezes, create).Code)
	create["expires_at"] = time.Now().Add(time.Hour)
	create["duration_minutes"] = 45
	require.Equal(t, http.StatusBadRequest, s.makeRequest(http.MethodPost, freezes, create).Code)
	delete(create, "expires_at")
	var created InstallReconcile
	request(http.MethodPost, freezes, create, &created)
	require.Len(t, created.Freezes, 1)
	hold := created.Freezes[0]
	require.WithinDuration(t, hold.CreatedAt.Add(45*time.Minute), *hold.ExpiresAt, time.Millisecond)
	require.Equal(t, s.testAcc.ID, hold.CreatedByID)
	require.Equal(t, http.StatusConflict, s.makeRequest(http.MethodPost, freezes, create).Code)
	var edited InstallReconcile
	request(http.MethodPost, freezes, map[string]any{"resource_id": initial.Stack.ID, "scope": "dependents", "freeze_id": hold.ID, "expected_edits": 0, "reason": "Extended maintenance", "reminder": "2027-02-01"}, &edited)
	var reloaded InstallReconcile
	request(http.MethodGet, path, nil, &reloaded)
	require.Equal(t, edited.Freezes, reloaded.Freezes)
	require.Len(t, reloaded.Freezes, 1)
	require.Equal(t, "Extended maintenance", reloaded.Freezes[0].Reason)
	require.Equal(t, []string{initial.Stack.ID}, reloaded.Resources[0].FrozenBy)
	release := map[string]any{"resource_id": initial.Stack.ID, "scope": "release", "freeze_id": hold.ID, "expected_edits": 0}
	require.Equal(t, http.StatusConflict, s.makeRequest(http.MethodPost, freezes, release).Code)
	release["expected_edits"] = 1
	var released InstallReconcile
	request(http.MethodPost, freezes, release, &released)
	require.Empty(t, released.Freezes)
	require.Empty(t, released.Resources[0].FrozenBy)
	var history syncstatus.FreezeHistory
	request(http.MethodGet, freezes+"?before=", nil, &history)
	require.Len(t, history.Freezes, 1)
	require.Equal(t, hold.ID, history.Freezes[0].ID)
	require.Equal(t, s.testAcc.ID, history.Freezes[0].ReleasedByID)
	require.Len(t, history.Freezes[0].Revisions, 2)
	require.NotNil(t, history.Freezes[0].Revisions[0].ExpiresAt)
	require.Nil(t, history.Freezes[0].Revisions[1].ExpiresAt)
	require.Equal(t, "Maintenance", history.Freezes[0].Revisions[0].Reason)
	require.Equal(t, "2027-02-01", history.Freezes[0].Revisions[1].Reminder)
}
