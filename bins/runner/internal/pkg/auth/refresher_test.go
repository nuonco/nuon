package auth

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"

	runnerconfig "github.com/nuonco/nuon/pkg/runner/config"
	nuonrunner "github.com/nuonco/nuon/sdks/nuon-runner-go"
)

type recordingClient struct {
	nuonrunner.Client
	token string
}

func (c *recordingClient) SetAuthToken(token string) {
	c.token = token
}

func TestBoundSTSRefresh(t *testing.T) {
	t.Setenv("CLOUD_PROVIDER", "aws")
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("AWS_ACCESS_KEY_ID", "example")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "example")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/runner-auth/aws/sts" {
			t.Errorf("unexpected request to %s", req.URL.Path)
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"runner_id":"runner123","token":"renewed","expires_at":"2027-01-01T16:00:00Z"}`)
	}))
	defer server.Close()

	cfg := &runnerconfig.Config{RunnerAPIURL: server.URL, RunnerID: "runner123", RunnerAuthMethod: "sts-bound", RunnerAPIToken: "initial"}
	client := &recordingClient{}
	now := time.Now()
	r := NewRefresher(RefresherParams{
		Cfg: cfg, APIClient: client, Token: &Token{Value: "initial", ExpiresAt: now.Add(4 * time.Hour)},
		L: zap.NewNop(), LC: fxtest.NewLifecycle(t), Process: "install",
	})
	defer r.cancelFn()
	if delay := refreshDelay(now, r.expiresAt); delay != 2*time.Hour {
		t.Fatalf("refresh delay = %v", delay)
	}
	if err := r.refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if client.token != "renewed" || cfg.APIToken() != "renewed" || !r.expiresAt.Equal(time.Date(2027, 1, 1, 16, 0, 0, 0, time.UTC)) {
		t.Fatal("refresh did not update the client, config and expiration")
	}
}
