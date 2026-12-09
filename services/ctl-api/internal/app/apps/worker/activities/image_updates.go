package activities

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"strconv"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/pkg/oci/updatepolicy"
	"github.com/nuonco/nuon/pkg/publicnet"
	runneroci "github.com/nuonco/nuon/pkg/runner/oci"
	"github.com/nuonco/nuon/pkg/temporal/temporalzap"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	appshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	cloudconnectionshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/cloud-connections/helpers"
	installshelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/buildselection"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins"
)

const componentScanTimeout = 60 * time.Second

type ScanAppImageUpdatesRequest struct {
	AppID string `validate:"required"`
}

type ImageUpdateComponent struct {
	ComponentID  string `json:"component_id"`
	ConnectionID string `json:"connection_id"`
	ImageURL     string `json:"image_url"`
	Policy       string `json:"update_policy"`
	Tag          string `json:"tag"`
	Digest       string `json:"digest"`
	OldDigest    string `json:"old_digest"`
}

type BranchImageUpdates struct {
	OrgID       string                 `json:"org_id" validate:"required"`
	AppID       string                 `json:"app_id" validate:"required"`
	AppBranchID string                 `json:"app_branch_id" validate:"required"`
	Components  []ImageUpdateComponent `json:"components" validate:"required,min=1,dive"`
}

type ImageUpdateSkip struct {
	ComponentConfigConnectionID string `json:"component_config_connection_id"`
	ComponentID                 string `json:"component_id"`
	Reason                      string `json:"reason"`
}

type ScanAppImageUpdatesResponse struct {
	Branches []BranchImageUpdates
	Skipped  []ImageUpdateSkip
}

type imageScanKey struct {
	ImageURL                 string
	UpdatePolicy             string
	RegistryType             string
	Region                   string
	LoginServer              string
	IAMRoleARN               string
	ServiceAccountEmail      string
	WorkloadIdentityProvider string
	CloudConnectionID        string
}

type imageScanResult struct {
	tag        string
	digest     string
	skipReason string
}

func makeImageScanKey(cfg *app.ExternalImageComponentConfig) imageScanKey {
	key := imageScanKey{
		ImageURL:     cfg.ImageURL,
		UpdatePolicy: cfg.UpdatePolicy,
	}
	switch {
	case cfg.AWSECRImageConfig != nil:
		key.RegistryType = "ecr"
		key.Region = cfg.AWSECRImageConfig.AWSRegion
		key.IAMRoleARN = cfg.AWSECRImageConfig.IAMRoleARN
		key.CloudConnectionID = cfg.AWSECRImageConfig.CloudConnectionID
	case cfg.GCPGARImageConfig != nil:
		key.RegistryType = "gar"
		key.Region = cfg.GCPGARImageConfig.GCPRegion
		key.ServiceAccountEmail = cfg.GCPGARImageConfig.ServiceAccountEmail
		key.WorkloadIdentityProvider = cfg.GCPGARImageConfig.WorkloadIdentityProvider
		key.CloudConnectionID = cfg.GCPGARImageConfig.CloudConnectionID
	case cfg.AzureACRImageConfig != nil:
		key.RegistryType = "acr"
		key.LoginServer = cfg.AzureACRImageConfig.RegistryURL
		key.CloudConnectionID = cfg.AzureACRImageConfig.CloudConnectionID
	default:
		key.RegistryType = "public"
	}
	return key
}

func hasPrivateRegistryConfig(cfg *app.ExternalImageComponentConfig) bool {
	return cfg.AWSECRImageConfig != nil || cfg.GCPGARImageConfig != nil || cfg.AzureACRImageConfig != nil
}

func dailyPublicSweepHour(appID string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(appID))
	return int(h.Sum32() % 24)
}

