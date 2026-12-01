package activities

import (
	"context"
	"errors"
)

// ErrUploadAzureStackParametersFileNotImplemented is returned until the ARM
// deployment parameters file upload is implemented in Phase 3.
var ErrUploadAzureStackParametersFileNotImplemented = errors.New("UploadAzureStackParametersFile not implemented")

type UploadAzureStackParametersFileRequest struct {
	BucketKey  string            `json:"bucket_key" validate:"required"`
	Parameters map[string]string `json:"parameters" validate:"required"`
}

// @temporal-gen-v2 activity
func (a *Activities) UploadAzureStackParametersFile(ctx context.Context, req *UploadAzureStackParametersFileRequest) (string, error) {
	return "", ErrUploadAzureStackParametersFileNotImplemented
}
