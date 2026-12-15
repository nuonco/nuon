package plan

import (
	"fmt"
	"strings"
	"time"

	"github.com/pkg/errors"
	"go.temporal.io/sdk/workflow"

	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/pkg/runner/oci/prune"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/log"
	operationroles "github.com/nuonco/nuon/services/ctl-api/internal/pkg/operation-roles"
)

type CreatePruneOCIPlanRequest struct {
	InstallID   string
	DryRun      bool
	OwnedTags   []string
	KeepTags    []string
	Images      []activities.RegistryPruneImageTags
	GracePeriod time.Duration
	MaxDeletes  int

	WorkflowID string
}

type CreatePruneOCIPlanResponse struct {
	Plan       *plantypes.PruneOCIPlan
	SkipReason string
}

// @temporal-gen-v2 workflow
// @execution-timeout 5m
// @task-timeout 1m
// @task-queue "api"
// @id-template {{.Req.WorkflowID}}
func CreatePruneOCIPlan(ctx workflow.Context, req *CreatePruneOCIPlanRequest) (*CreatePruneOCIPlanResponse, error) {
	p := Planner{}
	return p.createPruneOCIPlan(ctx, req)
}

func repositoryNamedAfterInstall(repository, installID string) bool {
	ref, err := prune.ParseECRRepository(repository)
	return err == nil && installID != "" && ref.Name == installID
}

func registryNamedAfterInstall(cfg *configs.OCIRegistryRepository, installID string) bool {
	if installID == "" {
		return false
	}
	switch cfg.RegistryType {
	case configs.OCIRegistryTypeGAR:
		ref, err := prune.ParseGARRepository(cfg.Repository)
		return err == nil && strings.Contains(ref.Repository, installID)
	case configs.OCIRegistryTypeACR:
		name, _, ok := strings.Cut(cfg.Repository, "/")
		return ok && strings.Contains(name, installID)
	}
	return false
}

func (p *Planner) createPruneOCIPlan(ctx workflow.Context, req *CreatePruneOCIPlanRequest) (*CreatePruneOCIPlanResponse, error) {
	l, err := log.WorkflowLogger(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get logger")
	}

	install, err := activities.AwaitGetByInstallID(ctx, req.InstallID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install")
	}
	stack, err := activities.AwaitGetInstallStackByInstallID(ctx, req.InstallID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install stack")
	}
	appCfg, err := activities.AwaitGetAppConfigByID(ctx, install.AppConfigID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get app config")
	}

	installState, err := activities.AwaitGetInstallState(ctx, &activities.GetInstallStateRequest{
		InstallID: install.ID,
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install state")
	}

	roleName, err := operationroles.MaintenanceRoleName(appCfg, installState)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get maintenance role")
	}
	roleSelection, err := operationroles.SelectDefaultRole(&operationroles.SelectionContext{
		Operation:               app.OperationDeploy,
		DefaultRole:             roleName,
		StackOutputs:            &stack.InstallStackOutputs,
		AppConfig:               appCfg,
		InstallState:            installState,
		LegacyAzureRoleFallback: p.legacyAzureRoleFallbackEnabled(ctx, l),
		LegacyGCPRoleFallback:   gcpLegacyRoleFallback,
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to select maintenance role")
	}

	cloudAuth, err := p.getAuthForDeploy(ctx, roleSelection, stack, fmt.Sprintf("oci-prune-%s", install.ID))
	if err != nil {
		return nil, errors.Wrap(err, "unable to get auth for install registry")
	}

	stateData, err := installState.WorkflowSafeAsMap(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "state data")
	}

	renderRegistry := func(image string) (*configs.OCIRegistryRepository, error) {
		cfg, err := p.RenderInstallRegistryRepository(l, &RenderInstallRegistryRepositoryInput{
			InstallDeploy: &app.InstallDeploy{InstallID: install.ID, ComponentName: image},
			Stack:         stack,
			StateData:     stateData,
			CloudAuth:     cloudAuth,
		})
		if err != nil {
			return nil, errors.Wrap(err, "unable to render install registry")
		}
		return cfg, nil
	}

	registry, err := renderRegistry("")
	if err != nil {
		return nil, err
	}
	ownedTags, keepTags := req.OwnedTags, req.KeepTags
	var repositories []plantypes.PruneOCIRepository
	switch registry.RegistryType {
	case configs.OCIRegistryTypeECR:
		if !repositoryNamedAfterInstall(registry.Repository, install.ID) {
			return &CreatePruneOCIPlanResponse{SkipReason: fmt.Sprintf("install registry %s is not named after the install, so it may be shared", registry.Repository)}, nil
		}
	case configs.OCIRegistryTypeGAR, configs.OCIRegistryTypeACR:
		if !registryNamedAfterInstall(registry, install.ID) {
			return &CreatePruneOCIPlanResponse{SkipReason: fmt.Sprintf("install registry %s is not named after the install, so it may be shared", registry.Repository)}, nil
		}
		if len(req.Images) == 0 {
			return &CreatePruneOCIPlanResponse{SkipReason: "install has no synced images"}, nil
		}
		for _, img := range req.Images {
			cfg, err := renderRegistry(img.Image)
			if err != nil {
				return nil, err
			}
			repositories = append(repositories, plantypes.PruneOCIRepository{
				Registry:  cfg,
				OwnedTags: img.OwnedTags,
				KeepTags:  img.KeepTags,
			})
		}
		registry, ownedTags, keepTags = nil, nil, nil
	default:
		return &CreatePruneOCIPlanResponse{SkipReason: fmt.Sprintf("registry pruning does not support registry type %q", registry.RegistryType)}, nil
	}

	clusterInfo, err := p.resolveKubernetesContextByName(ctx, "", appCfg, stack, installState, cloudAuth)
	if err != nil {
		return nil, errors.Wrap(err, "unable to resolve cluster")
	}
	if clusterInfo == nil {
		return &CreatePruneOCIPlanResponse{SkipReason: "install sandbox has no cluster to check for images in use"}, nil
	}

	return &CreatePruneOCIPlanResponse{
		Plan: &plantypes.PruneOCIPlan{
			Registry:           registry,
			OwnedTags:          ownedTags,
			KeepTags:           keepTags,
			Repositories:       repositories,
			DryRun:             req.DryRun,
			GracePeriodSeconds: int64(req.GracePeriod / time.Second),
			MaxDeletes:         req.MaxDeletes,
			ClusterInfo:        clusterInfo,
		},
	}, nil
}
