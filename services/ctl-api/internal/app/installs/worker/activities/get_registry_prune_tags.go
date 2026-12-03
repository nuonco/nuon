package activities

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/installregistry"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/registryprune"
)

type GetRegistryPruneTagsRequest struct {
	InstallID           string `validate:"required"`
	SharedRepo          bool
	GracePeriodOverride *time.Duration
	IncludeWhenOff      bool
}

type GetRegistryPruneTagsResponse struct {
	Mode        string
	GracePeriod time.Duration
	OwnedTags   []string
	KeepTags    []string
	Images      []RegistryPruneImageTags
	SkipReason  string
	SkipWarning bool
}

type RegistryPruneImageTags struct {
	Image     string
	OwnedTags []string
	KeepTags  []string
}

var noImageDeployStatuses = map[app.InstallDeployStatus]bool{
	app.InstallDeployStatusNoop:        true,
	app.InstallDeployStatusAutoSkipped: true,
	app.InstallDeployStatusUserSkipped: true,
}

var inFlightDeployStatuses = map[app.InstallDeployStatus]bool{
	"":                                     true,
	app.InstallDeployStatusUnknown:         true,
	app.InstallDeployStatusPending:         true,
	app.InstallDeployStatusQueued:          true,
	app.InstallDeployStatusPlanning:        true,
	app.InstallDeployStatusSyncing:         true,
	app.InstallDeployStatusExecuting:       true,
	app.InstallDeployStatusPendingApproval: true,
}

// @temporal-gen-v2 activity
// @start-to-close-timeout 5m
func (a *Activities) GetRegistryPruneTags(ctx context.Context, req *GetRegistryPruneTagsRequest) (*GetRegistryPruneTagsResponse, error) {
	rr, err := a.loadRegistryRetention(ctx, req.InstallID)
	if err != nil {
		return nil, err
	}
	if rr.noAppConfig {
		return &GetRegistryPruneTagsResponse{
			Mode:       config.RegistryRetentionModeOff,
			SkipReason: "install has no app config",
		}, nil
	}
	install, retentionCfg, mode, defaultCount := rr.install, rr.config, rr.mode, rr.defaultCount

	resp := &GetRegistryPruneTagsResponse{
		Mode:        mode,
		GracePeriod: app.ResolveRegistryGracePeriod(retentionCfg),
	}
	if req.GracePeriodOverride != nil {
		resp.GracePeriod = *req.GracePeriodOverride
	}
	if mode == config.RegistryRetentionModeOff && !req.IncludeWhenOff {
		return resp, nil
	}

	var cccs []app.ComponentConfigConnection
	if err := a.db.WithContext(ctx).
		Select("id", "component_id", "registry_retain_count", "kubernetes_context_name").
		Where(app.ComponentConfigConnection{AppConfigID: install.AppConfigID}).
		Find(&cccs).Error; err != nil {
		return nil, fmt.Errorf("unable to get component config connections: %w", err)
	}
	for _, ccc := range cccs {
		if ccc.KubernetesContextName != "" {
			resp.SkipReason = fmt.Sprintf("component %s deploys to kubernetes context %s and only the sandbox cluster is scanned for images in use", ccc.ComponentID, ccc.KubernetesContextName)
			return resp, nil
		}
	}

	retainCounts := map[string]int{}
	for i := range cccs {
		ccc := &cccs[i]
		_, k := app.ResolveRegistryRetention(install.InstallConfig, retentionCfg, ccc)
		retainCounts[ccc.ComponentID] = k
	}

	var installComponents []app.InstallComponent
	if err := a.db.WithContext(ctx).
		Preload("Component").
		Where(app.InstallComponent{InstallID: install.ID}).
		Find(&installComponents).Error; err != nil {
		return nil, fmt.Errorf("unable to get install components: %w", err)
	}
	if len(installComponents) == 0 {
		return resp, nil
	}

	componentByIC := map[string]app.InstallComponent{}
	icIDs := make([]string, 0, len(installComponents))
	for _, ic := range installComponents {
		componentByIC[ic.ID] = ic
		icIDs = append(icIDs, ic.ID)
	}

	var deploys []app.InstallDeploy
	if err := a.db.WithContext(ctx).
		Select("id", "install_component_id", "component_build_id", "status", "status_v2", "created_at").
		Where("install_component_id IN ?", icIDs).
		Where(map[string]any{"plan_only": false}).
		Find(&deploys).Error; err != nil {
		return nil, fmt.Errorf("unable to get install deploys: %w", err)
	}

	buildIDs := map[string]bool{}
	for _, d := range deploys {
		buildIDs[d.ComponentBuildID] = true
	}
	ids := make([]string, 0, len(buildIDs))
	for id := range buildIDs {
		ids = append(ids, id)
	}
	var builds []app.ComponentBuild
	if len(ids) > 0 {
		if err := a.db.WithContext(ctx).
			Select("id", "source_digest", "resolved_tag", "status", "status_v2").
			Where("id IN ?", ids).
			Find(&builds).Error; err != nil {
			return nil, fmt.Errorf("unable to get component builds: %w", err)
		}
	}
	buildByID := map[string]app.ComponentBuild{}
	for _, b := range builds {
		buildByID[b.ID] = b
	}

	latestActive := map[string]app.InstallDeploy{}
	for _, d := range deploys {
		if !slices.Contains(app.AppliedDeployStatuses(), d.Status) {
			continue
		}
		if cur, ok := latestActive[d.InstallComponentID]; !ok || d.CreatedAt.After(cur.CreatedAt) {
			latestActive[d.InstallComponentID] = d
		}
	}
	liveDeployIDs := map[string]bool{}
	for _, d := range latestActive {
		liveDeployIDs[d.ID] = true
	}

	pruneDeploys := make([]registryprune.Deploy, 0, len(deploys))
	imageByComponent := map[string]string{}
	for _, d := range deploys {
		ic := componentByIC[d.InstallComponentID]
		tag := d.ComponentBuildID
		noImage := noImageDeployStatuses[d.Status]
		if b, ok := buildByID[d.ComponentBuildID]; ok {
			tag = installregistry.Tag(ic.Component.Name, d.ComponentBuildID, b.SourceDigest, b.ResolvedTag, req.SharedRepo)
			noImage = noImage || b.Status == app.ComponentBuildStatusError || b.Status == app.ComponentBuildStatusPolicyFailed
		}
		imageByComponent[ic.ComponentID] = installregistry.ImageNameSegment(ic.Component.Name)
		pruneDeploys = append(pruneDeploys, registryprune.Deploy{
			ID:          d.ID,
			ComponentID: ic.ComponentID,
			Tag:         tag,
			CreatedAt:   d.CreatedAt,
			Live:        liveDeployIDs[d.ID],
			InFlight:    inFlightDeployStatuses[d.Status],
			NoImage:     noImage,
		})
	}

	livePlans, missingPlan, err := a.getLiveDeployPlans(ctx, liveDeployIDs)
	if err != nil {
		return nil, err
	}
	if missingPlan != "" {
		resp.SkipReason = fmt.Sprintf("live deploy %s has no saved plan to check for pinned image tags", missingPlan)
		resp.SkipWarning = true
		return resp, nil
	}

	in := registryprune.ComputeInput{
		Deploys:      pruneDeploys,
		RetainCounts: retainCounts,
		DefaultCount: defaultCount,
		LivePlans:    livePlans,
		GracePeriod:  resp.GracePeriod,
		Now:          time.Now(),
	}
	sets := registryprune.Compute(in)
	resp.OwnedTags = sets.Owned
	resp.KeepTags = sets.Keep
	if req.SharedRepo {
		return resp, nil
	}

	byImage := registryprune.ComputeByImage(in, imageByComponent)
	images := make([]string, 0, len(byImage))
	for image := range byImage {
		images = append(images, image)
	}
	sort.Strings(images)
	for _, image := range images {
		s := byImage[image]
		if len(s.Owned) == 0 {
			continue
		}
		resp.Images = append(resp.Images, RegistryPruneImageTags{Image: image, OwnedTags: s.Owned, KeepTags: s.Keep})
	}
	return resp, nil
}

