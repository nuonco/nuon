package helpers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	pkgdiff "github.com/nuonco/nuon/pkg/config/diff"
	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/blobstore"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/callback"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/configdiff"
)

// AppBranchRunForInstall describes the app branch run an install should be on.
type AppBranchRunForInstall struct {
	AppBranchRunID               string
	AppConfigID                  string
	InstallGroupID               string
	InstallGroupName             string
	InstallGroupAssignmentSource app.InstallAppBranchGroupAssignmentSource
	AlreadyCurrent               bool

	// DesiredOnly is set when desired-config-rollout is on: the install should
	// record the run's config as its desired config instead of deploying.
	DesiredOnly bool
}

// AppBranchConfigUpdateInput describes the config update to run for an install.
type AppBranchConfigUpdateInput struct {
	InstallID      string
	NewAppConfigID string
	AppBranchRunID string
	InstallGroupID string
	PlanOnly       bool
	Callback       callback.Ref
	DeferDiff      bool
}

// AppBranchConfigUpdate is the workflow and version created for a config update.
type AppBranchConfigUpdate struct {
	WorkflowID                string
	InstallAppConfigVersionID string
}

// EnsureInstallAppBranch pins the install to the app branch, if it isn't already.
func (h *Helpers) EnsureInstallAppBranch(ctx context.Context, installID, appBranchID string) error {
	var install app.Install
	if err := h.db.WithContext(ctx).Where(app.Install{ID: installID}).First(&install).Error; err != nil {
		return fmt.Errorf("unable to get install: %w", err)
	}

	var branch app.AppBranch
	if err := h.db.WithContext(ctx).Where(app.AppBranch{ID: appBranchID, AppID: install.AppID}).First(&branch).Error; err != nil {
		return fmt.Errorf("unable to get app branch: %w", err)
	}

	if install.AppBranchID.Valid && install.AppBranchID.String == branch.ID {
		return nil
	}
	if err := h.appsHelpers.SetInstallAppBranch(ctx, install.ID, branch.ID); err != nil {
		return fmt.Errorf("unable to move install to app branch: %w", err)
	}
	return nil
}

var (
	ErrNoDeployableAppBranchRun = errors.New("app branch has no deployable run")
	ErrNoMatchingInstallGroup   = errors.New("install matches no install group on app branch")
)

// LatestAppBranchRunForInstall returns the latest deployable app branch run for
// the branch, along with the install group the install falls into. It returns a
// zero value only when the install is no longer pinned to the branch.
func (h *Helpers) LatestAppBranchRunForInstall(ctx context.Context, appBranchID, installID string) (*AppBranchRunForInstall, error) {
	var install app.Install
	if err := h.db.WithContext(ctx).Where(app.Install{ID: installID}).First(&install).Error; err != nil {
		return nil, fmt.Errorf("unable to get install: %w", err)
	}
	if !install.AppBranchID.Valid || install.AppBranchID.String != appBranchID {
		return &AppBranchRunForInstall{}, nil
	}

	return h.ResolveAppBranchRunForInstall(ctx, appBranchID, &install)
}

func AppBranchRunResolveActivityError(err error) error {
	var userErr stderr.ErrUser
	if errors.As(err, &userErr) {
		return temporal.NewNonRetryableApplicationError(userErr.Description, "AppBranchRunNotDeployable", err)
	}
	return err
}

func (h *Helpers) ResolveAppBranchRunForInstall(ctx context.Context, appBranchID string, install *app.Install) (*AppBranchRunForInstall, error) {
	run, err := h.LatestDeployableAppBranchRun(ctx, appBranchID)
	if err != nil && !errors.Is(err, ErrNoDeployableAppBranchRun) {
		return nil, err
	}
	// A new branch can own installs before its first completed run. The pin
	// still records the group; the deploy waits until a run exists.
	noRun := err != nil

	// Membership follows the branch's latest config (what the API and dashboard
	// expose). Group rows are minted per config version, so a pin to a group
	// added after the last deployable run would miss if we resolved against
	// that run's config.
	groups, err := h.appsHelpers.LatestConfigInstallGroups(ctx, appBranchID)
	if err != nil {
		return nil, err
	}
	group, source, err := appshelpers.ResolveInstallGroupAssignment(groups, install)
	if err != nil {
		return nil, err
	}
	if group == nil {
		return nil, stderr.ErrUser{
			Err:         fmt.Errorf("install %s on app branch %s: %w", install.ID, appBranchID, ErrNoMatchingInstallGroup),
			Description: "The install does not match any install group on the selected app branch.",
		}
	}

	resolved := &AppBranchRunForInstall{
		InstallGroupName:             group.Name,
		InstallGroupAssignmentSource: source,
	}
	if noRun {
		return resolved, nil
	}

	var runGroup app.AppBranchInstallGroup
	err = h.db.WithContext(ctx).
		Where(app.AppBranchInstallGroup{AppBranchConfigID: run.AppBranchConfigID, Name: group.Name}).
		First(&runGroup).Error
	if err == nil {
		resolved.InstallGroupID = runGroup.ID
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("unable to get install group for app branch run: %w", err)
	}

	rolloutDesired, err := h.featuresClient.OrgHasFeature(ctx, install.OrgID, app.OrgFeatureDesiredConfigRollout)
	if err != nil {
		return nil, fmt.Errorf("unable to check desired config rollout feature: %w", err)
	}

	alreadyCurrent, err := h.installOnAppConfig(ctx, install, run.AppConfigID, rolloutDesired)
	if err != nil {
		return nil, err
	}
	resolved.AppBranchRunID = run.ID
	resolved.AppConfigID = run.AppConfigID
	resolved.AlreadyCurrent = alreadyCurrent
	resolved.DesiredOnly = rolloutDesired && !alreadyCurrent
	return resolved, nil
}

