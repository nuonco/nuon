package installregistry

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTag(t *testing.T) {
	tests := map[string]struct {
		component, build, digest, resolved string
		shared                             bool
		want                               string
	}{
		"artifact without source digest uses build id": {component: "api", build: "bld1", want: "bld1"},
		"image pinned by digest uses build id":         {component: "api", build: "bld1", digest: "sha256:x", want: "bld1"},
		"image in shared repo is prefixed":             {component: "img_nuon_ctl_api", build: "bld1", digest: "sha256:x", resolved: "0.19.1280", shared: true, want: "img-nuon-ctl-api-0.19.1280"},
		"image in per-component repo is bare":          {component: "api", build: "bld1", digest: "sha256:x", resolved: "1.0", want: "1.0"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, Tag(tc.component, tc.build, tc.digest, tc.resolved, tc.shared))
		})
	}
}
