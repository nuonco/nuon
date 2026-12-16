package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/dashboard-ui/server/internal"
)

func TestAWSMarketplaceStreamListingEscapesAppIDAndClosesOnNotFound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var paths []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath()+"?"+r.URL.RawQuery)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer api.Close()

	e := gin.New()
	h := NewAWSMarketplaceHandler(&internal.Config{APIUrl: api.URL}, zap.NewNop())
	if err := h.RegisterRoutes(e); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/orgs/org-1/apps/app-1%3Fx=1/aws-marketplace/listing/sse", nil)
	req.AddCookie(&http.Cookie{Name: authCookie, Value: "session-token"})
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)

	if len(paths) != 1 {
		t.Fatalf("upstream calls = %d, want 1: %v", len(paths), paths)
	}
	if want := "/v1/apps/app-1%3Fx=1/aws-marketplace/listing?"; paths[0] != want {
		t.Errorf("upstream path = %q, want %q", paths[0], want)
	}
	if body := w.Body.String(); !strings.Contains(body, "event: closed\ndata: true") {
		t.Errorf("stream did not close on 404\nbody:\n%s", body)
	}
}

func TestAWSMarketplaceAPIErrorCode(t *testing.T) {
	for _, code := range []int{http.StatusForbidden, http.StatusNotFound} {
		if !sseTerminalStatus(&awsMarketplaceAPIError{code: code}) {
			t.Errorf("status %d should end the stream", code)
		}
	}
	if sseTerminalStatus(&awsMarketplaceAPIError{code: http.StatusBadGateway}) {
		t.Error("502 should retry")
	}
}
