package cmd

import (
	"testing"

	"github.com/nuonco/nuon/bins/nuon-local/internal/config"
)

func TestTargetImageTag(t *testing.T) {
	origVersion := Version
	origFlag := flagVersion
	t.Cleanup(func() {
		Version = origVersion
		flagVersion = origFlag
	})

	t.Run("development defaults to main", func(t *testing.T) {
		Version = "development"
		flagVersion = ""
		t.Setenv(config.EnvImageVersion, "")
		if got := targetImageTag(); got != "main" {
			t.Fatalf("got %q, want %q", got, "main")
		}
	})

	t.Run("release uses pinned version", func(t *testing.T) {
		Version = "0.19.1319"
		flagVersion = ""
		t.Setenv(config.EnvImageVersion, "")
		if got := targetImageTag(); got != "0.19.1319" {
			t.Fatalf("got %q, want %q", got, "0.19.1319")
		}
	})

	t.Run("env var overrides version", func(t *testing.T) {
		Version = "development"
		flagVersion = ""
		t.Setenv(config.EnvImageVersion, "0.19.1319")
		if got := targetImageTag(); got != "0.19.1319" {
			t.Fatalf("got %q, want %q", got, "0.19.1319")
		}
	})

	t.Run("flag overrides env var and version", func(t *testing.T) {
		Version = "0.19.1318"
		flagVersion = "0.19.1319"
		t.Setenv(config.EnvImageVersion, "0.19.1317")
		if got := targetImageTag(); got != "0.19.1319" {
			t.Fatalf("got %q, want %q", got, "0.19.1319")
		}
	})
}
