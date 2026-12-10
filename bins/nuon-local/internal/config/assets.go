package config

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// EmbeddedAssets is populated by package main with the compose stack and
// Terraform files embedded in the binary so nuon-local can run standalone.
var EmbeddedAssets fs.FS

// ExtractAssets writes the embedded compose.yaml, supporting service configs,
// and Terraform files into destDir. Existing files are preserved unless force
// is true.
func ExtractAssets(destDir string, force bool) error {
	if EmbeddedAssets == nil {
		return nil
	}

	return fs.WalkDir(EmbeddedAssets, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}

		target := filepath.Join(destDir, filepath.FromSlash(path))
		if !force {
			if _, statErr := os.Stat(target); statErr == nil {
				return nil
			}
		}

		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("create directory for %s: %w", path, err)
		}

		data, err := fs.ReadFile(EmbeddedAssets, path)
		if err != nil {
			return fmt.Errorf("read embedded %s: %w", path, err)
		}

		perm := os.FileMode(0o644)
		if strings.HasSuffix(path, ".sh") {
			perm = 0o755
		}
		if err := os.WriteFile(target, data, perm); err != nil {
			return fmt.Errorf("write %s: %w", target, err)
		}
		return nil
	})
}