func (a *Activities) getLiveDeployPlans(ctx context.Context, deployIDs map[string]bool) ([]string, string, error) {
	if len(deployIDs) == 0 {
		return nil, "", nil
	}
	ids := make([]string, 0, len(deployIDs))
	for id := range deployIDs {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	var jobs []app.RunnerJob
	if err := a.db.WithContext(ctx).
		Select("id", "owner_id", "type").
		Where(app.RunnerJob{OwnerType: "install_deploys"}).
		Where("owner_id IN ?", ids).
		Find(&jobs).Error; err != nil {
		return nil, "", fmt.Errorf("unable to get deploy runner jobs: %w", err)
	}
	jobByID := make(map[string]app.RunnerJob, len(jobs))
	hasApplyJob := map[string]bool{}
	jobIDs := make([]string, 0, len(jobs))
	for _, j := range jobs {
		jobByID[j.ID] = j
		jobIDs = append(jobIDs, j.ID)
		if j.Type != app.RunnerJobTypeOCISync {
			hasApplyJob[j.OwnerID] = true
		}
	}

	var plans []app.RunnerJobPlan
	if len(jobIDs) > 0 {
		if err := a.db.WithContext(ctx).
			Select("id", "runner_job_id", "plan_json", "composite_plan").
			Where("runner_job_id IN ?", jobIDs).
			Find(&plans).Error; err != nil {
			return nil, "", fmt.Errorf("unable to get deploy runner job plans: %w", err)
		}
	}

	applyPlan := map[string]bool{}
	syncPlan := map[string]bool{}
	out := make([]string, 0, len(plans))
	for _, p := range plans {
		contents := p.PlanJSON
		if contents == "" && !p.CompositePlan.IsEmpty() {
			byts, err := json.Marshal(p.CompositePlan)
			if err != nil {
				return nil, "", fmt.Errorf("unable to marshal composite plan: %w", err)
			}
			contents = string(byts)
		}
		if contents == "" {
			continue
		}
		out = append(out, contents)
		job := jobByID[p.RunnerJobID]
		if job.Type == app.RunnerJobTypeOCISync {
			syncPlan[job.OwnerID] = true
		} else {
			applyPlan[job.OwnerID] = true
		}
	}

	for _, id := range ids {
		if hasApplyJob[id] && !applyPlan[id] {
			return nil, id, nil
		}
		if !hasApplyJob[id] && !syncPlan[id] {
			return nil, id, nil
		}
	}
	return out, "", nil
}
