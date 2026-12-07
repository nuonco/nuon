package workspace

import (
	"context"
	"errors"

	"github.com/nuonco/nuon/pkg/gitclone"
	pkgctx "github.com/nuonco/nuon/pkg/runner/ctx"
	"github.com/nuonco/nuon/pkg/runner/op"
)

// NOTE(jm): this is only for backward compatibility with the existing Waypoint plan functionality.
func (w *workspace) isGit() bool {
	if w.Src == nil {
		return false
	}
	return w.Src.URL != emptyGithubRepoURL
}

func (w *workspace) clone(ctx context.Context) (retErr error) {
	ctx, end := op.Tool(ctx, "git", "clone")
	defer func() { end(retErr) }()

	l := w.L
	if opL, err := pkgctx.Logger(ctx); err == nil && opL != nil {
		l = opL
	}

	defer func() {
		if retErr != nil && !errors.Is(retErr, gitclone.ErrNotEmpty) {
			retErr = errors.Join(retErr, w.cleanupDir())
		}
	}()
	repo, err := gitclone.Clone(ctx, w.fs, gitclone.Options{URL: w.Src.URL, Ref: w.Src.Ref, Logger: l})
	if err != nil {
		return err
	}
	return repo.Close()
}
