package ociregistry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func serve(h http.Handler, method string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, "/v2/acme/app/blobs/uploads/", nil))
	return w
}

func TestGateMiddlewareWhilePaused(t *testing.T) {
	g := &gate{}
	h := g.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) }))
	require.NoError(t, g.pause(context.Background()))
	t.Cleanup(g.resume)

	tests := map[string]struct {
		method string
		want   int
	}{
		"get passes":    {method: http.MethodGet, want: http.StatusAccepted},
		"head passes":   {method: http.MethodHead, want: http.StatusAccepted},
		"post paused":   {method: http.MethodPost, want: http.StatusServiceUnavailable},
		"put paused":    {method: http.MethodPut, want: http.StatusServiceUnavailable},
		"patch paused":  {method: http.MethodPatch, want: http.StatusServiceUnavailable},
		"delete paused": {method: http.MethodDelete, want: http.StatusServiceUnavailable},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			w := serve(h, tc.method)
			require.Equal(t, tc.want, w.Code)
			if tc.want == http.StatusServiceUnavailable {
				require.Equal(t, "5", w.Header().Get("Retry-After"))
			}
		})
	}
}

func TestGatePause(t *testing.T) {
	tests := map[string]struct {
		inFlight   bool
		release    bool
		alreadyOn  bool
		timeout    time.Duration
		wantErr    error
		wantPaused bool
	}{
		"no writes in flight":      {timeout: time.Second, wantPaused: true},
		"waits for a write to end": {inFlight: true, release: true, timeout: time.Second, wantPaused: true},
		"gives up and resumes":     {inFlight: true, timeout: 50 * time.Millisecond, wantErr: context.DeadlineExceeded},
		"second pause is refused":  {alreadyOn: true, timeout: time.Second, wantErr: errAlreadyPaused, wantPaused: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			g := &gate{}
			if tc.alreadyOn {
				require.NoError(t, g.pause(context.Background()))
			}
			if tc.inFlight {
				require.True(t, g.enter())
			}

			ctx, cancel := context.WithTimeout(context.Background(), tc.timeout)
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- g.pause(ctx) }()

			if tc.release {
				select {
				case err := <-done:
					t.Fatalf("pause returned before the write ended: %v", err)
				case <-time.After(50 * time.Millisecond):
				}
				g.leave()
			}

			err := <-done
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			if tc.inFlight && !tc.release {
				g.leave()
			}
			require.Equal(t, tc.wantPaused, !g.enter())
		})
	}
}
