package blobstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
)

type filesystemService struct {
	root *os.Root
}

func newFilesystemService(dir string) (Service, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("unable to create blob folder: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("unable to open blob folder: %w", err)
	}
	return &filesystemService{root: root}, nil
}

func (s *filesystemService) Upload(ctx context.Context, key string, data []byte) error {
	_, err := s.UploadStream(ctx, key, bytes.NewReader(data))
	return err
}

func (s *filesystemService) UploadStream(_ context.Context, key string, reader io.Reader) (_ string, retErr error) {
	if err := s.root.MkdirAll(path.Dir(key), 0o700); err != nil {
		return "", fmt.Errorf("unable to create folder for blob: %w", err)
	}
	tmp := fmt.Sprintf("%s.%s.tmp", key, rand.Text())
	f, err := s.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", fmt.Errorf("unable to create blob: %w", err)
	}
	defer func() {
		if retErr != nil {
			retErr = errors.Join(retErr, s.root.Remove(tmp))
		}
	}()

	hash := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(f, hash), reader)
	if err := errors.Join(copyErr, f.Close()); err != nil {
		return "", fmt.Errorf("unable to write blob: %w", err)
	}
	if err := s.root.Rename(tmp, key); err != nil {
		return "", fmt.Errorf("unable to save blob: %w", err)
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}

func (s *filesystemService) Download(_ context.Context, key string) ([]byte, error) {
	data, err := s.root.ReadFile(key)
	if err != nil {
		return nil, fmt.Errorf("unable to read blob: %w", err)
	}
	return data, nil
}

func (s *filesystemService) DownloadStream(_ context.Context, key string) (io.ReadCloser, error) {
	f, err := s.root.Open(key)
	if err != nil {
		return nil, fmt.Errorf("unable to open blob: %w", err)
	}
	return f, nil
}

func (s *filesystemService) GetMetadata(_ context.Context, key string) (int64, string, error) {
	info, err := s.root.Stat(key)
	if err != nil {
		return 0, "", fmt.Errorf("unable to get blob metadata: %w", err)
	}
	return info.Size(), "application/octet-stream", nil
}
