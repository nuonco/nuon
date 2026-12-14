package sso

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"time"
)

// vars for the tests
var (
	watchInterval = time.Minute
	maxUserIdle   = 5 * time.Minute
)

const (
	initialRetryInterval = 5 * time.Minute
	maxRetryInterval     = time.Hour
)

// Watch logs in again when the SSO token for profile expires, until ctx is
// done. Non-SSO profiles return immediately. Matches nuonctl's watcher: it
// waits for the user to be back at the machine before opening a browser, and
// backs off between failed logins.
func Watch(ctx context.Context, profile string) error {
	s, ok, err := resolveSession(profile)
	if err != nil || !ok {
		return err
	}

	fmt.Printf("watching AWS SSO session for profile %q, will log in again when it expires\n", s.profile)

	ticker := time.NewTicker(watchInterval)
	defer ticker.Stop()

	var (
		retryAfter time.Time
		backoff    = initialRetryInterval
		waiting    bool
	)

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}

		if s.valid(time.Now()) {
			retryAfter, backoff, waiting = time.Time{}, initialRetryInterval, false
			continue
		}

		if time.Now().Before(retryAfter) {
			continue
		}

		if idle, ok := userIdleFor(ctx); ok && idle > maxUserIdle {
			if !waiting {
				fmt.Println("aws sso session expired, waiting until you are back at the machine to log in")
				waiting = true
			}
			continue
		}
		waiting = false

		fmt.Println("aws sso session expired, logging in")
		loginErr := s.login(ctx)
		if ctx.Err() != nil {
			return nil
		}

		switch {
		case loginErr == nil && s.valid(time.Now()):
			fmt.Println("refreshed aws sso session, running containers pick it up without restarting")
			retryAfter, backoff = time.Time{}, initialRetryInterval
			continue
		case loginErr != nil:
			fmt.Printf("unable to refresh aws sso session: %s\n", loginErr)
		default:
			fmt.Println("aws sso login left no usable token")
		}

		// throttle from when the attempt finished, since a login can block on a browser
		retryAfter = time.Now().Add(backoff)
		fmt.Printf("retrying aws sso login in %s\n", backoff)
		backoff = min(backoff*2, maxRetryInterval)
	}
}

// indirected so tests don't shell out
var userIdleFor = darwinUserIdleFor

var hidIdleTimeRe = regexp.MustCompile(`"HIDIdleTime"\s*=\s*(\d+)`)

// darwinUserIdleFor reports how long the machine has gone without keyboard or
// mouse input. ok is false when it cannot tell, and callers should assume
// somebody is there.
func darwinUserIdleFor(ctx context.Context) (time.Duration, bool) {
	if runtime.GOOS != "darwin" {
		return 0, false
	}

	out, err := exec.CommandContext(ctx, "ioreg", "-c", "IOHIDSystem", "-d", "1", "-r", "-k", "HIDIdleTime").Output()
	if err != nil {
		return 0, false
	}

	match := hidIdleTimeRe.FindSubmatch(out)
	if match == nil {
		return 0, false
	}

	ns, err := strconv.ParseInt(string(match[1]), 10, 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(ns), true
}
