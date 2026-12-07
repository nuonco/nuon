package workspace

import (
	"fmt"

	"github.com/nuonco/nuon/pkg/gitclone"
)

type CloneErr = gitclone.CloneErr

type PathExistsErr struct {
	Path string
}

func (p PathExistsErr) Error() string {
	return fmt.Sprintf("path %s does not exist", p.Path)
}
