package plantypes

import "github.com/nuonco/nuon/pkg/plugins/configs"

// FetchImageMetadataPlan defines the plan for fetching image metadata from an OCI registry.
type FetchImageMetadataPlan struct {
	// Registry configuration for the source image
	Registry *configs.OCIRegistryRepository `json:"registry" validate:"required"`

	// Tag is the image tag to fetch metadata for. Ignored when UpdatePolicy
	// is set; the runner semver-selects the tag instead.
	Tag string `json:"tag" validate:"required_without=UpdatePolicy"`

	// UpdatePolicy is an optional Masterminds-compatible semver constraint.
	// When set, the runner lists tags from the source registry and fetches
	// metadata for the highest tag matching the constraint.
	UpdatePolicy string `json:"update_policy,omitempty"`

	// Options for metadata fetching
	IncludeIndex                bool `json:"include_index"`
	IncludeAttestationManifests bool `json:"include_attestation_manifests"`
	IncludeAttestationLayers    bool `json:"include_attestation_layers"`

	MinSandboxMode
}
