package workspace

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/sideband"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/spf13/afero"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	github "github.com/nuonco/nuon/pkg/github/repo"
	"github.com/nuonco/nuon/pkg/rootfs"
	"github.com/nuonco/nuon/pkg/sourceidentity"
	"github.com/nuonco/nuon/pkg/zapwriter"
)

const (
	capturedRef          = "refs/nuon/captured"
	objectCacheSize      = 16 * cache.MiByte
	largeObjectThreshold = 8 << 20
)

var commitHashRegex = regexp.MustCompile(`\b[0-9a-f]{5,40}\b`)

// IsCommitHash checks if a string matches the pattern of a git commit hash
// (5-40 hexadecimal characters).
func IsCommitHash(s string) bool {
	return commitHashRegex.MatchString(s)
}

func (w *Workspace) clone(ctx context.Context) (retErr error) {
	pWriter := zapwriter.New(w.l, zapcore.DebugLevel, "")

	entries, err := afero.ReadDir(w.fs, ".")
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("clone requires an empty workspace")
	}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, w.Cleanup(context.WithoutCancel(ctx)))
		}
	}()
	cloneURL, auth, err := github.CloneURLAuth(w.src.URL)
	if err != nil {
		return err
	}
	w.l.Info("cloning repository", zap.String("url", cloneURL))
	w.gitFS = rootfs.NewBilly(w.fs)
	if err := w.gitFS.MkdirAll(".git", 0o700); err != nil {
		return err
	}
	dotgit, err := w.gitFS.Chroot(".git")
	if err != nil {
		return err
	}
	storage := newStorage(dotgit)

	if sourceidentity.IsCommit(w.src.Ref) {
		err := w.fetchCommit(ctx, storage, cloneURL, auth, pWriter)
		if err == nil {
			return nil
		}
		if !CommitFetchRefused(err) {
			return CloneErr{Url: cloneURL, Ref: w.src.Ref, Err: err}
		}
		w.l.Warn("server refused shallow fetch of commit, falling back to full clone",
			zap.String("url", cloneURL),
			zap.String("ref", w.src.Ref),
			zap.Error(err),
		)
		w.repo = nil
		if err := errors.Join(storage.Close(), w.resetCheckout()); err != nil {
			return err
		}
		if dotgit, err = w.gitFS.Chroot(".git"); err != nil {
			return err
		}
		storage = newStorage(dotgit)
	}

	repo, err := git.CloneContext(ctx, storage, w.gitFS, &git.CloneOptions{
		URL:        cloneURL,
		Auth:       auth,
		Progress:   pWriter,
		NoCheckout: true,
	})
	if err != nil {
		return CloneErr{
			Url: cloneURL,
			Ref: w.src.Ref,
			Err: err,
		}
	}
	w.repo = repo

	w.l.Info("fetching working tree",
		zap.String("url", cloneURL),
		zap.String("ref", w.src.Ref),
	)
	wtree, err := repo.Worktree()
	if err != nil {
		return CloneErr{
			Url: cloneURL,
			Ref: w.src.Ref,
			Err: err,
		}
	}

	coOpts := &git.CheckoutOptions{}
	if sourceidentity.IsCommit(w.src.Ref) {
		if err := sourceidentity.Checkout(ctx, repo, w.src.Ref, auth); err != nil {
			return CloneErr{
				Url: cloneURL,
				Ref: w.src.Ref,
				Err: err,
			}
		}
		return nil
	}

	// first, if it looks like a commit hash, attempt to check out as a reference
	if IsCommitHash(w.src.Ref) {
		hash := plumbing.NewHash(w.src.Ref)
		w.l.Info("checking out as reference",
			zap.String("url", cloneURL),
			zap.String("ref", w.src.Ref),
			zap.String("hash", hash.String()),
		)
		coOpts = &git.CheckoutOptions{
			Hash:  hash,
			Force: true,
		}
		err = wtree.Checkout(coOpts)
		if err == nil {
			return nil
		}
		w.l.Error("failed to check out as reference",
			zap.String("url", cloneURL),
			zap.String("ref", w.src.Ref),
			zap.String("hash", hash.String()),
			zap.String("error", err.Error()),
		)
	}

	// fetch remote origin
	w.l.Debug("fetching remote origin",
		zap.String("url", cloneURL),
		zap.String("ref", w.src.Ref),
	)
	remote, err := repo.Remote("origin")
	if err != nil {
		return CloneErr{
			Url: cloneURL,
			Ref: w.src.Ref,
			Err: err,
		}
	}
	refSpecStr := fmt.Sprintf("refs/heads/%s:refs/heads/%s", w.src.Ref, w.src.Ref)
	w.l.Info("fetching remote origin",
		zap.String("url", cloneURL),
		zap.String("ref", w.src.Ref),
		zap.String("ref_spec_str", refSpecStr),
	)
	err = remote.Fetch(&git.FetchOptions{
		Auth:     auth,
		RefSpecs: []config.RefSpec{config.RefSpec(refSpecStr)},
	})
	if err != nil {
		if !errors.Is(err, git.NoErrAlreadyUpToDate) {
			w.l.Info("failed to fetch remote origin",
				zap.String("url", cloneURL),
				zap.String("ref", w.src.Ref),
				zap.String("ref_spec_str", refSpecStr),
				zap.String("error", err.Error()),
			)
		}
	}

	// second, attempt to check out as a branch
	branchRefName := plumbing.NewBranchReferenceName(w.src.Ref)
	branch := plumbing.ReferenceName(branchRefName)
	w.l.Info("checking out branch",
		zap.String("url", cloneURL),
		zap.String("ref", w.src.Ref),
		zap.String("branch_ref_name", branchRefName.String()),
		zap.String("branch", branch.String()),
	)
	coOpts = &git.CheckoutOptions{
		Branch: branch,
		Force:  true,
	}
	err = wtree.Checkout(coOpts)
	if err == nil {
		return nil
	}
	w.l.Error("failed to check out as branch",
		zap.String("url", cloneURL),
		zap.String("ref", w.src.Ref),
		zap.String("branch_ref_name", branchRefName.String()),
		zap.String("branch", branch.String()),
		zap.String("error", err.Error()),
	)

	// third, attempt to check out as a tag
	tagRefName := plumbing.NewTagReferenceName(w.src.Ref)
	w.l.Info("checking out as a tag",
		zap.String("url", cloneURL),
		zap.String("ref", w.src.Ref),
		zap.String("tag_ref_name", tagRefName.String()),
	)
	coOpts = &git.CheckoutOptions{
		Branch: tagRefName,
		Force:  true,
	}
	err = wtree.Checkout(coOpts)
	if err == nil {
		return nil
	}
	w.l.Error("failed to check out as a tag",
		zap.String("url", cloneURL),
		zap.String("ref", w.src.Ref),
		zap.String("tag_ref_name", tagRefName.String()),
		zap.String("error", err.Error()),
	)

	return CloneErr{
		Url: cloneURL,
		Ref: w.src.Ref,
		Err: err,
	}
}

