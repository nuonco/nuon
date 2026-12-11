package monitor

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/pkg/errors"
	"go.uber.org/zap"
)

const (
	// Superseded runner images only appear when the runner version changes, so
	// there is no reason to look for them on every monitor tick.
	runnerImagePruneInterval = time.Hour
	runnerImagePruneTimeout  = time.Minute

	dockerNoValue = "<none>"
)

type dockerFn func(ctx context.Context, args ...string) ([]byte, error)

func execDocker(ctx context.Context, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, "docker", args...).CombinedOutput()
}

// pruneRunnerImages removes superseded runner images from the host.
//
// The unit file used to wipe every image on the host each time the service
// stopped, which forced a full pull of the runner image on every restart — once
// every few seconds in a crash loop — and deleted the action image cache
// (launcher.ImageCache) out from under the jobs using it. Reclaiming disk is
// instead scoped to the one thing that accumulates here: older versions of the
// runner image. Action images are collected by the image cache itself.
func (h *Monitor) pruneRunnerImages(ctx context.Context) {
	if time.Since(h.lastRunnerImagePrune) < runnerImagePruneInterval {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, runnerImagePruneTimeout)
	defer cancel()

	// The image file, not the settings, is what the unit actually runs.
	image, err := readImageConfigFile(ImageConfigFilename)
	if err != nil {
		h.l.Debug("skipping runner image pruning: no image config", zap.Error(err))
		return
	}

	stale, err := staleRunnerImageRefs(ctx, h.docker, image)
	if err != nil {
		// Most often the current image hasn't been pulled yet. Retry on the next
		// tick rather than waiting out the interval.
		h.l.Debug("skipping runner image pruning", zap.Error(err))
		return
	}
	h.lastRunnerImagePrune = time.Now()

	for _, ref := range stale {
		// No -f: docker refuses while a container still uses the image, which
		// covers the old runner that is still draining during an update. It is
		// picked up on a later pass.
		out, err := h.docker(ctx, "image", "rm", ref)
		if err != nil {
			h.l.Info("retained superseded runner image",
				zap.String("image", ref),
				zap.String("docker.output", strings.TrimSpace(string(out))))
			continue
		}
		h.l.Info("removed superseded runner image", zap.String("image", ref))
	}
}

// staleRunnerImageRefs returns the references in the runner image's repository
// that do not point at the image the service is configured to run. It errors
// when the configured image is not on the host, so that nothing is removed
// while the only local copy may be the last one that works.
func staleRunnerImageRefs(ctx context.Context, docker dockerFn, image imageConfig) ([]string, error) {
	current := image.ContainerImageURL + ":" + image.ContainerImageTag
	out, err := docker(ctx, "image", "inspect", "--format", "{{.Id}}", current)
	if err != nil {
		return nil, errors.Wrapf(err, "runner image %s is not present on the host", current)
	}
	currentID := strings.TrimSpace(string(out))
	if currentID == "" {
		return nil, errors.Errorf("unable to determine the image ID of %s", current)
	}

	out, err = docker(ctx, "image", "ls", "--no-trunc", "--digests",
		"--filter", "reference="+image.ContainerImageURL,
		"--format", "{{.ID}}\t{{.Repository}}\t{{.Tag}}\t{{.Digest}}")
	if err != nil {
		return nil, errors.Wrapf(err, "unable to list runner images: %s", strings.TrimSpace(string(out)))
	}

	var stale []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		if len(fields) != 4 {
			continue
		}
		id, repo, tag, digest := fields[0], fields[1], fields[2], fields[3]
		if id == currentID || repo == dockerNoValue {
			continue
		}

		// Remove by reference rather than by ID: an image carrying two tags
		// can't be removed by ID without -f.
		var ref string
		switch {
		case tag != dockerNoValue:
			ref = repo + ":" + tag
		case digest != dockerNoValue:
			ref = repo + "@" + digest
		default:
			continue
		}
		if !seen[ref] {
			seen[ref] = true
			stale = append(stale, ref)
		}
	}
	return stale, nil
}

func readImageConfigFile(path string) (imageConfig, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return imageConfig{}, errors.Wrap(err, "unable to read image config file")
	}

	var cfg imageConfig
	scanner := bufio.NewScanner(bytes.NewReader(contents))
	for scanner.Scan() {
		key, value, ok := strings.Cut(strings.TrimSpace(scanner.Text()), "=")
		if !ok {
			continue
		}
		switch key {
		case "CONTAINER_IMAGE_URL":
			cfg.ContainerImageURL = value
		case "CONTAINER_IMAGE_TAG":
			cfg.ContainerImageTag = value
		}
	}
	if cfg.ContainerImageURL == "" || cfg.ContainerImageTag == "" {
		return imageConfig{}, errors.New("image config file does not name a runner image")
	}
	return cfg, nil
}
