// Package gitclone checks out a single git ref into an empty filesystem.
package gitclone

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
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
	ErrNotEmpty    = errors.New("clone requires an empty workspace")
	ErrRefNotFound = errors.New("ref is not a branch, tag or full commit SHA on the remote")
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
	return err != nil && (errors.Is(err, git.ErrExactSHA1NotSupported) || strings.Contains(err.Error(), "not our ref"))
}

// Clone fetches a branch, tag or full commit SHA alone at depth 1. A full SHA
// falls back to a full clone only when the server refuses fetch by SHA.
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

	repo, err := r.initRemote(cloneURL)
	if err != nil {
		return nil, err
	}

	if !sourceidentity.IsCommit(opts.Ref) {
		name, err := resolveNamedRef(ctx, repo, opts.Ref, auth)
		if err == nil && name == "" {
			err = ErrRefNotFound
		}
		if err == nil {
			err = r.fetchNamedRef(ctx, repo, cloneURL, name, auth, progress, l)
		}
		if err != nil {
			return nil, CloneErr{Url: cloneURL, Ref: opts.Ref, Err: err}
		}
		return r, nil
	}

	err = r.fetchCommit(ctx, repo, cloneURL, opts.Ref, auth, progress, l)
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

func (r *Repo) initRemote(cloneURL string) (*git.Repository, error) {
	repo, err := git.Init(r.storage, r.worktree)
	if err != nil {
		return nil, err
	}
	if _, err := repo.CreateRemote(&config.RemoteConfig{Name: git.DefaultRemoteName, URLs: []string{cloneURL}}); err != nil {
		return nil, err
	}
	return repo, nil
}

func shallowFetch(ctx context.Context, repo *git.Repository, refSpec string, auth transport.AuthMethod, progress io.Writer) error {
	err := repo.FetchContext(ctx, &git.FetchOptions{
		Auth:     auth,
		Progress: progress,
		Depth:    1,
		Tags:     git.NoTags,
		RefSpecs: []config.RefSpec{config.RefSpec(refSpec)},
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return err
	}
	return nil
}

func (r *Repo) fetchCommit(ctx context.Context, repo *git.Repository, cloneURL, ref string, auth transport.AuthMethod, progress io.Writer, l *zap.Logger) error {
	if err := shallowFetch(ctx, repo, "+"+ref+":"+capturedRef, auth, progress); err != nil {
		return err
	}
	l.Info("fetching working tree", zap.String("url", cloneURL), zap.String("ref", ref))
	if err := sourceidentity.Checkout(ctx, repo, ref, auth); err != nil {
		return err
	}
	r.Repository = repo
	return nil
}

// resolveNamedRef returns the branch or tag the remote advertises for ref, or
// "" when ref names neither.
func resolveNamedRef(ctx context.Context, repo *git.Repository, ref string, auth transport.AuthMethod) (plumbing.ReferenceName, error) {
	remote, err := repo.Remote(git.DefaultRemoteName)
	if err != nil {
		return "", err
	}
	refs, err := remote.ListContext(ctx, &git.ListOptions{Auth: auth})
	if errors.Is(err, transport.ErrEmptyRemoteRepository) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	advertised := make(map[plumbing.ReferenceName]bool, len(refs))
	for _, r := range refs {
		advertised[r.Name()] = true
	}
	for _, name := range []plumbing.ReferenceName{
		plumbing.NewBranchReferenceName(ref),
		plumbing.NewTagReferenceName(ref),
		plumbing.ReferenceName(ref),
	} {
		if (name.IsBranch() || name.IsTag()) && advertised[name] {
			return name, nil
		}
	}
	return "", nil
}

func (r *Repo) fetchNamedRef(ctx context.Context, repo *git.Repository, cloneURL string, name plumbing.ReferenceName, auth transport.AuthMethod, progress io.Writer, l *zap.Logger) error {
	if err := shallowFetch(ctx, repo, fmt.Sprintf("+%s:%s", name, name), auth, progress); err != nil {
		return err
	}
	l.Info("fetching working tree", zap.String("url", cloneURL), zap.String("ref", name.String()))
	wtree, err := repo.Worktree()
	if err != nil {
		return err
	}
	opts := &git.CheckoutOptions{Branch: name, Force: true}
	if name.IsTag() {
		hash, err := repo.ResolveRevision(plumbing.Revision(name))
		if err != nil {
			return err
		}
		opts = &git.CheckoutOptions{Hash: *hash, Force: true}
	}
	if err := wtree.Checkout(opts); err != nil {
		return err
	}
	r.Repository = repo
	return nil
}

func (r *Repo) fullClone(ctx context.Context, cloneURL, ref string, auth transport.AuthMethod, progress io.Writer, l *zap.Logger) error {
	repo, err := git.CloneContext(ctx, r.storage, r.worktree, &git.CloneOptions{
		URL:        cloneURL,
		Auth:       auth,
		Progress:   progress,
		NoCheckout: true,
	})
	if err != nil {
		return CloneErr{Url: cloneURL, Ref: ref, Err: err}
	}
	r.Repository = repo
	l.Info("fetching working tree", zap.String("url", cloneURL), zap.String("ref", ref))
	if err := sourceidentity.Checkout(ctx, repo, ref, auth); err != nil {
		return CloneErr{Url: cloneURL, Ref: ref, Err: err}
	}
	return nil
}