// @temporal-gen-v2 activity
func (a *Activities) ScanAppImageUpdates(ctx context.Context, req ScanAppImageUpdatesRequest) (*ScanAppImageUpdatesResponse, error) {
	if err := a.v.Struct(req); err != nil {
		return nil, temporal.NewNonRetryableApplicationError("invalid scan app image updates request", "invalid_request", err)
	}
	l := temporalzap.GetActivityLogger(ctx).With(zap.String("app_id", req.AppID))

	var appRec app.App
	if err := a.db.WithContext(ctx).Preload("Org").Where(app.App{ID: req.AppID}).First(&appRec).Error; err != nil {
		return nil, fmt.Errorf("unable to load app: %w", err)
	}
	if appRec.Org == nil {
		return nil, fmt.Errorf("unable to load org %s for app %s", appRec.OrgID, req.AppID)
	}
	if appRec.Org.SandboxMode {
		return &ScanAppImageUpdatesResponse{}, nil
	}

	var branches []app.AppBranch
	if err := a.db.WithContext(ctx).Where(app.AppBranch{AppID: req.AppID}).Order("id").Find(&branches).Error; err != nil {
		return nil, fmt.Errorf("unable to load app branches: %w", err)
	}

	scanPublic := time.Now().UTC().Hour() == dailyPublicSweepHour(req.AppID)
	resp := &ScanAppImageUpdatesResponse{}
	scanCache := make(map[imageScanKey]imageScanResult)
	for _, branch := range branches {
		components, skipped, err := a.scanBranchImageUpdates(ctx, &branch, scanCache, scanPublic)
		if err != nil {
			l.Warn("unable to scan branch image updates", zap.String("app_branch_id", branch.ID), zap.Error(err))
			resp.Skipped = append(resp.Skipped, ImageUpdateSkip{Reason: err.Error()})
			continue
		}
		if len(components) > 0 {
			resp.Branches = append(resp.Branches, BranchImageUpdates{
				OrgID:       branch.OrgID,
				AppID:       branch.AppID,
				AppBranchID: branch.ID,
				Components:  components,
			})
		}
		resp.Skipped = append(resp.Skipped, skipped...)
	}
	l.Info("scanned app image updates", zap.Int("branches", len(branches)), zap.Int("branches_with_updates", len(resp.Branches)), zap.Int("skipped", len(resp.Skipped)), zap.Bool("scan_public", scanPublic))
	return resp, nil
}

func (a *Activities) scanBranchImageUpdates(ctx context.Context, branch *app.AppBranch, scanCache map[imageScanKey]imageScanResult, scanPublic bool) ([]ImageUpdateComponent, []ImageUpdateSkip, error) {
	run, err := a.installHelpers.LatestDeployableAppBranchRun(ctx, branch.ID)
	if errors.Is(err, installshelpers.ErrNoDeployableAppBranchRun) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("unable to load latest deployable run for branch %s: %w", branch.ID, err)
	}

	var appCfg app.AppConfig
	if err := a.db.WithContext(ctx).Where(app.AppConfig{ID: run.AppConfigID}).First(&appCfg).Error; err != nil {
		return nil, nil, fmt.Errorf("unable to load app config %s for branch %s: %w", run.AppConfigID, branch.ID, err)
	}
	if !appCfg.BuildsPinned {
		return nil, nil, nil
	}

	var cccs []app.ComponentConfigConnection
	if err := a.db.WithContext(ctx).
		Preload("ExternalImageComponentConfig").
		Preload("ExternalImageComponentConfig.AWSECRImageConfig").
		Preload("ExternalImageComponentConfig.GCPGARImageConfig").
		Preload("ExternalImageComponentConfig.AzureACRImageConfig").
		Where(app.ComponentConfigConnection{AppConfigID: appCfg.ID}).
		Find(&cccs).Error; err != nil {
		return nil, nil, fmt.Errorf("unable to load component config connections for app config %s: %w", appCfg.ID, err)
	}

	var policyCCCs []app.ComponentConfigConnection
	for _, ccc := range cccs {
		cfg := ccc.ExternalImageComponentConfig
		if cfg == nil || cfg.UpdatePolicy == "" {
			continue
		}
		if !scanPublic && !hasPrivateRegistryConfig(cfg) {
			continue
		}
		policyCCCs = append(policyCCCs, ccc)
	}
	if len(policyCCCs) == 0 {
		return nil, nil, nil
	}

	selected, err := buildselection.Components(ctx, a.db, policyCCCs)
	if err != nil {
		return nil, nil, fmt.Errorf("unable to load selected builds for app config %s: %w", appCfg.ID, err)
	}
	selectedIDs := make([]string, 0, len(selected))
	for _, build := range selected {
		selectedIDs = append(selectedIDs, build.ID)
	}
	var builds []app.ComponentBuild
	if len(selectedIDs) > 0 {
		if err := a.db.WithContext(ctx).Where("id IN ?", selectedIDs).Find(&builds).Error; err != nil {
			return nil, nil, fmt.Errorf("unable to load selected component builds: %w", err)
		}
	}
	buildByID := make(map[string]app.ComponentBuild, len(builds))
	for _, build := range builds {
		buildByID[build.ID] = build
	}

	components := make([]ImageUpdateComponent, 0, len(policyCCCs))
	var skipped []ImageUpdateSkip
	for _, ccc := range policyCCCs {
		skip := func(reason string) {
			skipped = append(skipped, ImageUpdateSkip{ComponentConfigConnectionID: ccc.ID, ComponentID: ccc.ComponentID, Reason: reason})
		}

		build, ok := selected[ccc.ID]
		if !ok {
			skip("no selected build")
			continue
		}
		b, ok := buildByID[build.ID]
		if !ok || b.SourceDigest == "" {
			skip("selected build has no source digest")
			continue
		}

		cfg := ccc.ExternalImageComponentConfig
		key := makeImageScanKey(cfg)
		res, cached := scanCache[key]
		if !cached {
			res.tag, res.digest, res.skipReason = a.resolveComponentImageUpdate(ctx, branch.OrgID, cfg)
			scanCache[key] = res
		}
		if res.skipReason != "" {
			skip(res.skipReason)
			continue
		}
		if res.digest == b.SourceDigest {
			continue
		}

		components = append(components, ImageUpdateComponent{
			ComponentID:  ccc.ComponentID,
			ConnectionID: ccc.ID,
			ImageURL:     cfg.ImageURL,
			Policy:       cfg.UpdatePolicy,
			Tag:          res.tag,
			Digest:       res.digest,
			OldDigest:    b.SourceDigest,
		})
	}
	return components, skipped, nil
}

