package plan

import (
	"strings"
	"time"

	"go.temporal.io/sdk/workflow"
	"go.uber.org/zap"

	"github.com/pkg/errors"

	"github.com/nuonco/nuon/pkg/generics"
	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/plugins/configs"
	"github.com/nuonco/nuon/pkg/types/state"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers/installregistry"
	"github.com/nuonco/nuon/services/ctl-api/internal/app/installs/worker/activities"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/log"
)

// Placeholder identity for a sandboxed sync with no pullable source image.
const (
	fakeSyncLoginServer = "registry.example.com"
	fakeSyncRepository  = fakeSyncLoginServer + "/nuon/app-service"
	fakeSyncTag         = "v1.2.3"
)

func MarketplaceSyncOptions(install *app.Install) *workflow.ChildWorkflowOptions {
	if !app.IsAWSMarketplaceInstall(install) {
		return nil
	}
	return &workflow.ChildWorkflowOptions{WorkflowExecutionTimeout: activities.MarketplaceScanTimeout + 5*time.Minute}
}

func syncsFromMarketplace(version workflow.Version, component app.ComponentType, deploy app.InstallDeployType) bool {
	switch version {
	case workflow.DefaultVersion, 1:
		return false
	case 2:
		return component.IsImage()
	}
	return deploy != app.InstallDeployTypeTeardown
}

func (p *Planner) createSyncPlan(ctx workflow.Context, req *CreateSyncPlanRequest) (*plantypes.SyncOCIPlan, error) {
	version := workflow.GetVersion(ctx, "sync-plan-skip-marketplace-resolve", workflow.DefaultVersion, 3)
	if version == workflow.DefaultVersion {
		pln, err := p.legacyMarketplaceSyncPlan(ctx, req)
		if err != nil || pln != nil {
			return pln, err
		}
	}

	deploy, err := activities.AwaitGetDeployByDeployID(ctx, req.InstallDeployID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install deploy")
	}

	compBuild, err := activities.AwaitGetComponentBuildByComponentBuildID(ctx, deploy.ComponentBuildID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get component build")
	}

	var marketplaceSource *state.OCIArtifactOutputs
	if syncsFromMarketplace(version, compBuild.ComponentConfigConnection.Type, deploy.Type) {
		res, err := activities.WaitForMarketplaceOCIArtifact(ctx, &activities.ResolveMarketplaceOCIArtifactRequest{
			InstallID: req.InstallID, InstallDeployID: req.InstallDeployID,
		}, activities.MarketplaceScanTimeout)
		if err != nil {
			return nil, errors.Wrap(err, "unable to resolve AWS Marketplace image source")
		}
		if res.CopySource {
			marketplaceSource = &res.Outputs
		}
	}
	var srcCfg *configs.OCIRegistryRepository
	if marketplaceSource == nil {
		srcCfg, err = p.getOrgRegistryRepositoryConfig(ctx, req.InstallID, req.InstallDeployID, false)
		if err != nil {
			return nil, errors.Wrap(err, "unable to get org registry repository")
		}
	}

	install, err := activities.AwaitGetByInstallID(ctx, req.InstallID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install")
	}

	appCfg, err := activities.AwaitGetAppConfigByID(ctx, install.AppConfigID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get app config")
	}

	stack, err := activities.AwaitGetInstallStackByInstallID(ctx, req.InstallID)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install stack")
	}

	installState, err := activities.AwaitGetInstallState(ctx, activities.PlanStateRequest(install.ID, deploy.InstallWorkflow))
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install state")
	}

	l, err := log.WorkflowLogger(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get logger")
	}

	roleSelection, _, err := p.getRoleForDeploy(ctx, l, appCfg, deploy, compBuild, stack, installState)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get role for deploy")
	}

	dstCfg, err := p.getInstallRegistryRepositoryConfig(ctx, deploy, compBuild, appCfg, stack, installState, roleSelection)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get install registry repository")
	}

	return p.RenderSyncOCIPlan(l, &RenderSyncOCIPlanInput{
		Deploy:            deploy,
		CompBuild:         compBuild,
		Install:           install,
		SrcCfg:            srcCfg,
		DstCfg:            dstCfg,
		MarketplaceSource: marketplaceSource,
	})
}

func (p *Planner) legacyMarketplaceSyncPlan(ctx workflow.Context, req *CreateSyncPlanRequest) (*plantypes.SyncOCIPlan, error) {
	mpRes, mpErr := activities.MaybeResolveMarketplaceOCIArtifact(ctx, &activities.ResolveMarketplaceOCIArtifactRequest{
		InstallID:       req.InstallID,
		InstallDeployID: req.InstallDeployID,
	})
	if mpErr != nil {
		return nil, errors.Wrap(mpErr, "unable to resolve aws marketplace artifact")
	}
	if mpRes != nil && mpRes.Resolved {
		loginServer, _, _ := strings.Cut(mpRes.Outputs.Repository, "/")
		return &plantypes.SyncOCIPlan{
			Src: &configs.OCIRegistryRepository{
				Plugin:      "oci",
				Repository:  mpRes.Outputs.Repository,
				LoginServer: loginServer,
			},
			SrcTag: mpRes.Outputs.Digest,
			Dst: &configs.OCIRegistryRepository{
				Plugin:      "oci",
				Repository:  mpRes.Outputs.Repository,
				LoginServer: loginServer,
			},
			DstTag: mpRes.Outputs.Tag,
			SandboxMode: &plantypes.SandboxMode{
				Enabled: true,
				Outputs: map[string]any{"image": mpRes.Outputs},
			},
		}, nil
	}
	return nil, nil
}

