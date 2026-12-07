package activities

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/config"
	"github.com/nuonco/nuon/pkg/workspace"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/config/syncer/installs"
)

type FetchInstallConfigAtCommitInput struct {
	VCSType     string `json:"vcs_type"`
	VCSConfigID string `json:"vcs_config_id" validate:"required"`
	Repo        string `json:"repo"`
	Branch      string `json:"branch"`
	CommitSHA   string `json:"commit_sha" validate:"required"`
	InstallsDir string `json:"installs_dir"`
	InstallName string `json:"install_name" validate:"required"`
	AppID       string `json:"app_id" validate:"required"`
}

type FetchInstallConfigAtCommitOutput struct {
	Found    bool            `json:"found"`
	Install  *config.Install `json:"install,omitempty"`
	BranchID string          `json:"branch_id,omitempty"`
	FilePath string          `json:"file_path,omitempty"`
}

// @temporal-gen-v2 activity
// @start-to-close-timeout 5m
func (a *Activities) FetchInstallConfigAtCommit(ctx context.Context, in *FetchInstallConfigAtCommitInput) (*FetchInstallConfigAtCommitOutput, error) {
	src, err := a.installsGitSource(ctx, in.VCSType, in.VCSConfigID, in.CommitSHA)
	if err != nil {
		return nil, err
	}

	inst, err := fetchInstallAtGitSource(ctx, a.v, src, in.InstallsDir, in.InstallName)
	if err != nil {
		return nil, err
	}
	if inst == nil {
		return &FetchInstallConfigAtCommitOutput{}, nil
	}

	out := &FetchInstallConfigAtCommitOutput{
		Found:    true,
		Install:  inst,
		FilePath: filepath.Clean(filepath.Join(in.InstallsDir, in.InstallName+".toml")),
	}
	if inst.AppBranch != "" {
		branch, err := installs.ResolveAppBranch(ctx, a.db, in.AppID, inst.AppBranch)
		if err != nil {
			return nil, fmt.Errorf("%s.toml: unable to resolve app_branch %q: %w", in.InstallName, inst.AppBranch, err)
		}
		out.BranchID = branch.ID
	}
	return out, nil
}

func (a *Activities) installsGitSource(ctx context.Context, vcsType, vcsConfigID, commitSHA string) (*workspace.GitSource, error) {
	switch vcsType {
	case syncPlanVCSConnected:
		var cfg app.ConnectedGithubVCSConfig
		if err := a.db.WithContext(ctx).Preload("VCSConnection").First(&cfg, "id = ?", vcsConfigID).Error; err != nil {
			return nil, fmt.Errorf("unable to load connected vcs config: %w", err)
		}
		src, err := a.vcsHelpers.GetGitSourceAtCommit(ctx, &cfg, commitSHA)
		if err != nil {
			return nil, fmt.Errorf("unable to get git source: %w", err)
		}
		gs := workspace.GitSourceFromPlanTypes(src)
		gs.Path = "" // installs dir is resolved from the repo root
		return gs, nil
	case syncPlanVCSPublic:
		var cfg app.PublicGitVCSConfig
		if err := a.db.WithContext(ctx).First(&cfg, "id = ?", vcsConfigID).Error; err != nil {
			return nil, fmt.Errorf("unable to load public vcs config: %w", err)
		}
		src, err := a.vcsHelpers.GetPublicGitSourceAtCommit(ctx, &cfg, commitSHA)
		if err != nil {
			return nil, fmt.Errorf("unable to get git source: %w", err)
		}
		gs := workspace.GitSourceFromPlanTypes(src)
		gs.Path = ""
		return gs, nil
	}
	return nil, fmt.Errorf("unsupported vcs type %q", vcsType)
}

// fetchInstallAtGitSource clones src into a temporary workspace and parses one install file. Returns nil when absent.
func fetchInstallAtGitSource(ctx context.Context, v *validator.Validate, src *workspace.GitSource, installsDir, installName string) (*config.Install, error) {
	ws, err := workspace.New(v,
		workspace.WithGitSource(src),
		workspace.WithID("install-config-fetch-"+uuid.NewString()),
		workspace.WithCleanup(true),
		workspace.WithLogger(zap.L()),
	)
	if err != nil {
		return nil, fmt.Errorf("unable to create workspace: %w", err)
	}
	defer func() {
		root := ws.Root()
		_ = ws.Close()
		_ = os.RemoveAll(root)
	}()

	if err := ws.Init(ctx); err != nil {
		return nil, fmt.Errorf("unable to init workspace: %w", err)
	}
	return parseInstallFromDir(ctx, ws.SourceDir(), installsDir, installName)
}

func parseInstallFromDir(ctx context.Context, sourceDir, installsDir, installName string) (*config.Install, error) {
	resp, err := (&Activities{}).parseInstallConfigs(ctx, sourceDir, &ParseInstallConfigsInput{
		SourceDir:         sourceDir,
		InstallsDirectory: installsDir,
		InstallName:       installName,
	})
	if err != nil {
		return nil, err
	}
	if len(resp.Installs) == 0 {
		return nil, nil
	}
	return resp.Installs[0].Config, nil
}
