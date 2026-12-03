package prune

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"

	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"golang.org/x/sync/errgroup"
	"oras.land/oras-go/v2/errdef"
	"oras.land/oras-go/v2/registry/remote"
	"oras.land/oras-go/v2/registry/remote/errcode"
)

const (
	manifestFetchConcurrency = 8
	deleteConcurrency        = 8
	maxManifestBytes         = 4 << 20
)

// fillReferencesOCI fetches each manifest over the distribution API to record
// index children and OCI subjects. Children an index lists but the registry
// listing left out are added with the index's push time; manifests that are
// gone by the time they're fetched are dropped.
func fillReferencesOCI(ctx context.Context, repo *remote.Repository, manifests []Manifest) ([]Manifest, error) {
	var mu sync.Mutex
	idx := make(map[string]int, len(manifests))
	for i, m := range manifests {
		idx[m.Digest] = i
	}
	vanished := map[string]bool{}

	pending := make([]int, len(manifests))
	for i := range manifests {
		pending[i] = i
	}
	for len(pending) > 0 {
		refs := make([]*manifestRefs, len(pending))
		g, gctx := errgroup.WithContext(ctx)
		g.SetLimit(manifestFetchConcurrency)
		for j, i := range pending {
			d := manifests[i].Digest
			g.Go(func() error {
				r, err := fetchManifestRefs(gctx, repo, d)
				if errors.Is(err, errdef.ErrNotFound) {
					mu.Lock()
					vanished[d] = true
					mu.Unlock()
					return nil
				}
				if err != nil {
					return fmt.Errorf("unable to fetch manifest %s: %w", d, err)
				}
				refs[j] = r
				return nil
			})
		}
		if err := g.Wait(); err != nil {
			return nil, err
		}

		var next []int
		for j, i := range pending {
			r := refs[j]
			if r == nil {
				continue
			}
			for _, child := range r.Manifests {
				manifests[i].Children = append(manifests[i].Children, child.Digest)
				if _, ok := idx[child.Digest]; !ok {
					idx[child.Digest] = len(manifests)
					manifests = append(manifests, Manifest{Digest: child.Digest, PushedAt: manifests[i].PushedAt})
					next = append(next, len(manifests)-1)
				}
			}
			if r.Subject != nil {
				manifests[i].Subject = r.Subject.Digest
			}
		}
		pending = next
	}

	present := manifests[:0]
	for _, m := range manifests {
		if !vanished[m.Digest] {
			present = append(present, m)
		}
	}
	return present, nil
}

func fetchManifestRefs(ctx context.Context, repo *remote.Repository, d string) (*manifestRefs, error) {
	_, rc, err := repo.Manifests().FetchReference(ctx, d)
	if err != nil {
		return nil, mapOCIErr(err)
	}
	defer rc.Close()
	body, err := io.ReadAll(io.LimitReader(rc, maxManifestBytes))
	if err != nil {
		return nil, err
	}
	var refs manifestRefs
	if err := json.Unmarshal(body, &refs); err != nil {
		return nil, fmt.Errorf("unable to parse manifest: %w", err)
	}
	return &refs, nil
}

// deleteManifestOCI deletes a manifest by digest over the distribution API.
// The descriptor carries no media type so oras deletes it directly instead of
// rewriting a referrers tag index.
func deleteManifestOCI(ctx context.Context, repo *remote.Repository, d string) error {
	dg, err := digest.Parse(d)
	if err != nil {
		return err
	}
	return mapOCIErr(repo.Manifests().Delete(ctx, ocispec.Descriptor{Digest: dg}))
}

func mapOCIErr(err error) error {
	if err == nil {
		return nil
	}
	var resp *errcode.ErrorResponse
	if errors.As(err, &resp) {
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return fmt.Errorf("%w: %s", ErrPermissionDenied, err.Error())
		case http.StatusNotFound:
			return fmt.Errorf("%w: %s", errdef.ErrNotFound, err.Error())
		}
	}
	return err
}

// deleteEach deletes one manifest per call with bounded concurrency. Not-found
// counts as already gone; permission and context errors stop the batch and are
// returned; any other error is recorded as a failure for that digest.
func deleteEach(ctx context.Context, deletions []Deletion, del func(ctx context.Context, digest string) error) ([]string, []DeleteFailure, error) {
	errs := make([]error, len(deletions))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(deleteConcurrency)
	for i, d := range deletions {
		g.Go(func() error {
			err := del(gctx, d.Digest)
			errs[i] = err
			if errors.Is(err, ErrPermissionDenied) {
				return err
			}
			return nil
		})
	}
	stopErr := g.Wait()

	var deleted []string
	var failures []DeleteFailure
	for i, d := range deletions {
		err := errs[i]
		switch {
		case err == nil:
			deleted = append(deleted, d.Digest)
		case errors.Is(err, errdef.ErrNotFound):
		case errors.Is(err, ErrPermissionDenied), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			if stopErr == nil {
				stopErr = err
			}
		default:
			failures = append(failures, DeleteFailure{Digest: d.Digest, Code: "DeleteFailed", Reason: err.Error()})
		}
	}
	return deleted, failures, stopErr
}
