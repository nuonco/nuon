package orgregistry

import (
	"context"
	"errors"
	"fmt"

	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/services/ctl-api/internal"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/runnerguard"
)

var (
	ErrNoManagedRegistry = errors.New("job plan has no managed registry")
	ErrJobApp            = errors.New("job owner does not resolve to an app")
	ErrRegistryMismatch  = errors.New("job plan registry does not match the app repository")
)

// ManagedBuildDestination reports whether build plans push with a per-job
// credential instead of the control plane's own registry identity.
// Sandbox-mode builds never push, and their app repositories are placeholders.
// GCP is excluded because a GAR token cannot be scoped to one repository.
func ManagedBuildDestination(cfg *internal.Config, org *app.Org) bool {
	if cfg == nil || cfg.ControlPlaneBuildIsolation != internal.BuildIsolationPod || cfg.IsGCP() || org == nil || org.SandboxMode {
		return false
	}
	return true
}

type JobCredential struct {
	*Credential
	AppID string
	Push  bool
}

// MintForJob mints one credential covering every registry the job's plan marks
// ManagedCredential, after checking each of them is the job's own app repository.
func (c *Client) MintForJob(ctx context.Context, job *app.RunnerJob, cp *plantypes.CompositePlan) (*JobCredential, error) {
	registries, push := ManagedRegistries(cp)
	if len(registries) == 0 {
		return nil, fmt.Errorf("%w: job %s", ErrNoManagedRegistry, job.ID)
	}

	appID, err := c.jobAppID(ctx, job)
	if err != nil {
		return nil, fmt.Errorf("%w: job %s: %w", ErrJobApp, job.ID, err)
	}

	for _, registry := range registries {
		ok, err := c.Matches(ctx, appID, registry)
		if err != nil {
			return nil, fmt.Errorf("unable to resolve org registry repository: %w", err)
		}
		if !ok {
			return nil, fmt.Errorf("%w: job %s plan registry %s/%s is not app %s repository", ErrRegistryMismatch, job.ID, registry.LoginServer, registry.Repository, appID)
		}
	}

	cred, err := c.Mint(ctx, job.OrgID, appID, push)
	if err != nil {
		return nil, err
	}
	return &JobCredential{Credential: cred, AppID: appID, Push: push}, nil
}

func ManagedRegistries(cp *plantypes.CompositePlan) ([]*configs.OCIRegistryRepository, bool) {
	if cp == nil {
		return nil, false
	}

	var (
		out  []*configs.OCIRegistryRepository
		push bool
	)
	add := func(cfg *configs.OCIRegistryRepository, writes bool) {
		if cfg == nil || !cfg.ManagedCredential {
			return
		}
		out = append(out, cfg)
		push = push || writes
	}

	if p := cp.BuildPlan; p != nil {
		add(p.Dst, true)
	}
	if p := cp.SyncOCIPlan; p != nil {
		add(p.Src, false)
		add(p.Dst, true)
	}
	if p := cp.DeployPlan; p != nil {
		add(p.Src, false)
	}
	if p := cp.ActionWorkflowRunPlan; p != nil {
		add(p.ImageRegistry, false)
	}
	if p := cp.SandboxRunPlan; p != nil && p.OCISource != nil {
		add(p.OCISource.Registry, false)
	}

	return out, push
}

func (c *Client) jobAppID(ctx context.Context, job *app.RunnerJob) (string, error) {
	db := c.db.WithContext(ctx)
	switch job.OwnerType {
	case "component_builds":
		var row struct{ AppID string }
		if err := db.Model(&app.ComponentBuild{}).
			Select("components.app_id").
			Joins("JOIN components ON components.id = component_builds.component_id").
			Where("component_builds.id = ? AND component_builds.org_id = ?", job.OwnerID, job.OrgID).
			Take(&row).Error; err != nil {
			return "", err
		}
		return nonEmptyAppID(row.AppID, job.OwnerID)
	case "app_sandbox_builds":
		var build app.AppSandboxBuild
		if err := db.Select("app_id").
			Where(app.AppSandboxBuild{ID: job.OwnerID, OrgID: job.OrgID}).
			Take(&build).Error; err != nil {
			return "", err
		}
		return nonEmptyAppID(build.AppID, job.OwnerID)
	}

	installID, err := runnerguard.ResolveInstallID(ctx, c.db, job.OwnerType, job.OwnerID)
	if err != nil {
		return "", err
	}
	var install app.Install
	if err := db.Select("app_id").
		Where(app.Install{ID: installID, OrgID: job.OrgID}).
		Take(&install).Error; err != nil {
		return "", fmt.Errorf("unable to get install %s: %w", installID, err)
	}
	return nonEmptyAppID(install.AppID, installID)
}

func nonEmptyAppID(appID, ownerID string) (string, error) {
	if appID == "" {
		return "", fmt.Errorf("owner %s has no app", ownerID)
	}
	return appID, nil
}
