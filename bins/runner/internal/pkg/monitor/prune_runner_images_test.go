package monitor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
)

const testRunnerRepo = "registry.example.com/acme/runner"

type fakeDocker struct {
	inspectErr error
	currentID  string
	images     []string
	rmErrs     map[string]error

	calls   [][]string
	removed []string
}

func (f *fakeDocker) run(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, args)
	switch args[1] {
	case "inspect":
		if f.inspectErr != nil {
			return []byte("Error: No such image"), f.inspectErr
		}
		return []byte(f.currentID + "\n"), nil
	case "ls":
		return []byte(strings.Join(f.images, "\n") + "\n"), nil
	case "rm":
		if err := f.rmErrs[args[2]]; err != nil {
			return []byte("conflict: image is being used by running container"), err
		}
		f.removed = append(f.removed, args[2])
		return nil, nil
	}
	return nil, errors.New("unexpected docker command")
}

func imageRow(id, repo, tag, digest string) string {
	return strings.Join([]string{id, repo, tag, digest}, "\t")
}

func TestStaleRunnerImageRefs(t *testing.T) {
	image := imageConfig{ContainerImageURL: testRunnerRepo, ContainerImageTag: "v2"}

	t.Run("keeps every reference to the current image", func(t *testing.T) {
		docker := &fakeDocker{
			currentID: "sha256:new",
			images: []string{
				imageRow("sha256:new", testRunnerRepo, "v2", "sha256:d2"),
				imageRow("sha256:new", testRunnerRepo, "latest", "sha256:d2"),
				imageRow("sha256:old", testRunnerRepo, "v1", "sha256:d1"),
				imageRow("sha256:older", testRunnerRepo, "<none>", "sha256:d0"),
				imageRow("sha256:orphan", "<none>", "<none>", "<none>"),
				imageRow("sha256:undigested", testRunnerRepo, "<none>", "<none>"),
			},
		}

		got, err := staleRunnerImageRefs(t.Context(), docker.run, image)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{testRunnerRepo + ":v1", testRunnerRepo + "@sha256:d0"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("unexpected stale refs: got %v, want %v", got, want)
		}
	})

	t.Run("only lists the runner repository", func(t *testing.T) {
		docker := &fakeDocker{currentID: "sha256:new"}
		if _, err := staleRunnerImageRefs(t.Context(), docker.run, image); err != nil {
			t.Fatal(err)
		}
		ls := strings.Join(docker.calls[1], " ")
		if !strings.Contains(ls, "--filter reference="+testRunnerRepo) {
			t.Fatalf("image listing is not scoped to the runner repository: %s", ls)
		}
	})

	t.Run("refuses to prune when the current image is missing", func(t *testing.T) {
		docker := &fakeDocker{inspectErr: errors.New("exit status 1")}
		if _, err := staleRunnerImageRefs(t.Context(), docker.run, image); err == nil {
			t.Fatal("expected an error when the current image is not on the host")
		}
		if len(docker.calls) != 1 {
			t.Fatalf("expected no docker calls after the failed inspect, got %v", docker.calls)
		}
	})

	t.Run("inspects the digest-pinned reference", func(t *testing.T) {
		docker := &fakeDocker{currentID: "sha256:new"}
		pinned := imageConfig{ContainerImageURL: testRunnerRepo, ContainerImageTag: "v2@sha256:d2"}
		if _, err := staleRunnerImageRefs(t.Context(), docker.run, pinned); err != nil {
			t.Fatal(err)
		}
		if got := docker.calls[0][len(docker.calls[0])-1]; got != testRunnerRepo+":v2@sha256:d2" {
			t.Fatalf("unexpected inspected reference: %s", got)
		}
	})
}

func TestReadImageConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image")

	if _, err := readImageConfigFile(path); err == nil {
		t.Fatal("expected an error for a missing image config file")
	}

	contents := "CONTAINER_IMAGE_URL=" + testRunnerRepo + "\nCONTAINER_IMAGE_TAG=v2@sha256:d2\n"
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readImageConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := imageConfig{ContainerImageURL: testRunnerRepo, ContainerImageTag: "v2@sha256:d2"}
	if got != want {
		t.Fatalf("unexpected image config: got %+v, want %+v", got, want)
	}

	if err := os.WriteFile(path, []byte("CONTAINER_IMAGE_URL=\nCONTAINER_IMAGE_TAG=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readImageConfigFile(path); err == nil {
		t.Fatal("expected an error for an image config file with no image")
	}
}

func TestPruneRunnerImagesIsThrottled(t *testing.T) {
	docker := &fakeDocker{}
	h := &Monitor{l: zap.NewNop(), docker: docker.run, lastRunnerImagePrune: time.Now()}

	h.pruneRunnerImages(t.Context())
	if len(docker.calls) != 0 {
		t.Fatalf("expected no docker calls inside the prune interval, got %v", docker.calls)
	}
}

// The unit runs with Restart=always, so anything that deletes images when the
// service stops turns a crash loop into a full image pull every few seconds.
func TestRunnerServiceTemplatesDoNotRemoveImages(t *testing.T) {
	templates := map[string]string{
		"aws":   runnerServiceAWS,
		"gcp":   runnerServiceGCP,
		"azure": runnerServiceAzure,
	}
	for platform, tmpl := range templates {
		for _, forbidden := range []string{"prune", "docker rmi", "image rm"} {
			if strings.Contains(tmpl, forbidden) {
				t.Errorf("%s runner service template removes images (%q)", platform, forbidden)
			}
		}
	}
}

// A restart must not contact the registry when the configured image is already
// on the host, or a crash loop becomes a registry request every few seconds.
func TestRunnerServiceTemplatesOnlyPullMissingImages(t *testing.T) {
	const image = "${CONTAINER_IMAGE_URL}:${CONTAINER_IMAGE_TAG}"
	want := "/usr/bin/docker image inspect " + image + " >/dev/null 2>&1 || /usr/bin/docker pull " + image
	templates := map[string]string{
		"aws":   runnerServiceAWS,
		"gcp":   runnerServiceGCP,
		"azure": runnerServiceAzure,
	}
	for platform, tmpl := range templates {
		if strings.Count(tmpl, "docker pull") != 1 || !strings.Contains(tmpl, want) {
			t.Errorf("%s runner service template pulls the runner image unconditionally", platform)
		}
	}
}
