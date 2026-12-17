// Package graphcopy copies OCI graphs and their signing artifacts.
package graphcopy

import (
	"context"
	"errors"
	"fmt"
	"strings"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/errdef"
)

// CopyWithReferrers copies the subject, its OCI referrers and legacy Cosign tags.
func CopyWithReferrers(ctx context.Context, src oras.ReadOnlyGraphTarget, srcRef string, dst oras.Target, dstRef string, opts oras.CopyGraphOptions) (ocispec.Descriptor, error) {
	root, err := oras.ExtendedCopy(ctx, src, srcRef, dst, dstRef, oras.ExtendedCopyOptions{
		ExtendedCopyGraphOptions: oras.ExtendedCopyGraphOptions{CopyGraphOptions: opts},
	})
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	prefix := strings.Replace(root.Digest.String(), ":", "-", 1)
	for _, suffix := range []string{".sig", ".att", ".sbom"} {
		tag := prefix + suffix
		if _, err := oras.Copy(ctx, src, tag, dst, tag, oras.CopyOptions{CopyGraphOptions: opts}); err != nil {
			if errors.Is(err, errdef.ErrNotFound) {
				continue
			}
			return ocispec.Descriptor{}, fmt.Errorf("unable to copy legacy cosign artifact %s: %w", tag, err)
		}
	}
	return root, nil
}
