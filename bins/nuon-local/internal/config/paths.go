package config

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	DefaultStateDirName = ".nuon-local"
	ComposeFileName     = "compose.yaml"
	EnvComposeFile      = "NUON_LOCAL_COMPOSE_FILE"
	EnvStateDir         = "NUON_LOCAL_STATE_DIR"
)

// PathOptions overrides default path resolution (typically from CLI flags).
type PathOptions struct {
	StateDir    string
	ComposeFile string
}

// Paths holds the resolved filesystem locations shared by nuon-local packages.
type Paths struct {
	StateDir       string
	EnvFile        string
	InitInputsFile string
	CLIConfig      string
	ComposeFile    string
}

// ResolvePaths computes the state directory and compose file paths using the
// precedence: explicit option -> environment variable -> default.
func ResolvePaths(opts PathOptions) (Paths, error) {
	stateDir, err := resolveStateDir(opts.StateDir)
	if err != nil {
		return Paths{}, err
	}

	composeFile, err := resolveComposeFile(stateDir, opts.ComposeFile)
	if err != nil {
		return Paths{}, err
	}

	return Paths{
		StateDir:       stateDir,
		EnvFile:        filepath.Join(stateDir, ".env"),
		InitInputsFile: filepath.Join(stateDir, "init.json"),
		CLIConfig:      filepath.Join(stateDir, "cli.yaml"),
		ComposeFile:    composeFile,
	}, nil
}

func resolveStateDir(override string) (string, error) {
	if override != "" {
		return filepath.Abs(override)
	}
	if env := os.Getenv(EnvStateDir); env != "" {
		return filepath.Abs(env)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, DefaultStateDirName), nil
}

func resolveComposeFile(stateDir, override string) (string, error) {
	if override != "" {
		return filepath.Abs(override)
	}
	if env := os.Getenv(EnvComposeFile); env != "" {
		return filepath.Abs(env)
	}

	return filepath.Join(stateDir, ComposeFileName), nil
}
