package ociregistry

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/distribution/distribution/v3/registry/api/errcode"
)

var errAlreadyPaused = errors.New("cleanup already running")

// gate blocks registry writes while paused. Reads always pass.
type gate struct {
	mu     sync.Mutex
	paused bool
	writes int
	idle   chan struct{}
}

func (g *gate) enter() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.paused {
		return false
	}
	g.writes++
	return true
}

func (g *gate) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.writes--
	if g.paused && g.writes == 0 {
		close(g.idle)
	}
}

// pause rejects new writes and waits for in-flight ones. It resumes on error.
func (g *gate) pause(ctx context.Context) error {
	g.mu.Lock()
	if g.paused {
		g.mu.Unlock()
		return errAlreadyPaused
	}
	g.paused = true
	idle := make(chan struct{})
	g.idle = idle
	if g.writes == 0 {
		close(idle)
	}
	g.mu.Unlock()

	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		g.resume()
		return ctx.Err()
	}
}

func (g *gate) resume() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.paused = false
}

func (g *gate) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		if !g.enter() {
			w.Header().Set("Retry-After", "5")
			_ = errcode.ServeJSON(w, errcode.ErrorCodeUnavailable.WithMessage("pushes are paused for cleanup"))
			return
		}
		defer g.leave()
		next.ServeHTTP(w, r)
	})
}