func (h *Helpers) LatestDeployableAppBranchRun(ctx context.Context, appBranchID string) (*app.AppBranchRun, error) {
	var run app.AppBranchRun
	err := h.db.WithContext(ctx).
		Model(&app.AppBranchRun{}).
		Joins("JOIN app_configs ON app_configs.id = app_branch_runs.app_config_id AND app_configs.deleted_at = 0").
		Where("app_branch_runs.app_branch_id = ?", appBranchID).
		Where("app_branch_runs.run_type IN ?", []app.AppBranchRunType{app.AppBranchRunTypeGit, app.AppBranchRunTypeManual}).
		Where("app_branch_runs.plan_only = ?", false).
		Where("app_branch_runs.app_config_id != ''").
		Where("app_branch_runs.labels->>? = ?", app.AppBranchRunLabelBuildsCompleted, "true").
		Where("app_configs.status_v2->>'status' = ?", string(app.AppConfigStatusActive)).
		Where("NOT EXISTS (SELECT 1 FROM app_branch_run_previews p WHERE p.app_branch_run_id = app_branch_runs.id AND p.deleted_at = 0)").
		Order("app_branch_runs.created_at DESC").
		First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, stderr.ErrUser{
			Err:         fmt.Errorf("app branch %s: %w", appBranchID, ErrNoDeployableAppBranchRun),
			Description: "The selected app branch has no completed, non-preview run to deploy. Trigger a branch run first.",
		}
	}
	if err != nil {
		return nil, fmt.Errorf("unable to get latest app branch run: %w", err)
	}
	return &run, nil
}

func (h *Helpers) installOnAppConfig(ctx context.Context, install *app.Install, appConfigID string, rolloutDesired bool) (bool, error) {
	if install.DeployedAppConfigID() == appConfigID {
		return true, nil
	}

	if rolloutDesired && install.AppConfigID == appConfigID {
		return true, nil
	}

	var inFlight int64
	if err := h.db.WithContext(ctx).
		Model(&app.InstallAppConfigVersion{}).
		Joins("JOIN install_workflows ON install_workflows.id = install_app_config_versions.workflow_id").
		Where("install_app_config_versions.install_id = ?", install.ID).
		Where("install_app_config_versions.new_app_config_id = ?", appConfigID).
		Where("install_workflows.plan_only = ?", false).
		Where("install_workflows.finished_at IS NULL").
		Where("install_workflows.status->>'status' NOT IN ?", []string{string(app.StatusError), string(app.StatusCancelled)}).
		Count(&inFlight).Error; err != nil {
		return false, fmt.Errorf("unable to check in-flight app config rollouts: %w", err)
	}
	return inFlight > 0, nil
}

func CreateInstallAppConfigVersionRow(ctx context.Context, db *gorm.DB, version *app.InstallAppConfigVersion) error {
	q := db.WithContext(ctx)
	if version.OldAppConfigID == "" {
		q = q.Omit("OldAppConfigID")
	}
	return q.Create(version).Error
}

