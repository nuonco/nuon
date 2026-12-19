package activities

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/distribution/reference"
	"github.com/opencontainers/go-digest"
	"go.temporal.io/sdk/workflow"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/generics"
	"github.com/nuonco/nuon/pkg/render"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/awsmarketplace/listings"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/routing"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/log"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/orgregistry"
	statusactivities "github.com/nuonco/nuon/services/ctl-api/internal/pkg/workflows/status/activities"
)

type ResolveMarketplaceOCIArtifactRequest struct {
	InstallID       string `validate:"required"`
	InstallDeployID string `validate:"required"`
}

type ResolveMarketplaceOCIArtifactResponse struct {
	Resolved    bool   `json:"resolved"`
	Pending     bool   `json:"pending,omitempty"`
	ChangeSetID string `json:"change_set_id,omitempty"`
	// RefreshError is why the last scan check failed while the scan is still pending.
	RefreshError string                   `json:"refresh_error,omitempty"`
	CopySource   bool                     `json:"copy_source,omitempty"`
	Outputs      state.OCIArtifactOutputs `json:"outputs,omitempty"`
}

const resolveMarketplaceOCIArtifactChange = "resolve-marketplace-oci-artifact-v1"

const MarketplaceScanTimeout = 2 * time.Hour

// marketplaceRefreshFailures is how many scan checks in a row may fail, at 30 seconds each.
const marketplaceRefreshFailures = 20

const marketplaceSourceStatusChange = "marketplace-source-status-v1"

// MaybeResolveMarketplaceOCIArtifact skips the activity when replaying a workflow
// history recorded before the activity existed.
func MaybeResolveMarketplaceOCIArtifact(ctx workflow.Context, req *ResolveMarketplaceOCIArtifactRequest) (*ResolveMarketplaceOCIArtifactResponse, error) {
	if workflow.GetVersion(ctx, resolveMarketplaceOCIArtifactChange, workflow.DefaultVersion, 1) == workflow.DefaultVersion {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}
	return WaitForMarketplaceOCIArtifact(ctx, req, MarketplaceScanTimeout)
}

func WaitForMarketplaceOCIArtifact(ctx workflow.Context, req *ResolveMarketplaceOCIArtifactRequest, timeout time.Duration) (*ResolveMarketplaceOCIArtifactResponse, error) {
	return waitForMarketplaceSource(ctx, "deploy "+req.InstallDeployID, timeout,
		func() (*ResolveMarketplaceOCIArtifactResponse, error) {
			return AwaitResolveMarketplaceOCIArtifact(ctx, req)
		},
		func(description string, _ bool) { reportMarketplaceSource(ctx, req.InstallDeployID, description) })
}

func waitForMarketplaceSource(ctx workflow.Context, subject string, timeout time.Duration, resolve func() (*ResolveMarketplaceOCIArtifactResponse, error), report func(description string, waiting bool)) (*ResolveMarketplaceOCIArtifactResponse, error) {
	deadline := workflow.Now(ctx).Add(timeout)
	waited, failures := false, 0
	for {
		res, err := resolve()
		if err != nil {
			return nil, err
		}
		if res.RefreshError == "" {
			failures = 0
		} else if failures++; failures >= marketplaceRefreshFailures {
			return nil, fmt.Errorf("unable to check the AWS Marketplace scan for %s: %s", subject, res.RefreshError)
		}
		if !res.Pending {
			if waited && !res.CopySource {
				return nil, fmt.Errorf("AWS Marketplace scan ended without a published image for %s", subject)
			}
			if res.CopySource {
				report(fmt.Sprintf("copying from AWS Marketplace %s@%s", res.Outputs.Repository, res.Outputs.Digest), waited)
			}
			return res, nil
		}
		if !waited {
			report(fmt.Sprintf("waiting for AWS Marketplace to scan change set %s before syncing", res.ChangeSetID), true)
		}
		remaining := deadline.Sub(workflow.Now(ctx))
		if remaining <= 0 {
			return nil, fmt.Errorf("timed out waiting for AWS Marketplace image scan for %s", subject)
		}
		if err := workflow.Sleep(ctx, min(30*time.Second, remaining)); err != nil {
			return nil, err
		}
		waited = true
	}
}

