package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/tests"
)

// TestSlackInnerEventChannelParse covers Slack's polymorphic `channel`
// shape: object for channel_rename, bare string for channel_archive /
// channel_left. Both must round-trip through the same field reliably.
func TestSlackInnerEventChannelParse(t *testing.T) {
	cases := []struct {
		name     string
		jsonBody string
		wantID   string
		wantName string
	}{
		{
			name:     "channel_rename object shape",
			jsonBody: `{"type":"channel_rename","channel":{"id":"C1","name":"new-name","created":123}}`,
			wantID:   "C1",
			wantName: "new-name",
		},
		{
			name:     "channel_archive bare string",
			jsonBody: `{"type":"channel_archive","channel":"C2","user":"U1"}`,
			wantID:   "C2",
			wantName: "",
		},
		{
			name:     "channel_left bare string",
			jsonBody: `{"type":"channel_left","channel":"C3"}`,
			wantID:   "C3",
		},
		{
			name:     "member_joined_channel bare string",
			jsonBody: `{"type":"member_joined_channel","channel":"C4","user":"UBOT"}`,
			wantID:   "C4",
		},
		{
			name:     "missing channel returns empty",
			jsonBody: `{"type":"channel_rename"}`,
			wantID:   "",
		},
		{
			name:     "garbage channel field returns empty",
			jsonBody: `{"type":"channel_rename","channel":42}`,
			wantID:   "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var ev slackInnerEvent
			if err := json.Unmarshal([]byte(tc.jsonBody), &ev); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			ref := ev.parseChannelRef()
			if ref.ID != tc.wantID {
				t.Fatalf("id: got %q want %q", ref.ID, tc.wantID)
			}
			if ref.Name != tc.wantName {
				t.Fatalf("name: got %q want %q", ref.Name, tc.wantName)
			}
			if got := ev.channelIDFromEvent(); got != tc.wantID {
				t.Fatalf("channelIDFromEvent: got %q want %q", got, tc.wantID)
			}
		})
	}
}

// TestSlackInnerEventUserParse confirms the `user` field decodes off
// member_joined_channel events — it's how we tell our bot's own join apart
// from a human teammate joining (welcomeChannelOnBotJoin compares it to
// SlackInstallation.BotUserID).
func TestSlackInnerEventUserParse(t *testing.T) {
	var ev slackInnerEvent
	body := `{"type":"member_joined_channel","channel":"C4","user":"UBOT"}`
	if err := json.Unmarshal([]byte(body), &ev); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if ev.User != "UBOT" {
		t.Fatalf("user: got %q want %q", ev.User, "UBOT")
	}
}

func (s *SlackServiceTestSuite) TestSignedEventsAdmission() {
	for name, valid := range map[string]bool{"valid signature without bearer": true, "wrong signature": false} {
		s.Run(name, func() {
			t := s.T()
			router := tests.NewTestRouter(tests.RouterOptions{L: s.deps.L, DB: s.deps.DB})
			require.NoError(t, s.svc.RegisterSlackRoutes(router))
			body := `{"type":"url_verification","challenge":"acme-challenge"}`
			ts := strconv.FormatInt(time.Now().Unix(), 10)
			secret := s.svc.cfg.SlackSigningSecret
			if !valid {
				secret = "wrong-secret"
			}
			mac := hmac.New(sha256.New, []byte(secret))
			_, err := mac.Write([]byte("v0:" + ts + ":" + body))
			require.NoError(t, err)
			req := httptest.NewRequest(http.MethodPost, "/slack/events", strings.NewReader(body))
			req.Header.Set("X-Slack-Request-Timestamp", ts)
			req.Header.Set("X-Slack-Signature", "v0="+hex.EncodeToString(mac.Sum(nil)))
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			if valid {
				require.Equal(t, http.StatusOK, rr.Code)
				require.JSONEq(t, `{"challenge":"acme-challenge"}`, rr.Body.String())
			} else {
				require.Equal(t, http.StatusUnauthorized, rr.Code)
				require.NotContains(t, rr.Body.String(), "acme-challenge")
			}
		})
	}
}