// CreateAppBranchConfigUpdateWorkflow records an install app config version for
// the new config and enqueues the workflow that rolls the install onto it.
func (h *Helpers) CreateAppBranchConfigUpdateWorkflow(ctx context.Context, input AppBranchConfigUpdateInput) (*AppBranchConfigUpdate, error) {
	var install app.Install
	if err := h.db.WithContext(ctx).First(&install, "id = ?", input.InstallID).Error; err != nil {
		return nil, fmt.Errorf("unable to get install: %w", err)
	}

	var diff *app.InstallConfigDiff
	if !input.DeferDiff {
		computed, err := h.AppBranchConfigDiff(ctx, &install, input.NewAppConfigID)
		if err != nil {
			return nil, err
		}
		diff = computed
	}

	update := app.InstallAppConfigVersion{
		InstallID:      input.InstallID,
		OldAppConfigID: install.AppConfigID,
		NewAppConfigID: input.NewAppConfigID,
		Status:         app.NewCompositeStatus(ctx, app.StatusPending),
	}
	if input.AppBranchRunID != "" {
		update.AppBranchRunID = &input.AppBranchRunID
	}
	if input.InstallGroupID != "" {
		update.InstallGroupID = &input.InstallGroupID
	}
	if err := CreateInstallAppConfigVersionRow(ctx, h.db, &update); err != nil {
		return nil, fmt.Errorf("unable to create install config update: %w", err)
	}

	if diff != nil {
		if err := h.SaveInstallConfigDiffBlob(ctx, update.ID, diff); err != nil {
			h.l.Warn("unable to save config diff blob", zap.Error(err))
		}
	}

	metadata := map[string]string{
		"new_app_config_id":        input.NewAppConfigID,
		"install_config_update_id": update.ID,
	}
	if input.AppBranchRunID != "" {
		metadata["app_branch_run_id"] = input.AppBranchRunID
	}
	if input.InstallGroupID != "" {
		metadata["install_group_id"] = input.InstallGroupID
	}
	if input.Callback.WorkflowID != "" {
		metadata["group_workflow_id"] = input.Callback.WorkflowID
	}
	if input.Callback.Namespace != "" {
		metadata["group_workflow_namespace"] = input.Callback.Namespace
	}
	if diff != nil && diff.StackChanged && !app.IsAWSMarketplaceInstall(&install) {
		metadata[app.WorkflowMetadataKeyStackChanged] = "true"
	}

	wf, err := h.CreateWorkflow(ctx, input.InstallID, app.WorkflowTypeAppBranchConfigUpdate, metadata, input.PlanOnly, nil)
	if err != nil {
		return nil, fmt.Errorf("unable to create install config update workflow: %w", err)
	}

	if err := h.db.WithContext(ctx).
		Model(&update).
		Update("workflow_id", wf.ID).Error; err != nil {
		return nil, fmt.Errorf("unable to link workflow to install config update: %w", err)
	}

	if err := h.EnqueueInstallWorkflowWithCallback(ctx, input.InstallID, wf.ID, input.Callback); err != nil {
		return nil, fmt.Errorf("unable to enqueue workflow for install %s: %w", input.InstallID, err)
	}

	return &AppBranchConfigUpdate{
		WorkflowID:                wf.ID,
		InstallAppConfigVersionID: update.ID,
	}, nil
}

// SaveInstallConfigDiffBlob uploads the diff and records its blob metadata on
// the install app config version.
func (h *Helpers) SaveInstallConfigDiffBlob(ctx context.Context, installConfigVersionID string, diff *app.InstallConfigDiff) error {
	diffJSON, err := json.Marshal(diff)
	if err != nil {
		return fmt.Errorf("unable to marshal diff: %w", err)
	}

	blobID := domains.NewBlobID()
	s3Key := fmt.Sprintf("blobs/install_config_diffs/%s", blobID)

	checksum, err := h.blobSvc.UploadStream(ctx, s3Key, strings.NewReader(string(diffJSON)))
	if err != nil {
		return fmt.Errorf("unable to upload diff to S3: %w", err)
	}

	metadataJSON, err := json.Marshal(blobstore.BlobMetadata{
		BlobID:      blobID,
		S3Key:       s3Key,
		Size:        int64(len(diffJSON)),
		ContentType: "application/json",
		Checksum:    checksum,
		CreatedAt:   time.Now().Format(time.RFC3339),
	})
	if err != nil {
		return fmt.Errorf("unable to marshal blob metadata: %w", err)
	}

	res := h.db.WithContext(ctx).
		Model(&app.InstallAppConfigVersion{}).
		Where(app.InstallAppConfigVersion{ID: installConfigVersionID}).
		Update("diff", string(metadataJSON))
	if res.Error != nil {
		return fmt.Errorf("unable to save diff: %w", res.Error)
	}

	return nil
}

// AppBranchConfigDiff diffs newAppConfigID against the install's desired app
// config. Changes the install failed or skipped applying show up as drift in
// install alignment, not here.
func (h *Helpers) AppBranchConfigDiff(ctx context.Context, install *app.Install, newAppConfigID string) (*app.InstallConfigDiff, error) {
	diff, err := configdiff.ComputeInstallConfigDiff(ctx, h.db, install.AppConfigID, newAppConfigID)
	if err != nil {
		return nil, fmt.Errorf("unable to compute config diff: %w", err)
	}
	return diff, nil
}