func (a *Activities) resolveComponentImageUpdate(ctx context.Context, orgID string, cfg *app.ExternalImageComponentConfig) (string, string, string) {
	compCtx, cancel := context.WithTimeout(ctx, componentScanTimeout)
	defer cancel()

	source, err := a.cloudConnectionHelpers.ExternalImageSourceRepository(cfg)
	if err != nil {
		return "", "", err.Error()
	}
	authorized, err := cloudconnectionshelpers.AuthorizeExternalImageSource(compCtx, a.cloudConnectionHelpers, source, orgID, cfg)
	if err != nil {
		return "", "", fmt.Sprintf("unable to authorize source: %v", err)
	}
	if !authorized {
		return "", "", "no cloud connection authorizes this source from the control plane"
	}

	repo, err := runneroci.GetRepo(publicnet.WithPublicOnly(compCtx), source)
	if err != nil {
		return "", "", fmt.Sprintf("unable to get registry repository: %v", err)
	}
	var tags []string
	if err := repo.Tags(compCtx, "", func(page []string) error {
		if err := compCtx.Err(); err != nil {
			return err
		}
		tags = append(tags, page...)
		return nil
	}); err != nil {
		return "", "", fmt.Sprintf("unable to list tags: %v", err)
	}
	tag, err := updatepolicy.SelectHighestMatching(tags, cfg.UpdatePolicy)
	if err != nil {
		return "", "", fmt.Sprintf("update_policy matched no tags: %v", err)
	}
	desc, err := repo.Resolve(compCtx, tag)
	if err != nil {
		return "", "", fmt.Sprintf("unable to resolve tag %q: %v", tag, err)
	}
	return tag, string(desc.Digest), ""
}

type TriggerImageUpdateBranchRunRequest struct {
	Branch BranchImageUpdates `validate:"required"`
}

type TriggerImageUpdateBranchRunResponse struct {
	RunID      string `json:"run_id"`
	WorkflowID string `json:"workflow_id"`
}

