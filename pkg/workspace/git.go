package workspace

import (
	"context"
	"errors"

	"github.com/nuonco/nuon/pkg/gitclone"
)

func (w *Workspace) clone(ctx context.Context) (retErr error) {
	defer func() {
		if retErr != nil && !errors.Is(retErr, gitclone.ErrNotEmpty) {
			retErr = errors.Join(retErr, w.Cleanup(context.WithoutCancel(ctx)))
		}
	}()
	repo, err := gitclone.Clone(ctx, w.fs, gitclone.Options{URL: w.src.URL, Ref: w.src.Ref, Logger: w.l})
	if err != nil {
		return err
	}
	w.repo = repo
	return nil
}
