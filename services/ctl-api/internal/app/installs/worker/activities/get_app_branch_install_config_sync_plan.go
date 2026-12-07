package activities

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	pkgconfig "github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/config/syncer/installs"
)

type GetAppBranchInstallConfigSyncPlanInput struct {
	InstallID      string `json:"install_id" validate:"required"`
	NewAppConfigID string `json:"new_app_config_id" validate:"required"`
	AppBranchRunID string `json:"app_branch_run_id,omitempty"`
}

// GetAppBranchInstallConfigSyncPlanOutput describes whether and how to sync an install config. SkipReason is one of
// not_managed, feature_off, no_installs_repo, or no_app_branch when Enabled is false.
type GetAppBranchInstallConfigSyncPlanOutput struct {
	Enabled      bool   `json:"enabled"`
	SkipReason   string `json:"skip_reason,omitempty"`
	AppBranchID  string `json:"app_branch_id,omitempty"`
	VCSType      string `json:"vcs_type,omitempty"`
	VCSConfigID  string `json:"vcs_config_id,omitempty"`
	Repo         string `json:"repo,omitempty"`
	Branch       string `json:"branch,omitempty"`
	InstallsDir  string `json:"installs_dir,omitempty"`
	CommitSHA    string `json:"commit_sha,omitempty"`
	CommitSource string `json:"commit_source,omitempty"`
}

const (
	syncPlanSkipNotManaged    = "not_managed"
	syncPlanSkipFeatureOff    = "feature_off"
	syncPlanSkipNoInstallRepo = "no_installs_repo"
	syncPlanSkipNoAppBranch   = "no_app_branch"

	syncPlanVCSConnected = "connected"
	syncPlanVCSPublic    = "public"

	syncPlanCommitSourceRun    = "app_branch_run"
	syncPlanCommitSourceLatest = "latest"
)

// latestInstallsCommitSHA fetches the head commit SHA of the installs repo. It is a variable so tests can fake it.
var latestInstallsCommitSHA = func(ctx context.Context, a *Activities, c *app.ConnectedGithubVCSConfig, p *app.PublicGitVCSConfig) (string, error) {
	if c != nil {
		commit, err := a.vcsHelpers.GetConnectedGithubVCSConfigLatestCommit(ctx, c)
		if err != nil {
			return "", err
		}
		return commit.GetSHA(), nil
	}
	commit, err := a.vcsHelpers.GetPublicGitVCSConfigLatestCommit(ctx, p)
	if err != nil {
		return "", err
	}
	return commit.GetSHA(), nil
}