// @temporal-gen-v2 activity
func (a *Activities) TriggerImageUpdateBranchRun(ctx context.Context, req TriggerImageUpdateBranchRunRequest) (*TriggerImageUpdateBranchRunResponse, error) {
	if err := a.v.Struct(req); err != nil {
		return nil, temporal.NewNonRetryableApplicationError("invalid trigger image update branch run request", "invalid_request", err)
	}
	b := req.Branch
	ctx = cctx.SetOrgIDContext(ctx, b.OrgID)
	l := temporalzap.GetActivityLogger(ctx).With(
		zap.String("app_id", b.AppID),
		zap.String("app_branch_id", b.AppBranchID),
		zap.Int("components", len(b.Components)),
	)

	componentsJSON, err := json.Marshal(b.Components)
	if err != nil {
		return nil, fmt.Errorf("unable to encode image update components: %w", err)
	}

	queue, err := a.helpers.QueueClient().GetDefaultQueueByOwner(ctx, b.AppBranchID, plugins.TableName(a.db, app.AppBranch{}))
	if err != nil {
		return nil, fmt.Errorf("unable to resolve target app branch queue: %w", err)
	}

	prefix := "image-update-sweep:" + b.AppBranchID + ":"
	dedupeKey := prefix + activity.GetInfo(ctx).WorkflowExecution.RunID
	var existing app.QueueSignal
	err = a.db.WithContext(ctx).
		Where(app.QueueSignal{QueueID: queue.ID}).
		Where("dedupe_key = ? OR (dedupe_key LIKE ? AND status->>'status' IN ?)", dedupeKey, prefix+"%",
			[]string{string(app.StatusQueued), "in_progress", string(app.StatusInProgress)}).
		Order(clause.OrderBy{Expression: clause.Expr{SQL: "(dedupe_key = ?) DESC", Vars: []any{dedupeKey}}}).
		First(&existing).Error
	if err == nil {
		var run app.AppBranchRun
		if err := a.db.WithContext(ctx).Where(app.AppBranchRun{ID: existing.OwnerID}).First(&run).Error; err != nil {
			return nil, fmt.Errorf("unable to load existing image update run: %w", err)
		}
		workflowID := existing.Workflow.ID
		if run.WorkflowID != nil && *run.WorkflowID != "" {
			workflowID = *run.WorkflowID
		}
		l.Info("reusing existing image update app branch run", zap.String("run_id", run.ID), zap.String("workflow_id", workflowID))
		return &TriggerImageUpdateBranchRunResponse{RunID: run.ID, WorkflowID: workflowID}, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("unable to check existing image update runs: %w", err)
	}

	var branchConfig app.AppBranchConfig
	if err := a.db.WithContext(ctx).Where(app.AppBranchConfig{AppBranchID: b.AppBranchID}).
		Order("config_number DESC").First(&branchConfig).Error; err != nil {
		return nil, fmt.Errorf("unable to resolve target app branch config: %w", err)
	}

	headSHA := ""
	deployableRun, err := a.installHelpers.LatestDeployableAppBranchRun(ctx, b.AppBranchID)
	if err != nil && !errors.Is(err, installshelpers.ErrNoDeployableAppBranchRun) {
		return nil, fmt.Errorf("unable to resolve deployable run for branch %s: %w", b.AppBranchID, err)
	}
	if deployableRun != nil {
		headSHA = deployableRun.HeadSHA
		if deployableRun.VCSConnectionCommitID != nil && *deployableRun.VCSConnectionCommitID != "" {
			var commit app.VCSConnectionCommit
			if err := a.db.WithContext(ctx).Where(app.VCSConnectionCommit{ID: *deployableRun.VCSConnectionCommitID}).First(&commit).Error; err == nil && commit.SHA != "" {
				headSHA = commit.SHA
			}
		}
	}

	triggered, err := a.helpers.TriggerAppBranchRun(ctx, &appshelpers.TriggerAppBranchRunRequest{
		Run: appshelpers.CreateAppBranchRunRequest{
			AppBranchID:       b.AppBranchID,
			AppBranchConfigID: branchConfig.ID,
			HeadSHA:           headSHA,
			Force:             false,
			RunType:           app.AppBranchRunTypeManual,
			EventType:         string(app.AppBranchRunTriggerImageUpdate),
		},
		QueueID:   queue.ID,
		DedupeKey: &dedupeKey,
		Metadata: map[string]string{
			"app_id":                  b.AppID,
			"config_id":               branchConfig.ID,
			"config_number":           strconv.Itoa(branchConfig.ConfigNumber),
			"force":                   "false",
			"event_type":              string(app.AppBranchRunTriggerImageUpdate),
			"image_update_count":      strconv.Itoa(len(b.Components)),
			"image_update_components": string(componentsJSON),
		},
	})
	if err != nil {
		return nil, fmt.Errorf("unable to trigger app branch run: %w", err)
	}

	l.Info("triggered image update app branch run", zap.String("run_id", triggered.Run.ID), zap.String("workflow_id", triggered.Workflow.ID))
	return &TriggerImageUpdateBranchRunResponse{RunID: triggered.Run.ID, WorkflowID: triggered.Workflow.ID}, nil
}
