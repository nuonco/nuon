package blobstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func newTestFilesystem(t *testing.T) (Service, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := newFilesystemService(dir)
	require.NoError(t, err)
	return s, dir
}

func listFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	require.NoError(t, filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			files = append(files, rel)
		}
		return err
	}))
	return files
}

func digestHex(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

type failingReader struct{ sent bool }

func (r *failingReader) Read(p []byte) (int, error) {
	if !r.sent {
		r.sent = true
		return copy(p, "partial"), nil
	}
	return 0, errors.New("connection reset")
}

func TestFilesystemRoundTrip(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestFilesystem(t)

	tests := map[string]struct {
		key  string
		data []byte
	}{
		"top level":  {key: "blob", data: []byte("hello")},
		"nested":     {key: "org/app/blob.json", data: []byte(`{"a":1}`)},
		"inner dots": {key: "org/../org/inner", data: []byte("dots")},
		"empty":      {key: "org/empty", data: []byte{}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			sum, err := s.UploadStream(ctx, tc.key, bytes.NewReader(tc.data))
			require.NoError(t, err)
			require.Equal(t, digestHex(tc.data), sum)

			got, err := s.Download(ctx, tc.key)
			require.NoError(t, err)
			require.Equal(t, tc.data, got)

			rc, err := s.DownloadStream(ctx, tc.key)
			require.NoError(t, err)
			streamed, err := io.ReadAll(rc)
			require.NoError(t, err)
			require.NoError(t, rc.Close())
			require.Equal(t, tc.data, streamed)

			size, contentType, err := s.GetMetadata(ctx, tc.key)
			require.NoError(t, err)
			require.Equal(t, int64(len(tc.data)), size)
			require.Equal(t, "application/octet-stream", contentType)
		})
	}
}

func TestFilesystemRefusesKeysOutsideTheFolder(t *testing.T) {
	ctx := context.Background()
	parent := t.TempDir()
	dir := filepath.Join(parent, "blobs")
	s, err := newFilesystemService(dir)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(parent, "secret"), []byte("secret"), 0o600))

	tests := map[string]struct {
		key string
	}{
		"parent":          {key: "../secret"},
		"nested parent":   {key: "org/../../secret"},
		"absolute":        {key: filepath.Join(parent, "secret")},
		"new parent file": {key: "../written"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			require.Error(t, s.Upload(ctx, tc.key, []byte("x")))
			_, err := s.Download(ctx, tc.key)
			require.Error(t, err)
			_, err = s.DownloadStream(ctx, tc.key)
			require.Error(t, err)
			_, _, err = s.GetMetadata(ctx, tc.key)
			require.Error(t, err)
		})
	}

	data, err := os.ReadFile(filepath.Join(parent, "secret"))
	require.NoError(t, err)
	require.Equal(t, "secret", string(data))
	require.NoFileExists(t, filepath.Join(parent, "written"))
}

func TestFilesystemFailedUploadLeavesNothingBehind(t *testing.T) {
	ctx := context.Background()

	tests := map[string]struct {
		existing []byte
	}{
		"new key":      {},
		"existing key": {existing: []byte("old")},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			s, dir := newTestFilesystem(t)
			if tc.existing != nil {
				require.NoError(t, s.Upload(ctx, "org/blob", tc.existing))
			}

			_, err := s.UploadStream(ctx, "org/blob", &failingReader{})
			require.Error(t, err)

			if tc.existing == nil {
				require.Empty(t, listFiles(t, dir))
				return
			}
			require.Equal(t, []string{filepath.Join("org", "blob")}, listFiles(t, dir))
			got, err := s.Download(ctx, "org/blob")
			require.NoError(t, err)
			require.Equal(t, tc.existing, got)
		})
	}
}
