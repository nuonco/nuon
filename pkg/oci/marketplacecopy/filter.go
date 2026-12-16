package marketplacecopy

import (
	"fmt"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
)

const (
	dockerReferenceTypeAnnotation = "vnd.docker.reference.type"
	attestationReferenceType      = "attestation-manifest"
	unknownPlatform               = "unknown"
)

// RemovedManifest is an index entry AWS Marketplace would reject.
type RemovedManifest struct {
	Digest string `json:"digest"`
	Reason string `json:"reason"`
}

// FilterIndex drops index entries that do not name a real platform, such as
// buildx attestation manifests, because AWS Marketplace rejects them. The
// index is returned untouched when nothing is dropped so its digest, and the
// cosign signature for that digest, stay valid.
func FilterIndex(idx v1.ImageIndex) (v1.ImageIndex, []RemovedManifest, error) {
	manifest, err := idx.IndexManifest()
	if err != nil {
		return nil, nil, fmt.Errorf("unable to read image index: %w", err)
	}

	var removed []RemovedManifest
	drop := map[v1.Hash]bool{}
	kept := 0
	for _, desc := range manifest.Manifests {
		if reason := rejectReason(desc); reason != "" {
			removed = append(removed, RemovedManifest{Digest: desc.Digest.String(), Reason: reason})
			drop[desc.Digest] = true
			continue
		}
		kept++
	}
	if kept == 0 {
		return nil, removed, fmt.Errorf("image index has no manifest with a platform")
	}
	if len(removed) == 0 {
		return idx, nil, nil
	}
	return mutate.RemoveManifests(idx, func(desc v1.Descriptor) bool {
		return drop[desc.Digest]
	}), removed, nil
}

func rejectReason(desc v1.Descriptor) string {
	if desc.Annotations[dockerReferenceTypeAnnotation] == attestationReferenceType {
		return "attestation"
	}
	if desc.Platform == nil || desc.Platform.OS == "" || desc.Platform.Architecture == "" {
		return "no platform"
	}
	if desc.Platform.OS == unknownPlatform || desc.Platform.Architecture == unknownPlatform {
		return "unknown platform"
	}
	return ""
}

// Platforms lists the platforms of an index's entries, for example linux/amd64.
func Platforms(idx v1.ImageIndex) ([]string, error) {
	manifest, err := idx.IndexManifest()
	if err != nil {
		return nil, fmt.Errorf("unable to read image index: %w", err)
	}
	out := make([]string, 0, len(manifest.Manifests))
	for _, desc := range manifest.Manifests {
		if desc.Platform != nil {
			out = append(out, desc.Platform.String())
		}
	}
	return out, nil
}
