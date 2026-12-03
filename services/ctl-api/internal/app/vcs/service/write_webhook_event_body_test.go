package service

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	githubevent "github.com/nuonco/nuon/services/ctl-api/internal/app/vcs/signals/github_event"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	queueclient "github.com/nuonco/nuon/services/ctl-api/internal/pkg/queue/client"
)

func TestReadBodyCapsWebhookPayload(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for name, tc := range map[string]struct {
		size          int
		contentLength int64
		wantErr       error
	}{
		"at the cap is read":                   {size: maxWebhookBody, contentLength: -1},
		"declared length over cap is rejected": {size: 1, contentLength: maxWebhookBody + 1, wantErr: errWebhookBodyTooLarge},
		"streamed body over cap is rejected":   {size: maxWebhookBody + 1, contentLength: -1, wantErr: errWebhookBodyTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(make([]byte, tc.size)))
			ctx.Request.ContentLength = tc.contentLength

			body, err := readBody(ctx)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Len(t, body, tc.size)
		})
	}
}

func TestWriteWebhookEventRejectsMissingSignatureBeforeLookup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader([]byte(`{}`)))
	ctx.Request.Header.Set("X-Hub-Signature-256", "00")

	// a nil db would panic if the handler reached the subscription lookup
	require.NotPanics(t, func() { (&service{}).WriteWebhookEvent(ctx) })
	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
}

func (s *VCSServiceTestSuite) TestPublicWebhookInstallationAuthority() {
	for name, validSignature := range map[string]bool{"valid signature": true, "wrong secret": false} {
		s.Run(name, func() {
			t := s.T()
			ctx, _ := s.service.Seeder.EnsureAccount(t.Context(), t)
			ctx, org := s.service.Seeder.EnsureOrg(ctx, t)
			_, other := s.service.Seeder.EnsureOrg(ctx, t)
			conns := []app.VCSConnection{
				{OrgID: org.ID, GithubInstallID: org.ID},
				{OrgID: other.ID, GithubInstallID: org.ID},
				{OrgID: other.ID, GithubInstallID: other.ID},
			}
			var queues []*app.Queue
			for i := range conns {
				require.NoError(t, s.service.DB.WithContext(ctx).Create(&conns[i]).Error)
				q, err := s.service.QueueClient.Create(cctx.SetOrgIDContext(ctx, conns[i].OrgID), &queueclient.CreateQueueRequest{
					OwnerID: conns[i].ID, OwnerType: "vcs_connections", Namespace: "vcs", Name: "vcs-connection-" + conns[i].ID,
				})
				require.NoError(t, err)
				queues = append(queues, q)
			}
			sub := app.VCSWebhookSubscription{OrgID: org.ID, VCSConnectionID: conns[0].ID, GithubInstallID: org.ID, WebhookSecret: "acme-secret"}
			require.NoError(t, s.service.DB.WithContext(ctx).Create(&sub).Error)
			body := []byte(`{"installation":{"id":"` + other.ID + `"}}`)
			secret := sub.WebhookSecret
			if !validSignature {
				secret = "wrong-secret"
			}
			mac := hmac.New(sha256.New, []byte(secret))
			_, err := mac.Write(body)
			require.NoError(t, err)
			req := httptest.NewRequest(http.MethodPost, "/v1/vcs/webhooks/"+sub.ID+"/events", bytes.NewReader(body))
			req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
			req.Header.Set("X-GitHub-Event", "push")
			req.Header.Set("X-Nuon-Org-ID", other.ID)
			rr := httptest.NewRecorder()
			s.bearerRouter(s.vcsService).ServeHTTP(rr, req)
			status := http.StatusUnauthorized
			if validSignature {
				status = http.StatusOK
			}
			require.Equal(t, status, rr.Code, rr.Body.String())
			var events []app.GithubEvent
			require.NoError(t, s.service.DB.Where(app.GithubEvent{GithubInstallID: org.ID}).Find(&events).Error)
			if validSignature {
				require.Len(t, events, 1)
				require.Contains(t, rr.Body.String(), events[0].ID)
			} else {
				require.Empty(t, events)
			}
			for i, conn := range conns {
				var deliveries []app.VCSConnectionEvent
				require.NoError(t, s.service.DB.Where(app.VCSConnectionEvent{VCSConnectionID: conn.ID}).Find(&deliveries).Error)
				var signals []app.QueueSignal
				require.NoError(t, s.service.DB.Where(app.QueueSignal{QueueID: queues[i].ID}).Find(&signals).Error)
				if !validSignature || i == 2 {
					require.Empty(t, deliveries)
					require.Empty(t, signals)
					continue
				}
				require.Len(t, deliveries, 1)
				require.Equal(t, events[0].ID, deliveries[0].GithubEventID)
				require.Equal(t, conn.OrgID, deliveries[0].OrgID)
				require.Len(t, signals, 1)
				require.Equal(t, conn.OrgID, *signals[0].OrgID)
				require.Equal(t, &githubevent.Signal{VCSConnectionEventID: deliveries[0].ID}, signals[0].Signal.Signal)
			}
		})
	}
}