func marketplaceImageSource(cfg *app.AppAWSMarketplaceConfig, build *app.ComponentBuild) (*ResolveMarketplaceOCIArtifactResponse, error) {
	if build.MarketplaceScanFailed {
		return nil, fmt.Errorf("AWS Marketplace image scan failed for build %s", build.ID)
	}
	if build.MarketplaceRepository == "" {
		if build.MarketplaceChangeSetID != "" {
			return &ResolveMarketplaceOCIArtifactResponse{Pending: true, ChangeSetID: build.MarketplaceChangeSetID}, nil
		}
		if build.MarketplaceDigest == "" {
			return &ResolveMarketplaceOCIArtifactResponse{}, nil
		}
	}
	repo := build.MarketplaceRepository
	name, err := reference.ParseNamed(repo)
	if err != nil || !reference.IsNameOnly(name) || cfg == nil || cfg.RepositoryPrefix == "" ||
		!strings.HasPrefix(repo, app.AWSMarketplaceECRDomain+"/"+cfg.RepositoryPrefix+"/") {
		return nil, fmt.Errorf("invalid AWS Marketplace repository for build %s: expected a repository under the configured prefix", build.ID)
	}
	if !strings.HasPrefix(build.MarketplaceDigest, "sha256:") || digest.Digest(build.MarketplaceDigest).Validate() != nil || (build.SourceDigest != "" && build.MarketplaceDigest != build.SourceDigest) {
		return nil, fmt.Errorf("invalid AWS Marketplace digest for build %s: expected the source SHA-256 digest", build.ID)
	}
	return &ResolveMarketplaceOCIArtifactResponse{CopySource: true, Outputs: state.OCIArtifactOutputs{Repository: repo, Digest: build.MarketplaceDigest}}, nil
}

func (a *Activities) refreshMarketplaceImageScan(ctx context.Context, install *app.Install, changeSetID string) error {
	var cs app.AppAWSMarketplaceChangeSet
	if err := a.db.WithContext(ctx).Where(app.AppAWSMarketplaceChangeSet{
		OrgID: install.OrgID, AppID: install.AppID, Kind: app.AWSMarketplaceChangeSetKindContainerVersion, ChangeSetID: changeSetID,
	}).First(&cs).Error; err != nil {
		return fmt.Errorf("unable to get AWS Marketplace image change set %s: %w", changeSetID, err)
	}
	if cs.Status.Terminal() {
		return nil
	}
	var seller app.AppAWSMarketplaceConfig
	if cs.AppConfigID != "" {
		if err := a.db.WithContext(ctx).Where(app.AppAWSMarketplaceConfig{
			OrgID: cs.OrgID, AppID: cs.AppID, AppConfigID: cs.AppConfigID,
		}).First(&seller).Error; err != nil {
			return fmt.Errorf("unable to get AWS Marketplace seller config: %w", err)
		}
	} else {
		current, err := listings.LatestSellerConfig(ctx, a.db, cs.AppID)
		if err != nil {
			return err
		}
		seller = *current
	}
	cfg, err := a.helpers.MarketplaceSellerAWSConfig(ctx, cs.OrgID, seller.SellerCloudConnectionID)
	if err != nil {
		return fmt.Errorf("unable to load AWS Marketplace seller credentials: %w", err)
	}
	_, err = listings.RefreshChangeSet(ctx, a.db, a.l, awsmarketplace.NewCatalog(cfg), &cs, 30*time.Second)
	if err != nil && retry.NewStandard().IsErrorRetryable(err) {
		return nil
	}
	return err
}

