package controlplane

import (
	"context"
	"fmt"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	egressProbeTimeout  = time.Second
	egressProbeInterval = 500 * time.Millisecond
	egressSettleTimeout = 30 * time.Second
	instanceMetadata    = "169.254.169.254:80"
)

func RequireRestrictedEgress(ctx context.Context) error {
	targets := []string{instanceMetadata}
	if host := os.Getenv("KUBERNETES_SERVICE_HOST"); host != "" {
		port := os.Getenv("KUBERNETES_SERVICE_PORT")
		if port == "" {
			port = "443"
		}
		targets = append(targets, net.JoinHostPort(host, port))
	}
	return waitForRestrictedEgress(ctx, targets, egressSettleTimeout, egressProbeInterval, egressProbeTimeout)
}

func waitForRestrictedEgress(ctx context.Context, targets []string, settle, interval, timeout time.Duration) error {
	deadline := time.Now().Add(settle)
	for {
		reachable := probeEgress(ctx, targets, timeout)
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(reachable) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("refusing to run the build: the executor can still reach %s after %s, so egress is not restricted", strings.Join(reachable, ", "), settle)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

func probeEgress(ctx context.Context, targets []string, timeout time.Duration) []string {
	var (
		mu        sync.Mutex
		wg        sync.WaitGroup
		reachable []string
	)
	for _, target := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dialer := net.Dialer{Timeout: timeout}
			conn, err := dialer.DialContext(ctx, "tcp", target)
			if err != nil {
				return
			}
			conn.Close()
			mu.Lock()
			reachable = append(reachable, target)
			mu.Unlock()
		}()
	}
	wg.Wait()
	sort.Strings(reachable)
	return reachable
}
