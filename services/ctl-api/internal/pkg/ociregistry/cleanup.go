package ociregistry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/distribution/distribution/v3"
	"github.com/distribution/distribution/v3/configuration"
	"github.com/distribution/distribution/v3/registry/storage"
	"github.com/distribution/distribution/v3/registry/storage/driver"
	"github.com/distribution/distribution/v3/registry/storage/driver/factory"
	"go.uber.org/zap"
)

type cleaner struct {
	l            *zap.Logger
	gate         *gate
	driver       driver.StorageDriver
	registry     distribution.Namespace
	drainTimeout time.Duration
}

type cleanupResult struct {
	DrainMS   int64  `json:"drain_ms"`
	CleanupMS int64  `json:"cleanup_ms"`
	Error     string `json:"error,omitempty"`
}

func newCleaner(ctx context.Context, l *zap.Logger, cfg *configuration.Configuration, g *gate, drainTimeout time.Duration) (*cleaner, error) {
	d, err := factory.Create(ctx, cfg.Storage.Type(), cfg.Storage.Parameters())
	if err != nil {
		return nil, fmt.Errorf("unable to create storage driver: %w", err)
	}
	reg, err := storage.NewRegistry(ctx, d)
	if err != nil {
		return nil, fmt.Errorf("unable to open registry storage: %w", err)
	}
	return &cleaner{l: l, gate: g, driver: d, registry: reg, drainTimeout: drainTimeout}, nil
}

func (c *cleaner) clean(ctx context.Context) (cleanupResult, error) {
	var res cleanupResult

	drainCtx, cancel := context.WithTimeout(ctx, c.drainTimeout)
	defer cancel()
	start := time.Now()
	err := c.gate.pause(drainCtx)
	res.DrainMS = time.Since(start).Milliseconds()
	if err != nil {
		return res, fmt.Errorf("unable to pause pushes: %w", err)
	}
	defer c.gate.resume()

	start = time.Now()
	err = storage.MarkAndSweep(ctx, c.driver, c.registry, storage.GCOpts{})
	res.CleanupMS = time.Since(start).Milliseconds()
	if err != nil {
		return res, fmt.Errorf("unable to clean up storage: %w", err)
	}
	return res, nil
}

func (c *cleaner) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	res, err := c.clean(context.WithoutCancel(r.Context()))

	status := http.StatusOK
	switch {
	case errors.Is(err, errAlreadyPaused):
		status = http.StatusConflict
	case errors.Is(err, context.DeadlineExceeded):
		status = http.StatusGatewayTimeout
	case err != nil:
		status = http.StatusInternalServerError
	}
	if err != nil {
		res.Error = err.Error()
		c.l.Error("cleanup failed", zap.Error(err))
	} else {
		c.l.Info("cleanup finished", zap.Int64("drain_ms", res.DrainMS), zap.Int64("cleanup_ms", res.CleanupMS))
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(res)
}
