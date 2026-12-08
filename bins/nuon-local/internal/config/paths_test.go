package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvePathsOverrides(t *testing.T) {
	tmp := t.TempDir()
	composePath := filepath.Join(tmp, ComposeFileName)
	if err := os.WriteFile(composePath, []byte("services: {}\n"), 0o600); err != nil {
		t.Fatalf("write compose file: %v", err)
	}

	stateDir := filepath.Join(tmp, "state")
	paths, err := ResolvePaths(PathOptions{
		StateDir:    stateDir,
		ComposeFile: composePath,
	})
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}

	if paths.StateDir != stateDir {
		t.Errorf("StateDir = %q, want %q", paths.StateDir, stateDir)
	}
	if paths.EnvFile != filepath.Join(stateDir, ".env") {
		t.Errorf("EnvFile = %q", paths.EnvFile)
	}
	if paths.CLIConfig != filepath.Join(stateDir, "cli.yaml") {
		t.Errorf("CLIConfig = %q", paths.CLIConfig)
	}
	if paths.ComposeFile != composePath {
		t.Errorf("ComposeFile = %q, want %q", paths.ComposeFile, composePath)
	}
}

func TestResolvePathsFromEnv(t *testing.T) {
	tmp := t.TempDir()
	composePath := filepath.Join(tmp, ComposeFileName)
	if err := os.WriteFile(composePath, []byte("services: {}\n"), 0o600); err != nil {
		t.Fatalf("write compose file: %v", err)
	}

	t.Setenv(EnvStateDir, filepath.Join(tmp, "env-state"))
	t.Setenv(EnvComposeFile, composePath)

	paths, err := ResolvePaths(PathOptions{})
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}

	if paths.StateDir != filepath.Join(tmp, "env-state") {
		t.Errorf("StateDir = %q", paths.StateDir)
	}
	if paths.ComposeFile != composePath {
		t.Errorf("ComposeFile = %q", paths.ComposeFile)
	}
}
