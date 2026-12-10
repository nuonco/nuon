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
	if err := ExtractAssets(dest); err != nil {
		t.Fatalf("ExtractAssets: %v", err)
	}

	for _, rel := range []string{"compose.yaml", "terraform/main.tf", "log-collector/collect.sh"} {
		if _, err := os.Stat(filepath.Join(dest, rel)); err != nil {
			t.Fatalf("expected %s to exist: %v", rel, err)
		}
	}

	// Embedded files are regenerated on every extract, and unembedded files
	// (such as terraform state) are left alone.
	composePath := filepath.Join(dest, "compose.yaml")
	if err := os.WriteFile(composePath, []byte("stale\n"), 0o644); err != nil {
		t.Fatalf("write stale compose.yaml: %v", err)
	}
	statePath := filepath.Join(dest, "terraform", "terraform.tfstate")
	if err := os.WriteFile(statePath, []byte("{}\n"), 0o600); err != nil {
		t.Fatalf("write tfstate: %v", err)
	}
	if err := ExtractAssets(dest); err != nil {
		t.Fatalf("ExtractAssets (rerun): %v", err)
	}
	got, _ := os.ReadFile(composePath)
	if string(got) != "name: nuon-local\n" {
		t.Fatalf("compose.yaml was not regenerated: got %q", got)
	}
	if _, err := os.Stat(statePath); err != nil {
		t.Fatalf("terraform state was removed: %v", err)
	}
}
