package git

import (
	"context"
	"errors"
	"os"

	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/gitclone"
	plantypes "github.com/nuonco/nuon/pkg/plans/types"
	"github.com/nuonco/nuon/pkg/rootfs"
	pkgctx "github.com/nuonco/nuon/pkg/runner/ctx"
	"github.com/nuonco/nuon/pkg/runner/op"
)

func Clone(ctx context.Context, rootDir string, src *plantypes.GitSource, l *zap.Logger) (retErr error) {
	ctx, end := op.Tool(ctx, "git", "clone")
	defer func() { end(retErr) }()
	if opL, err := pkgctx.Logger(ctx); err == nil && opL != nil {
		l = opL
	}

	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		return err
	}
	fs, err := rootfs.Open(rootDir)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, fs.Close()) }()

	repo, err := gitclone.Clone(ctx, fs, gitclone.Options{URL: src.URL, Ref: src.Ref, Logger: l, GitDirPerm: 0o755})
	if err != nil {
		return err
	}
	return repo.Close()
}