func newStorage(dotgit billy.Filesystem) *filesystem.Storage {
	return filesystem.NewStorageWithOptions(dotgit, cache.NewObjectLRU(objectCacheSize), filesystem.Options{
		LargeObjectThreshold: largeObjectThreshold,
	})
}

// fetchCommit fetches only the pinned commit, at depth 1.
func (w *Workspace) fetchCommit(ctx context.Context, storage *filesystem.Storage, cloneURL string, auth transport.AuthMethod, progress sideband.Progress) error {
	repo, err := git.Init(storage, w.gitFS)
	if err != nil {
		return err
	}
	if _, err := repo.CreateRemote(&config.RemoteConfig{Name: git.DefaultRemoteName, URLs: []string{cloneURL}}); err != nil {
		return err
	}
	err = repo.FetchContext(ctx, &git.FetchOptions{
		Auth:     auth,
		Progress: progress,
		Depth:    1,
		Tags:     git.NoTags,
		RefSpecs: []config.RefSpec{config.RefSpec("+" + w.src.Ref + ":" + capturedRef)},
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return err
	}
	if err := sourceidentity.Checkout(ctx, repo, w.src.Ref, auth); err != nil {
		return err
	}
	w.repo = repo
	return nil
}

func CommitFetchRefused(err error) bool {
	return errors.Is(err, git.ErrExactSHA1NotSupported) || strings.Contains(err.Error(), "not our ref")
}

func (w *Workspace) resetCheckout() error {
	entries, err := afero.ReadDir(w.fs, ".")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := w.fs.RemoveAll(e.Name()); err != nil {
			return err
		}
	}
	return w.gitFS.MkdirAll(".git", 0o700)
}