// RenderSyncOCIPlanInput carries the already-loaded data a sync OCI plan is rendered from.
type RenderSyncOCIPlanInput struct {
	Deploy            *app.InstallDeploy
	CompBuild         *app.ComponentBuild
	Install           *app.Install
	SrcCfg            *configs.OCIRegistryRepository
	DstCfg            *configs.OCIRegistryRepository
	MarketplaceSource *state.OCIArtifactOutputs
}

// RenderSyncOCIPlan renders a sync OCI plan from already-loaded inputs.
func (p *Planner) RenderSyncOCIPlan(l *zap.Logger, in *RenderSyncOCIPlanInput) (*plantypes.SyncOCIPlan, error) {
	// For image-type builds with source-identity recorded, copy the
	// artifact by digest and tag the install-registry copy with the
	// resolved tag instead of an internal ID. Fall back to installRegistryTag
	// for non-image components and image builds without source identity.
	srcTag := in.Deploy.ComponentBuildID
	if in.CompBuild.SourceDigest != "" {
		srcTag = in.CompBuild.SourceDigest
	}
	src := in.SrcCfg
	if source := in.MarketplaceSource; source != nil && app.IsAWSMarketplaceInstall(in.Install) {
		if source.Digest == "" || (in.CompBuild.SourceDigest != "" && source.Digest != in.CompBuild.SourceDigest) {
			return nil, errors.New("AWS Marketplace image digest does not match the sync build")
		}
		srcTag = source.Digest
		if in.DstCfg.ECRAuth == nil || strings.TrimSpace(in.DstCfg.Repository) == "" {
			return nil, errors.New("AWS Marketplace image sync requires an install ECR repository and deploy role")
		}
		auth := *in.DstCfg.ECRAuth
		auth.Region = app.AWSMarketplaceECRRegion
		src = &configs.OCIRegistryRepository{
			Plugin: "oci", RegistryType: configs.OCIRegistryTypeECR,
			Repository: source.Repository, LoginServer: app.AWSMarketplaceECRDomain,
			Region: app.AWSMarketplaceECRRegion, ECRAuth: &auth,
		}
	}
	if src == nil {
		return nil, errors.New("missing OCI sync source")
	}
	dstTag := installregistry.Tag(
		in.Deploy.ComponentName,
		installRegistryTag(in.Deploy),
		in.CompBuild.SourceDigest,
		in.CompBuild.ResolvedTag,
		in.DstCfg.RegistryType == configs.OCIRegistryTypeECR,
	)

	pln := &plantypes.SyncOCIPlan{
		Src:    src,
		SrcTag: srcTag,

		DstTag: dstTag,
		Dst:    in.DstCfg,
	}

	if in.Install.SandboxMode.Bool {
		pln.SandboxMode = &plantypes.SandboxMode{
			Enabled: true,
			Outputs: sandboxSyncOutputs(in.CompBuild),
		}
	}

	return pln, nil
}

// sandboxSyncOutputs decides what a sandboxed image sync reports as the artifact
// it synced. A component sourcing a public image reports that image at its real
// tag, so the install's outputs name the artifact the component actually points
// at rather than a fabricated registry. Anything Nuon builds, and any source
// behind registry credentials the sandbox never mints, keeps the placeholder.
func sandboxSyncOutputs(build *app.ComponentBuild) map[string]any {
	cfg := build.ComponentConfigConnection.ExternalImageComponentConfig
	if cfg == nil || cfg.ImageURL == "" {
		return plantypes.FakeOCISyncOutputs(fakeSyncRepository, fakeSyncTag)
	}
	if cfg.AWSECRImageConfig != nil || cfg.GCPGARImageConfig != nil || cfg.AzureACRImageConfig != nil {
		return plantypes.FakeOCISyncOutputs(fakeSyncRepository, fakeSyncTag)
	}

	// A config carrying only an update_policy has no tag until a real build
	// resolves one against the source registry, which a sandbox never does.
	tag := generics.FirstNonEmptyString(build.ResolvedTag, cfg.Tag)
	if tag == "" {
		return plantypes.FakeOCISyncOutputs(fakeSyncRepository, fakeSyncTag)
	}

	return plantypes.FakePublicOCISyncOutputs(cfg.ImageURL, tag)
}
