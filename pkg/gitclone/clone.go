// Package gitclone checks out a single git ref into an empty filesystem.
package gitclone

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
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
	defaultGitDirPerm    = 0o700
)

var (
	ErrNotEmpty     = errors.New("clone requires an empty workspace")
	commitHashRegex = regexp.MustCompile(`\b[0-9a-f]{5,40}\b`)
)

type CloneErr struct {
	Url string
	Ref string
	Err error
}

func (c CloneErr) Error() string {
	return fmt.Sprintf("unable to clone repo %s with ref %s - %s", c.Url, c.Ref, c.Err)
}

func (c CloneErr) Unwrap() error {
	return c.Err
}

type Options struct {
	URL    string
	Ref    string
	Logger *zap.Logger
	// GitDirPerm defaults to 0o700.
	GitDirPerm os.FileMode
}

// Repo is an open clone. Close releases its storage handles.
type Repo struct {
	*git.Repository
	fs       afero.Fs
	worktree *rootfs.Billy
	storage  *filesystem.Storage
	perm     os.FileMode
}

func (r *Repo) Close() error {
	var errs []error
	if r.storage != nil {
		errs = append(errs, r.storage.Close())
		r.storage = nil
	}
	if r.worktree != nil {
		errs = append(errs, r.worktree.Close())
		r.worktree = nil
	}
	r.Repository = nil
	return errors.Join(errs...)
}

// CommitFetchRefused reports whether a server rejected fetching a commit by SHA.
func CommitFetchRefused(err error) bool {
	return errors.Is(err, git.ErrExactSHA1NotSupported) || strings.Contains(err.Error(), "not our ref")
}

// Clone fetches a full commit SHA alone at depth 1, falling back to a full
// clone only when the server refuses fetch by SHA. Branch, tag and short-hash
// refs use a full clone.
func Clone(ctx context.Context, fs afero.Fs, opts Options) (_ *Repo, retErr error) {
	l := opts.Logger
	if l == nil {
		l = zap.NewNop()
	}
	entries, err := afero.ReadDir(fs, ".")
	if err != nil {
		return nil, err
	}
	if len(entries) != 0 {
		return nil, ErrNotEmpty
	}
	cloneURL, auth, err := github.CloneURLAuth(opts.URL)
	if err != nil {
		return nil, err
	}
	perm := opts.GitDirPerm
	if perm == 0 {
		perm = defaultGitDirPerm
	}
	r := &Repo{fs: fs, worktree: rootfs.NewBilly(fs), perm: perm}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, r.Close())
		}
	}()
	if err := r.openStorage(); err != nil {
		return nil, err
	}
	progress := zapwriter.New(l, zapcore.DebugLevel, "")
	l.Info("cloning repository", zap.String("url", cloneURL), zap.String("ref", opts.Ref))

	if sourceidentity.IsCommit(opts.Ref) {
		err := r.fetchCommit(ctx, cloneURL, opts.Ref, auth, progress, l)
		if err == nil {
			return r, nil
		}
		if !CommitFetchRefused(err) {
			return nil, CloneErr{Url: cloneURL, Ref: opts.Ref, Err: err}
		}
		l.Warn("server refused shallow fetch of commit, falling back to full clone",
			zap.String("url", cloneURL),
			zap.String("ref", opts.Ref),
			zap.Error(err),
		)
		if err := r.reset(); err != nil {
			return nil, err
		}
	}

	if err := r.fullClone(ctx, cloneURL, opts.Ref, auth, progress, l); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Repo) openStorage() error {
	if err := r.worktree.MkdirAll(".git", r.perm); err != nil {
		return err
	}
	dotgit, err := r.worktree.Chroot(".git")
	if err != nil {
		return err
	}
	r.storage = filesystem.NewStorageWithOptions(dotgit, cache.NewObjectLRU(objectCacheSize), filesystem.Options{
		LargeObjectThreshold: largeObjectThreshold,
	})
	return nil
}

func (r *Repo) reset() error {
	r.Repository = nil
	if err := r.storage.Close(); err != nil {
		return err
	}
	r.storage = nil
	entries, err := afero.ReadDir(r.fs, ".")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := r.fs.RemoveAll(e.Name()); err != nil {
			return err
		}
	}
	return r.openStorage()
}

func (r *Repo) fetchCommit(ctx context.Context, cloneURL, ref string, auth transport.AuthMethod, progress io.Writer, l *zap.Logger) error {
	repo, err := git.Init(r.storage, r.worktree)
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
		RefSpecs: []config.RefSpec{config.RefSpec("+" + ref + ":" + capturedRef)},
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return err
	}
	l.Info("fetching working tree", zap.String("url", cloneURL), zap.String("ref", ref))
	if err := sourceidentity.Checkout(ctx, repo, ref, auth); err != nil {
		return err
	}
	r.Repository = repo
	return nil
}

func (r *Repo) fullClone(ctx context.Context, cloneURL, ref string, auth transport.AuthMethod, progress io.Writer, l *zap.Logger) error {
	cloneErr := func(err error) error { return CloneErr{Url: cloneURL, Ref: ref, Err: err} }

	repo, err := git.CloneContext(ctx, r.storage, r.worktree, &git.CloneOptions{
		URL:        cloneURL,
		Auth:       auth,
		Progress:   progress,
		NoCheckout: true,
	})
	if err != nil {
		return cloneErr(err)
	}
	r.Repository = repo
	l.Info("fetching working tree", zap.String("url", cloneURL), zap.String("ref", ref))

	if sourceidentity.IsCommit(ref) {
		if err := sourceidentity.Checkout(ctx, repo, ref, auth); err != nil {
			return cloneErr(err)
		}
		return nil
	}

	wtree, err := repo.Worktree()
	if err != nil {
		return cloneErr(err)
	}

	if commitHashRegex.MatchString(ref) {
		hash := plumbing.NewHash(ref)
		err = wtree.Checkout(&git.CheckoutOptions{Hash: hash, Force: true})
		if err == nil {
			return nil
		}
		l.Info("failed to check out as commit", zap.String("ref", ref), zap.Error(err))
	}

	refSpec := config.RefSpec(fmt.Sprintf("refs/heads/%s:refs/heads/%s", ref, ref))
	err = repo.FetchContext(ctx, &git.FetchOptions{
		Auth:     auth,
		RefSpecs: []config.RefSpec{refSpec},
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		l.Info("failed to fetch branch", zap.String("ref", ref), zap.Error(err))
	}

	err = wtree.Checkout(&git.CheckoutOptions{Branch: plumbing.NewBranchReferenceName(ref), Force: true})
	if err == nil {
		return nil
	}
	l.Info("failed to check out as branch", zap.String("ref", ref), zap.Error(err))

	err = wtree.Checkout(&git.CheckoutOptions{Branch: plumbing.NewTagReferenceName(ref), Force: true})
	if err == nil {
		return nil
	}
	l.Error("failed to check out ref as commit, branch or tag", zap.String("ref", ref), zap.Error(err))
	return cloneErr(err)
}
