package compose

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"github.com/nuonco/nuon/bins/nuon-local/internal/config"
)

// ProjectName is the Docker Compose project name, which OrbStack uses as the
// container group name.
const ProjectName = "nuon-local"

// Runner executes docker compose commands for the nuon-local project.
type Runner struct {
	Paths config.Paths
}

func (r Runner) Run(ctx context.Context, args ...string) error {
	baseArgs := []string{
		"compose",
		"-p", ProjectName,
		"-f", r.Paths.ComposeFile,
	}
	if _, err := os.Stat(r.Paths.EnvFile); err == nil {
		baseArgs = append(baseArgs, "--env-file", r.Paths.EnvFile)
	}
	fullArgs := append(baseArgs, args...)

	cmd := exec.CommandContext(ctx, "docker", fullArgs...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker %v: %w", fullArgs, err)
	}
	return nil
}

func (r Runner) Up(ctx context.Context) error {
	return r.Run(ctx, "up", "-d")
}

func (r Runner) Stop(ctx context.Context) error {
	return r.Run(ctx, "stop")
}

func (r Runner) Status(ctx context.Context) error {
	return r.Run(ctx, "ps")
}

func (r Runner) Logs(ctx context.Context, service string) error {
	args := []string{"logs", "-f"}
	if service != "" {
		args = append(args, service)
	}
	return r.Run(ctx, args...)
}

func (r Runner) Reset(ctx context.Context) error {
	return r.Run(ctx, "down", "-v", "--remove-orphans")
}