// @temporal-gen-v2 activity
// @max-retries 3
func (a *Activities) ResolveMarketplaceOCIArtifact(ctx context.Context, req *ResolveMarketplaceOCIArtifactRequest) (*ResolveMarketplaceOCIArtifactResponse, error) {
	if req == nil || req.InstallID == "" || req.InstallDeployID == "" {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}

	ctx = routing.WithoutReplica(ctx)
	var install app.Install
	if err := a.db.WithContext(ctx).
		Table("installs").
		Select("id", "org_id", "app_id", "app_config_id", "labels").
		Where("id = ? AND deleted_at = 0", req.InstallID).
		Scan(&install).Error; err != nil {
		return nil, fmt.Errorf("unable to get install: %w", err)
	}
	if install.ID == "" {
		return nil, fmt.Errorf("install %s not found", req.InstallID)
	}
	if !app.IsAWSMarketplaceInstall(&install) {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}
	var deploy app.InstallDeploy
	if err := a.db.WithContext(ctx).
		Where(app.InstallDeploy{ID: req.InstallDeployID, OrgID: install.OrgID}).
		First(&deploy).Error; err != nil {
		return nil, fmt.Errorf("unable to get install deploy: %w", err)
	}

	var build app.ComponentBuild
	if err := a.db.WithContext(ctx).
		Preload("ComponentConfigConnection.ExternalImageComponentConfig").
		Where(app.ComponentBuild{ID: deploy.ComponentBuildID, OrgID: install.OrgID}).
		First(&build).Error; err != nil {
		return nil, fmt.Errorf("unable to get component build: %w", err)
	}

	enabled, err := a.features.OrgHasFeature(ctx, install.OrgID, app.OrgFeatureAWSMarketplace)
	if err != nil {
		return nil, fmt.Errorf("unable to check aws-marketplace feature: %w", err)
	}
	if build.ComponentConfigConnection.Type.IsImage() || build.MarketplaceRepository != "" || build.MarketplaceChangeSetID != "" {
		var mpCfg app.AppAWSMarketplaceConfig
		if build.MarketplaceRepository != "" && !build.MarketplaceScanFailed {
			appCfgID := generics.FirstNonEmptyString(deploy.AppConfigID, install.AppConfigID)
			if appCfgID == "" {
				return nil, fmt.Errorf("missing app config for AWS Marketplace build %s", build.ID)
			}
			if err := a.db.WithContext(ctx).Where(app.AppAWSMarketplaceConfig{
				OrgID: install.OrgID, AppID: install.AppID, AppConfigID: appCfgID,
			}).First(&mpCfg).Error; err != nil {
				return nil, fmt.Errorf("unable to get AWS Marketplace config: %w", err)
			}
		}
		res, err := marketplaceImageSource(&mpCfg, &build)
		if err != nil {
			return nil, err
		}
		if !enabled && (res.Pending || res.CopySource) {
			return nil, fmt.Errorf("AWS Marketplace is not enabled for image build %s", build.ID)
		}
		if res.Pending {
			if err := a.refreshMarketplaceImageScan(ctx, &install, build.MarketplaceChangeSetID); err != nil {
				a.l.Warn("unable to refresh AWS Marketplace image scan", zap.String("build_id", build.ID), zap.Error(err))
				res.RefreshError = err.Error()
			}
		}
		return res, nil
	}
	if !enabled {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}

	if build.MarketplaceRepository != "" && strings.HasPrefix(build.MarketplaceDigest, "sha256:") {
		outputs, ok := app.ResolveMarketplaceOCIOutputs(&install, &build)
		if ok {
			return &ResolveMarketplaceOCIArtifactResponse{
				Resolved: true,
				Outputs:  outputs,
			}, nil
		}
	}

	installState, err := a.GetInstallState(ctx, &GetInstallStateRequest{InstallID: install.ID})
	if err != nil {
		return nil, fmt.Errorf("unable to get install state: %w", err)
	}
	if installState == nil {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}
	stateData, err := installState.AsMap()
	if err != nil {
		return nil, fmt.Errorf("unable to read install state: %w", err)
	}
	ecrRepo, err := render.RenderV2("{{.nuon.sandbox.outputs.ecr.repository_url}}", stateData)
	if err == nil && strings.TrimSpace(ecrRepo) != "" {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}

	client := orgregistry.New(a.v, a.db, a.cfg)
	orgRepo, err := client.Repository(ctx, install.AppID)
	if err != nil {
		return nil, fmt.Errorf("unable to get org registry repository: %w", err)
	}
	if strings.TrimSpace(orgRepo.Repository) == "" {
		return &ResolveMarketplaceOCIArtifactResponse{}, nil
	}

	repository := orgRepo.LoginServer + "/" + orgRepo.Repository
	tag := generics.FirstNonEmptyString(build.SourceDigest, build.ID)
	ref := repository + ":" + build.ID
	if strings.HasPrefix(build.SourceDigest, "sha256:") {
		ref = repository + "@" + build.SourceDigest
	}
	return &ResolveMarketplaceOCIArtifactResponse{
		Resolved: true,
		Outputs: state.OCIArtifactOutputs{
			Repository: repository,
			Tag:        tag,
			Ref:        ref,
			DisplayTag: build.ID,
			Digest:     build.SourceDigest,
			MediaType:  build.SourceMediaType,
			URLs:       []string{ref},
		},
	}, nil
}

func reportMarketplaceSource(ctx workflow.Context, deployID, description string) {
	if workflow.GetVersion(ctx, marketplaceSourceStatusChange, workflow.DefaultVersion, 1) == workflow.DefaultVersion {
		return
	}
	if err := AwaitUpdateDeployStatus(ctx, UpdateDeployStatusRequest{
		DeployID: deployID, Status: app.InstallDeployStatusSyncing, StatusDescription: description, SkipStatusSync: true,
	}); err != nil {
		workflow.GetLogger(ctx).Warn("unable to report AWS Marketplace source", "deploy_id", deployID, "error", err)
	}
	if !logMarketplaceSource(ctx, description) {
		return
	}
	if err := statusactivities.AwaitUpdateDeployStatusV2(ctx, statusactivities.UpdateDeployStatusV2Request{
		DeployID: deployID, Status: app.Status(app.InstallDeployStatusSyncing), StatusDescription: description, SkipStatusSync: true,
	}); err != nil {
		workflow.GetLogger(ctx).Warn("unable to report AWS Marketplace source", "deploy_id", deployID, "error", err)
	}
}

// logMarketplaceSource writes to the step's log stream, and reports whether this
// workflow also sets the status that the dashboard reads.
func logMarketplaceSource(ctx workflow.Context, description string) bool {
	if l, err := log.WorkflowLogger(ctx); err == nil {
		l.Info(description)
	}
	return workflow.GetVersion(ctx, "marketplace-source-status-v2", workflow.DefaultVersion, 1) != workflow.DefaultVersion
}
