package config

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestExtractAssets(t *testing.T) {
	orig := EmbeddedAssets
	t.Cleanup(func() { EmbeddedAssets = orig })

	EmbeddedAssets = fstest.MapFS{
		"compose.yaml":             &fstest.MapFile{Data: []byte("name: nuon-local\n")},
		"terraform/main.tf":        &fstest.MapFile{Data: []byte("# tf\n")},
		"log-collector/collect.sh": &fstest.MapFile{Data: []byte("#!/bin/sh\n")},
	}

	dest := t.TempDir()
	if err := ExtractAssets(dest, false); err != nil {
		t.Fatalf("ExtractAssets: %v", err)
	}

	for _, rel := range []string{"compose.yaml", "terraform/main.tf", "log-collector/collect.sh"} {
		if _, err := os.Stat(filepath.Join(dest, rel)); err != nil {
			t.Fatalf("expected %s to exist: %v", rel, err)
		}
	}

	// Existing files are preserved when force is false.
	composePath := filepath.Join(dest, "compose.yaml")
	if err := os.WriteFile(composePath, []byte("custom\n"), 0o644); err != nil {
		t.Fatalf("write custom compose.yaml: %v", err)
	}
	if err := ExtractAssets(dest, false); err != nil {
		t.Fatalf("ExtractAssets (no force): %v", err)
	}
	got, _ := os.ReadFile(composePath)
	if string(got) != "custom\n" {
		t.Fatalf("compose.yaml was overwritten without force: got %q", got)
	}

	// force=true overwrites existing files.
	if err := ExtractAssets(dest, true); err != nil {
		t.Fatalf("ExtractAssets (force): %v", err)
	}
	got, _ = os.ReadFile(composePath)
	if string(got) != "name: nuon-local\n" {
		t.Fatalf("compose.yaml was not overwritten with force: got %q", got)
	}
}
