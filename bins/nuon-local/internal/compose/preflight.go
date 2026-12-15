package compose

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

// projectLabel is the label Docker Compose puts on every container it starts.
const projectLabel = "com.docker.compose.project"

// Preflight fails before anything starts when a host port the stack publishes
// is already held by a container outside this compose project, or by another
// process on the machine. Ports held by this project's own containers are fine:
// `up -d` reuses or recreates them.
func (r Runner) Preflight(ctx context.Context) error {
	ports, err := r.publishedPorts(ctx)
	if err != nil {
		return err
	}

	var conflicts []string
	for _, port := range ports {
		holders, err := dockerPortHolders(ctx, port)
		if err != nil {
			return err
		}

		var foreign []string
		owned := false
		for _, h := range holders {
			if h.project == ProjectName {
				owned = true
				continue
			}
			label := h.name
			if h.project != "" {
				label = fmt.Sprintf("%s (compose project %s)", h.name, h.project)
			}
			foreign = append(foreign, label)
		}
		if len(foreign) > 0 {
			conflicts = append(conflicts, fmt.Sprintf("port %d is used by container %s", port, strings.Join(foreign, ", ")))
			continue
		}
		if owned {
			continue
		}

		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			conflicts = append(conflicts, fmt.Sprintf("port %d is in use by another process on this machine", port))
			continue
		}
		ln.Close()
	}

	if len(conflicts) > 0 {
		return fmt.Errorf(
			"cannot start nuon-local, ports are already in use:\n  - %s\n\nstop the conflicting container(s) (for example `docker stop <name>`) or process, then run `nuon-local start` again",
			strings.Join(conflicts, "\n  - "),
		)
	}
	return nil
}

// publishedPorts returns the sorted, de-duplicated host ports that the resolved
// compose config publishes.
func (r Runner) publishedPorts(ctx context.Context) ([]int, error) {
	args := append(r.composeArgs(), "config", "--format", "json")
	cmd := exec.CommandContext(ctx, "docker", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("read compose config: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	var cfg struct {
		Services map[string]struct {
			Ports []struct {
				Published any `json:"published"`
			} `json:"ports"`
		} `json:"services"`
	}
	if err := json.Unmarshal(out, &cfg); err != nil {
		return nil, fmt.Errorf("parse compose config: %w", err)
	}

	seen := make(map[int]bool)
	var ports []int
	for _, svc := range cfg.Services {
		for _, p := range svc.Ports {
			port, ok := parsePublished(p.Published)
			if !ok || seen[port] {
				continue
			}
			seen[port] = true
			ports = append(ports, port)
		}
	}
	sort.Ints(ports)
	return ports, nil
}

// parsePublished accepts the published port as Compose emits it: a string
// ("8081") or a number. Ranges and empty values are skipped.
func parsePublished(v any) (int, bool) {
	switch t := v.(type) {
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		return n, err == nil && n > 0
	case float64:
		return int(t), t > 0
	}
	return 0, false
}

type portHolder struct {
	name    string
	project string
}

// dockerPortHolders lists running containers that publish port on the host.
func dockerPortHolders(ctx context.Context, port int) ([]portHolder, error) {
	format := fmt.Sprintf(`{{.Names}}|{{.Label "%s"}}`, projectLabel)
	cmd := exec.CommandContext(ctx, "docker", "ps", "--filter", fmt.Sprintf("publish=%d", port), "--format", format)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list containers on port %d: %w: %s", port, err, strings.TrimSpace(stderr.String()))
	}

	var holders []portHolder
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		name, project, _ := strings.Cut(line, "|")
		holders = append(holders, portHolder{name: name, project: project})
	}
	return holders, nil
}
