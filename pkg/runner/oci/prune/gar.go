package prune

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"oras.land/oras-go/v2/errdef"
	"oras.land/oras-go/v2/registry/remote"

	"github.com/nuonco/nuon/pkg/oci/registryclient"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/pkg/runner/oci"
)

const (
	garAPIEndpoint       = "https://artifactregistry.googleapis.com/v1/"
	garPageSize          = 1000
	garOperationTimeout  = 2 * time.Minute
	garOperationInterval = time.Second
)

type GARRepositoryRef struct {
	URL        string
	Host       string
	Location   string
	Project    string
	Repository string
	Image      string
}

// ParseGARRepository parses HOST/PROJECT/REPOSITORY/IMAGE, where HOST is
// <location>-docker.pkg.dev.
func ParseGARRepository(repository string) (*GARRepositoryRef, error) {
	u := strings.TrimPrefix(strings.TrimPrefix(repository, "https://"), "http://")
	parts := strings.SplitN(u, "/", 4)
	if len(parts) != 4 || parts[1] == "" || parts[2] == "" || parts[3] == "" {
		return nil, fmt.Errorf("invalid artifact registry repository %q", repository)
	}
	location, ok := strings.CutSuffix(parts[0], "-docker.pkg.dev")
	if !ok || location == "" {
		return nil, fmt.Errorf("invalid artifact registry host %q", parts[0])
	}
	return &GARRepositoryRef{
		URL:        u,
		Host:       parts[0],
		Location:   location,
		Project:    parts[1],
		Repository: parts[2],
		Image:      parts[3],
	}, nil
}

func (r *GARRepositoryRef) packagePath() string {
	return fmt.Sprintf("projects/%s/locations/%s/repositories/%s/packages/%s",
		r.Project, r.Location, r.Repository, url.PathEscape(r.Image))
}

type GARRepository struct {
	ref      *GARRepositoryRef
	token    string
	http     *http.Client
	oci      *remote.Repository
	endpoint string
}

func NewGARRepository(ctx context.Context, cfg *configs.OCIRegistryRepository) (*GARRepository, error) {
	if cfg.RegistryType != configs.OCIRegistryTypeGAR {
		return nil, fmt.Errorf("unsupported registry type %q", cfg.RegistryType)
	}
	ref, err := ParseGARRepository(cfg.Repository)
	if err != nil {
		return nil, err
	}
	accessInfo, err := oci.FetchAccessInfo(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if accessInfo.Auth == nil || accessInfo.Auth.Password == "" {
		return nil, errors.New("missing artifact registry access token")
	}
	repo, err := oci.GetRepo(ctx, cfg)
	if err != nil {
		return nil, err
	}
	repo.ManifestMediaTypes = acceptedManifestMediaTypes
	return &GARRepository{
		ref:      ref,
		token:    accessInfo.Auth.Password,
		http:     registryclient.For(ctx),
		oci:      repo,
		endpoint: garAPIEndpoint,
	}, nil
}

func (r *GARRepository) RepositoryURL() string { return r.ref.URL }

type garVersion struct {
	Name        string    `json:"name"`
	CreateTime  time.Time `json:"createTime"`
	RelatedTags []struct {
		Name string `json:"name"`
	} `json:"relatedTags"`
}

func (r *GARRepository) ListManifests(ctx context.Context) ([]Manifest, error) {
	var manifests []Manifest
	pageToken := ""
	for {
		q := url.Values{}
		q.Set("view", "FULL")
		q.Set("pageSize", fmt.Sprint(garPageSize))
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		var page struct {
			Versions      []garVersion `json:"versions"`
			NextPageToken string       `json:"nextPageToken"`
		}
		err := r.do(ctx, http.MethodGet, r.ref.packagePath()+"/versions?"+q.Encode(), &page)
		if errors.Is(err, errdef.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("list versions: %w", err)
		}
		for _, v := range page.Versions {
			m := Manifest{Digest: path.Base(v.Name), PushedAt: v.CreateTime}
			for _, t := range v.RelatedTags {
				m.Tags = append(m.Tags, path.Base(t.Name))
			}
			manifests = append(manifests, m)
		}
		if page.NextPageToken == "" {
			break
		}
		pageToken = page.NextPageToken
	}
	return fillReferencesOCI(ctx, r.oci, manifests)
}

type garOperation struct {
	Name  string `json:"name"`
	Done  bool   `json:"done"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (r *GARRepository) Delete(ctx context.Context, deletions []Deletion) ([]string, []DeleteFailure, error) {
	return deleteEach(ctx, deletions, r.deleteVersion)
}

func (r *GARRepository) deleteVersion(ctx context.Context, d string) error {
	var op garOperation
	if err := r.do(ctx, http.MethodDelete, r.ref.packagePath()+"/versions/"+url.PathEscape(d)+"?force=true", &op); err != nil {
		return err
	}
	deadline := time.Now().Add(garOperationTimeout)
	for !op.Done {
		if time.Now().After(deadline) {
			return fmt.Errorf("delete operation %s did not finish within %s", op.Name, garOperationTimeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(garOperationInterval):
		}
		if err := r.do(ctx, http.MethodGet, op.Name, &op); err != nil {
			return err
		}
	}
	if op.Error != nil {
		if op.Error.Code == 5 {
			return errdef.ErrNotFound
		}
		return fmt.Errorf("delete operation failed: %s", op.Error.Message)
	}
	return nil
}

func (r *GARRepository) do(ctx context.Context, method, resource string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, r.endpoint+resource, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	resp, err := r.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes))
	if err != nil {
		return err
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: %s %s: %s", ErrPermissionDenied, method, resource, body)
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%w: %s %s", errdef.ErrNotFound, method, resource)
	case resp.StatusCode >= 300:
		return fmt.Errorf("%s %s: %d: %s", method, resource, resp.StatusCode, body)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(body, out)
}