// CompositeAppConfigTree is the hierarchical diff for an install. Each entity
// is compared to its own applied app config.
func (h *Helpers) CompositeAppConfigTree(ctx context.Context, install *app.Install, newAppConfigID string) (*pkgdiff.Diff, error) {
	baselines, err := h.InstallCompositeBaselines(ctx, install)
	if err != nil {
		return nil, err
	}
	tree, err := configdiff.ComputeCompositeAppConfigTree(ctx, h.db, baselines, newAppConfigID)
	if err != nil {
		return nil, fmt.Errorf("unable to compute config diff: %w", err)
	}
	return tree, nil
}

func (h *Helpers) InstallCompositeBaselines(ctx context.Context, install *app.Install) (configdiff.CompositeBaselines, error) {
	fallback := install.AppliedAppConfigID()
	unknownSandboxBuild := ""
	baselines := configdiff.CompositeBaselines{
		Fallback:           fallback,
		Stack:              fallback,
		SandboxBuildID:     &unknownSandboxBuild,
		Components:         map[string]string{},
		ComponentBuilds:    map[string]*app.ComponentBuild{},
		DependencyBuildIDs: map[string]map[string]string{},
	}

	stackConfigID, err := h.AppliedStackAppConfigID(ctx, install.OrgID, install.ID)
	if err != nil {
		return baselines, err
	}
	if stackConfigID != "" {
		baselines.Stack = stackConfigID
	}

	var sandbox app.InstallSandbox
	err = h.db.WithContext(ctx).Where(app.InstallSandbox{InstallID: install.ID}).First(&sandbox).Error
	switch {
	case err == nil && sandbox.AppConfigRef.AppliedConfigID != "":
		baselines.Sandbox = sandbox.AppConfigRef.AppliedConfigID
	case err == nil || errors.Is(err, gorm.ErrRecordNotFound):
	default:
		return baselines, fmt.Errorf("unable to get install sandbox: %w", err)
	}
	if sandbox.ID != "" {
		applied, err := h.AppliedInstallSandboxRun(ctx, &sandbox)
		if err != nil {
			return baselines, err
		}
		if applied != nil {
			baselines.Sandbox = applied.AppSandboxConfig.AppConfigID
			buildID, err := h.AppliedSandboxBuildID(ctx, applied)
			if err != nil {
				return baselines, err
			}
			baselines.SandboxBuildID = &buildID
		}
	}

	var components []app.InstallComponent
	if err := h.db.WithContext(ctx).Where(app.InstallComponent{InstallID: install.ID}).Find(&components).Error; err != nil {
		return baselines, fmt.Errorf("unable to get install components: %w", err)
	}
	applied, err := h.AppliedInstallDeploys(ctx, components)
	if err != nil {
		return baselines, err
	}
	for i := range components {
		component := &components[i]
		baselines.Components[component.ComponentID] = ""
		baselines.ComponentBuilds[component.ComponentID] = nil
		if component.AppConfigRef.AppliedConfigID != "" {
			baselines.Components[component.ComponentID] = component.AppConfigRef.AppliedConfigID
		}
		if deploy := applied[component.ID]; deploy != nil {
			baselines.ComponentBuilds[component.ComponentID] = deploy.ComponentBuild
			baselines.DependencyBuildIDs[component.ComponentID] = deploy.DependencyBuildIDs
			baseline := deploy.AppConfigID
			if baseline == "" {
				baseline = component.AppConfigRef.AppliedConfigID
			}
			if baseline == "" && deploy.ComponentBuild != nil {
				baseline = deploy.ComponentBuild.ComponentConfigConnection.AppConfigID
			}
			baselines.Components[component.ComponentID] = baseline
		}
	}
	return baselines, nil
}

func (h *Helpers) AppliedStackAppConfigID(ctx context.Context, orgID, installID string) (string, error) {
	var stack app.InstallStack
	err := h.db.WithContext(ctx).
		Select("app_config_ref").
		Where(app.InstallStack{InstallID: installID, OrgID: orgID}).
		First(&stack).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", fmt.Errorf("unable to get install stack: %w", err)
	}
	if stack.AppConfigRef.AppliedConfigID != "" {
		return stack.AppConfigRef.AppliedConfigID, nil
	}

	active, err := h.getActiveStackVersion(ctx, orgID, installID)
	if err != nil {
		return "", err
	}
	if active == nil {
		return "", nil
	}
	return active.AppConfigID, nil
}

func (h *Helpers) getActiveStackVersion(ctx context.Context, orgID, installID string) (*app.InstallStackVersion, error) {
	var versions []app.InstallStackVersion
	if err := h.db.WithContext(ctx).
		Where(app.InstallStackVersion{InstallID: installID, OrgID: orgID}).
		Where("status->>'status' = ?", app.InstallStackVersionStatusActive).
		Order("created_at DESC").
		Limit(1).
		Find(&versions).Error; err != nil {
		return nil, fmt.Errorf("unable to get active stack version: %w", err)
	}
	if len(versions) == 0 {
		return nil, nil
	}
	return &versions[0], nil
}
