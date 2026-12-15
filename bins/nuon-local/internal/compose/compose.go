package compose

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/nuonco/nuon/bins/nuon-local/internal/config"
)

// ProjectName is the Docker Compose project name, which OrbStack uses as the
// container group name.
const ProjectName = "nuon-local"

// Runner executes docker compose commands for the nuon-local project.
type Runner struct {
	Paths config.Paths
}

// composeArgs returns the docker arguments that select this project's compose
// file and env file.
func (r Runner) composeArgs() []string {
	baseArgs := []string{
		"compose",
		"-p", ProjectName,
		"-f", r.Paths.ComposeFile,
	}
	if _, err := os.Stat(r.Paths.EnvFile); err == nil {
		baseArgs = append(baseArgs, "--env-file", r.Paths.EnvFile)
	}
	return baseArgs
}

func (r Runner) Run(ctx context.Context, args ...string) error {
	fullArgs := append(r.composeArgs(), args...)

	fmt.Fprintf(os.Stderr, "$ docker %s\n", shellJoin(fullArgs))
	cmd := exec.CommandContext(ctx, "docker", fullArgs...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker %v: %w", fullArgs, err)
	}
	return nil
}

// shellJoin renders args as a copy-pasteable shell command, quoting any arg
// that contains whitespace or shell metacharacters.
func shellJoin(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\n'\"\\$`!&|;<>()*?[]{}#~") {
			quoted[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		} else {
			quoted[i] = a
		}
	}
	return strings.Join(quoted, " ")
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

// PullImage pulls a single image for linux/amd64, matching compose.yaml.
func PullImage(ctx context.Context, image string) error {
	args := []string{"pull", "--platform", "linux/amd64", image}
	fmt.Fprintf(os.Stderr, "$ docker %s\n", shellJoin(args))
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker %v: %w", args, err)
	}
	return nil
}
