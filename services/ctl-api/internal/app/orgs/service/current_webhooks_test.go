package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/interests"
)

func (s *OrgsTestSuite) TestNativeOrgWebhooks() {
	router := orgBearerRouter(s.T(), s.service.OrgsService)
	for name, tc := range map[string]struct {
		op      permissions.OperationID
		method  string
		foreign bool
		status  int
	}{
		"read":                 {permissions.OrgWebhooksRead, http.MethodGet, false, http.StatusOK},
		"create":               {permissions.OrgWebhookCreate, http.MethodPost, false, http.StatusCreated},
		"update":               {permissions.OrgWebhookUpdate, http.MethodPatch, false, http.StatusOK},
		"delete":               {permissions.OrgWebhookDelete, http.MethodDelete, false, http.StatusNoContent},
		"create cannot read":   {permissions.OrgWebhookCreate, http.MethodGet, false, http.StatusForbidden},
		"read cannot create":   {permissions.OrgWebhooksRead, http.MethodPost, false, http.StatusForbidden},
		"read cannot update":   {permissions.OrgWebhooksRead, http.MethodPatch, false, http.StatusForbidden},
		"update cannot delete": {permissions.OrgWebhookUpdate, http.MethodDelete, false, http.StatusForbidden},
		"foreign update":       {permissions.OrgWebhookUpdate, http.MethodPatch, true, http.StatusNotFound},
		"foreign delete":       {permissions.OrgWebhookDelete, http.MethodDelete, true, http.StatusNotFound},
	} {
		s.Run(name, func() {
			t := s.T()
			ctx, caller := s.service.Seeder.EnsureAccount(t.Context(), t)
			ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
			_, other := s.service.Seeder.EnsureOrg(ctx, t)
			role := app.RoleDefinition{OrgID: org.ID, Title: "Acme webhook capability", Description: "One webhook capability",
				Permissions: []permissions.PermissionRef{tc.op.Ref()}, Scopes: []permissions.ResourceKind{permissions.KindOrg}}
			require.NoError(t, s.service.DB.WithContext(ctx).Create(&role).Error)
			require.NoError(t, s.service.DB.WithContext(ctx).Create(&app.RoleBinding{OrgID: org.ID, PrincipalType: app.BindingPrincipalAccount,
				PrincipalID: caller.ID, RoleID: role.ID, ScopeKind: permissions.KindOrg, ScopeID: org.ID, Source: app.BindingSourceCustomer}).Error)
			own := app.Webhook{OrgID: org.ID, WebhookURL: "https://example.com/existing", WebhookSecret: "acme-original-secret", Interests: interests.AllEvents()}
			foreign := app.Webhook{OrgID: other.ID, WebhookURL: "https://example.com/foreign", WebhookSecret: "acme-foreign-secret", Interests: interests.AllEvents()}
			require.NoError(t, s.service.DB.WithContext(ctx).Create(&own).Error)
			require.NoError(t, s.service.DB.WithContext(ctx).Create(&foreign).Error)
			target := own
			if tc.foreign {
				target = foreign
			}
			path := "/v1/orgs/current/webhooks"
			if tc.method == http.MethodPatch || tc.method == http.MethodDelete {
				path += "/" + target.ID
			}
			body := `{"webhook_url":"https://93.184.216.34/new","webhook_secret":"acme-new-secret"}`
			if tc.method == http.MethodPatch {
				body = `{"webhook_secret":"acme-rotated-secret","interests":{"all_events":true}}`
			}
			token := s.service.Seeder.CreateToken(ctx, t, caller, time.Now().Add(time.Hour))
			req := httptest.NewRequest(tc.method, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+token.Token)
			req.Header.Set("X-Nuon-Org-ID", org.ID)
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())
			require.NotContains(t, rr.Body.String(), "webhook_secret")
			require.NotContains(t, rr.Body.String(), "acme-original-secret")
			require.NotContains(t, rr.Body.String(), "acme-new-secret")
			require.NotContains(t, rr.Body.String(), "acme-rotated-secret")
			require.NotContains(t, rr.Body.String(), "acme-foreign-secret")
			var stored, untouched app.Webhook
			require.NoError(t, s.service.DB.Unscoped().Where(app.Webhook{ID: own.ID}).Take(&stored).Error)
			require.NoError(t, s.service.DB.Where(app.Webhook{ID: foreign.ID}).Take(&untouched).Error)
			require.Equal(t, foreign.WebhookSecret, untouched.WebhookSecret)
			require.Equal(t, foreign.Interests, untouched.Interests)
			if tc.status == http.StatusOK && tc.method == http.MethodPatch {
				require.Equal(t, "acme-rotated-secret", stored.WebhookSecret)
			} else {
				require.Equal(t, own.WebhookSecret, stored.WebhookSecret)
			}
			require.Equal(t, tc.status == http.StatusNoContent, stored.DeletedAt != 0)
			var rows []app.Webhook
			require.NoError(t, s.service.DB.Where(app.Webhook{OrgID: org.ID}).Find(&rows).Error)
			wantRows := 1
			if tc.status == http.StatusCreated {
				wantRows = 2
			}
			if tc.status == http.StatusNoContent {
				wantRows = 0
			}
			require.Len(t, rows, wantRows)
			if tc.status == http.StatusOK && tc.method == http.MethodGet {
				var got []CurrentOrgWebhookResponse
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
				require.Len(t, got, 1)
				require.Equal(t, own.ID, got[0].ID)
				require.True(t, got[0].HasSecret)
			}
			if tc.status == http.StatusCreated {
				var got CurrentOrgWebhookResponse
				require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
				require.Equal(t, org.ID, got.OrgID)
				require.True(t, got.HasSecret)
				var created app.Webhook
				require.NoError(t, s.service.DB.Where(app.Webhook{ID: got.ID, OrgID: org.ID}).Take(&created).Error)
				require.Equal(t, "acme-new-secret", created.WebhookSecret)
				require.Equal(t, interests.AllEvents(), created.Interests)
			}
		})
	}
}
