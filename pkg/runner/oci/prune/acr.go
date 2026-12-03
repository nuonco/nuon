package prune

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"oras.land/oras-go/v2/errdef"
	"oras.land/oras-go/v2/registry/remote"

	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/pkg/runner/oci"
)

const acrPageSize = 1000

type ACRRepository struct {
	loginServer string
	name        string
	oci         *remote.Repository
}

func NewACRRepository(ctx context.Context, cfg *configs.OCIRegistryRepository) (*ACRRepository, error) {
	if cfg.RegistryType != configs.OCIRegistryTypeACR {
		return nil, fmt.Errorf("unsupported registry type %q", cfg.RegistryType)
	}
	loginServer := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(cfg.LoginServer, "https://"), "http://"), "/")
	name := strings.Trim(strings.TrimPrefix(cfg.Repository, loginServer), "/")
	if loginServer == "" || name == "" {
		return nil, fmt.Errorf("invalid acr repository %q on %q", cfg.Repository, cfg.LoginServer)
	}
	repo, err := oci.GetRepo(ctx, cfg)
	if err != nil {
		return nil, err
	}
	repo.ManifestMediaTypes = acceptedManifestMediaTypes
	return &ACRRepository{loginServer: loginServer, name: name, oci: repo}, nil
}

func (r *ACRRepository) RepositoryURL() string { return r.loginServer + "/" + r.name }

type acrManifest struct {
	Digest               string    `json:"digest"`
	Tags                 []string  `json:"tags"`
	CreatedTime          time.Time `json:"createdTime"`
	ChangeableAttributes *struct {
		DeleteEnabled *bool `json:"deleteEnabled"`
	} `json:"changeableAttributes"`
}

func (r *ACRRepository) ListManifests(ctx context.Context) ([]Manifest, error) {
	var manifests []Manifest
	next := fmt.Sprintf("/acr/v1/%s/_manifests?n=%d", r.name, acrPageSize)
	for next != "" {
		var page struct {
			Manifests []acrManifest `json:"manifests"`
		}
		link, err := r.get(ctx, next, &page)
		if errors.Is(err, errdef.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("list manifests: %w", err)
		}
		for _, m := range page.Manifests {
			locked := m.ChangeableAttributes != nil && m.ChangeableAttributes.DeleteEnabled != nil && !*m.ChangeableAttributes.DeleteEnabled
			manifests = append(manifests, Manifest{
				Digest:   m.Digest,
				Tags:     m.Tags,
				PushedAt: m.CreatedTime,
				Locked:   locked,
			})
		}
		next = nextLink(link)
	}
	return fillReferencesOCI(ctx, r.oci, manifests)
}

func (r *ACRRepository) Delete(ctx context.Context, deletions []Deletion) ([]string, []DeleteFailure, error) {
	return deleteEach(ctx, deletions, func(ctx context.Context, d string) error {
		return deleteManifestOCI(ctx, r.oci, d)
	})
}

func (r *ACRRepository) get(ctx context.Context, resource string, out any) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+r.loginServer+resource, nil)
	if err != nil {
		return "", err
	}
	resp, err := r.oci.Client.Do(req)
	if err != nil {
		return "", mapOCIErr(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes))
	if err != nil {
		return "", err
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return "", fmt.Errorf("%w: GET %s: %s", ErrPermissionDenied, resource, body)
	case resp.StatusCode == http.StatusNotFound:
		return "", fmt.Errorf("%w: GET %s", errdef.ErrNotFound, resource)
	case resp.StatusCode >= 300:
		return "", fmt.Errorf("GET %s: %d: %s", resource, resp.StatusCode, body)
	}
	return resp.Header.Get("Link"), json.Unmarshal(body, out)
}

// nextLink returns the path of a `<...>; rel="next"` Link header.
func nextLink(header string) string {
	for _, part := range strings.Split(header, ",") {
		target, params, ok := strings.Cut(strings.TrimSpace(part), ";")
		if !ok || !strings.Contains(params, `rel="next"`) {
			continue
		}
		target = strings.Trim(strings.TrimSpace(target), "<>")
		u, err := url.Parse(target)
		if err != nil {
			return ""
		}
		return u.RequestURI()
	}
	return ""
}