// @temporal-gen-v2 activity
// @start-to-close-timeout 1m
func (a *Activities) GetAppBranchInstallConfigSyncPlan(ctx context.Context, in *GetAppBranchInstallConfigSyncPlanInput) (*GetAppBranchInstallConfigSyncPlanOutput, error) {
	var install app.Install
	if err := a.db.WithContext(ctx).First(&install, "id = ?", in.InstallID).Error; err != nil {
		return nil, fmt.Errorf("unable to load install: %w", err)
	}

	if !installs.IsInstallConfigManaged(install.Metadata) {
		return &GetAppBranchInstallConfigSyncPlanOutput{SkipReason: syncPlanSkipNotManaged}, nil
	}

	enabled, err := a.features.OrgHasFeature(ctx, install.OrgID, app.OrgFeatureAppInstallSyncing)
	if err != nil {
		return nil, fmt.Errorf("unable to check install syncing feature: %w", err)
	}
	if !enabled {
		return &GetAppBranchInstallConfigSyncPlanOutput{SkipReason: syncPlanSkipFeatureOff}, nil
	}

	vcsType, repo, branch, dir, err := a.installsRepo(ctx, install.AppID, in.NewAppConfigID)
	if err != nil {
		return nil, err
	}
	if repo == "" {
		return &GetAppBranchInstallConfigSyncPlanOutput{SkipReason: syncPlanSkipNoInstallRepo}, nil
	}
	if dir == "" {
		dir = "."
	}

	out := &GetAppBranchInstallConfigSyncPlanOutput{
		Enabled: true, VCSType: vcsType, Repo: repo, Branch: branch, InstallsDir: dir,
	}

	var connected *app.ConnectedGithubVCSConfig
	var public *app.PublicGitVCSConfig
	if vcsType == syncPlanVCSConnected {
		var cfg app.ConnectedGithubVCSConfig
		err := a.db.WithContext(ctx).Preload("VCSConnection").
			Where(app.ConnectedGithubVCSConfig{Repo: repo, OrgID: install.OrgID}).
			Order("created_at DESC").Limit(1).Find(&cfg).Error
		if err != nil {
			return nil, fmt.Errorf("unable to find VCS config for repo %s: %w", repo, err)
		}
		if cfg.ID == "" {
			return &GetAppBranchInstallConfigSyncPlanOutput{SkipReason: syncPlanSkipNoInstallRepo}, nil
		}
		connected = &cfg
		out.VCSConfigID = cfg.ID
	} else {
		var cfg app.PublicGitVCSConfig
		if err := a.db.WithContext(ctx).
			Where(app.PublicGitVCSConfig{Repo: repo, OrgID: install.OrgID}).
			Order("created_at DESC").Limit(1).Find(&cfg).Error; err != nil {
			return nil, fmt.Errorf("unable to find public VCS config for repo %s: %w", repo, err)
		}
		if cfg.ID == "" {
			return &GetAppBranchInstallConfigSyncPlanOutput{SkipReason: syncPlanSkipNoInstallRepo}, nil
		}
		out.VCSConfigID = cfg.ID
		public = &app.PublicGitVCSConfig{Repo: repo, Branch: branch, Directory: dir}
	}

	if in.AppBranchRunID != "" {
		var run app.AppBranchRun
		if err := a.db.WithContext(ctx).
			Preload("AppBranchConfig.ConnectedGithubVCSConfig").
			Preload("AppBranchConfig.PublicGitVCSConfig").
			Preload("VCSConnectionCommit").
			First(&run, "id = ?", in.AppBranchRunID).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, fmt.Errorf("unable to load app branch run: %w", err)
			}
		} else {
			out.AppBranchID = run.AppBranchID
			if run.VCSConnectionCommit != nil && run.VCSConnectionCommit.SHA != "" &&
				strings.EqualFold(runBranchRepo(&run), repo) {
				out.CommitSHA = run.VCSConnectionCommit.SHA
				out.CommitSource = syncPlanCommitSourceRun
				return out, nil
			}
		}
	}

	if out.AppBranchID == "" {
		out.AppBranchID = install.AppBranchID.String
	}
	if out.AppBranchID == "" {
		return &GetAppBranchInstallConfigSyncPlanOutput{SkipReason: syncPlanSkipNoAppBranch}, nil
	}

	sha, err := latestInstallsCommitSHA(ctx, a, connected, public)
	if err != nil {
		return nil, fmt.Errorf("unable to fetch latest installs commit: %w", err)
	}
	out.CommitSHA = sha
	out.CommitSource = syncPlanCommitSourceLatest
	return out, nil
}

func runBranchRepo(run *app.AppBranchRun) string {
	if c := run.AppBranchConfig.ConnectedGithubVCSConfig; c != nil {
		return c.Repo
	}
	if p := run.AppBranchConfig.PublicGitVCSConfig; p != nil {
		return p.Repo
	}
	return ""
}

// installsRepo returns the installs repo for an app: the latest app_installs_configs row first, then the
// installs block of the new app config's intermediate config (never the app's latest config).
func (a *Activities) installsRepo(ctx context.Context, appID, newAppConfigID string) (vcsType, repo, branch, dir string, err error) {
	var row app.AppInstallsConfig
	if err := a.db.WithContext(ctx).Where(app.AppInstallsConfig{AppID: appID}).
		Order("created_at DESC").Limit(1).Find(&row).Error; err != nil {
		return "", "", "", "", fmt.Errorf("unable to load installs config: %w", err)
	}
	if row.ID != "" && row.Repo != "" {
		return row.VCSType, row.Repo, row.Branch, row.Directory, nil
	}

	var cfg app.AppConfig
	if err := a.db.WithContext(ctx).First(&cfg, "id = ?", newAppConfigID).Error; err != nil {
		return "", "", "", "", fmt.Errorf("unable to load new app config: %w", err)
	}
	if cfg.IntermediateConfig == nil || !cfg.IntermediateConfig.IsSet() {
		return "", "", "", "", nil
	}
	raw, err := cfg.IntermediateConfig.Get(ctx)
	if err != nil || raw == "" {
		return "", "", "", "", nil
	}
	var parsed pkgconfig.AppConfig
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil || parsed.InstallsConfig == nil {
		return "", "", "", "", nil
	}
	ic := parsed.InstallsConfig
	if ic.ConnectedRepo != nil {
		return syncPlanVCSConnected, ic.ConnectedRepo.Repo, ic.ConnectedRepo.Branch, ic.ConnectedRepo.Directory, nil
	}
	if ic.PublicRepo != nil {
		return syncPlanVCSPublic, ic.PublicRepo.Repo, ic.PublicRepo.Branch, ic.PublicRepo.Directory, nil
	}
	return "", "", "", "", nil
}
