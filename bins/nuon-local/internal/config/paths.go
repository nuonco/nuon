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
	StateDir    string
	EnvFile     string
	CLIConfig   string
	ComposeFile string
}

// ResolvePaths computes the state directory and compose file paths using the
// precedence: explicit option -> environment variable -> default.
func ResolvePaths(opts PathOptions) (Paths, error) {
	stateDir, err := resolveStateDir(opts.StateDir)
	if err != nil {
		return Paths{}, err
	}

	composeFile, err := resolveComposeFile(opts.ComposeFile)
	if err != nil {
		return Paths{}, err
	}

	return Paths{
		StateDir:    stateDir,
		EnvFile:     filepath.Join(stateDir, ".env"),
		CLIConfig:   filepath.Join(stateDir, "cli.yaml"),
		ComposeFile: composeFile,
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

func resolveComposeFile(override string) (string, error) {
	if override != "" {
		return filepath.Abs(override)
	}
	if env := os.Getenv(EnvComposeFile); env != "" {
		return filepath.Abs(env)
	}

	// Look beside the running binary first, then in Homebrew's share directory
	// (../share/nuon-local/compose.yaml), and finally in the working directory
	// for `go run ./bins/nuon-local`.
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, ComposeFileName),
			filepath.Join(exeDir, "..", "share", "nuon-local", ComposeFileName),
		)
	}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(cwd, ComposeFileName),
			filepath.Join(cwd, "bins", "nuon-local", ComposeFileName),
		)
	}

	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return filepath.Abs(candidate)
		}
	}

	return "", fmt.Errorf("%s not found; pass --compose-file or set %s", ComposeFileName, EnvComposeFile)
}
