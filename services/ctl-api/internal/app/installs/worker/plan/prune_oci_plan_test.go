package plan

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRepositoryNamedAfterInstall(t *testing.T) {
	tests := map[string]struct {
		repository, installID string
		want                  bool
	}{
		"install repo":            {"123456789012.dkr.ecr.us-east-1.amazonaws.com/inl123", "inl123", true},
		"install repo with https": {"https://123456789012.dkr.ecr.us-east-1.amazonaws.com/inl123", "inl123", true},
		"shared repo":             {"123456789012.dkr.ecr.us-east-1.amazonaws.com/shared", "inl123", false},
		"nested path":             {"123456789012.dkr.ecr.us-east-1.amazonaws.com/team/inl123", "inl123", false},
		"no repository name":      {"123456789012.dkr.ecr.us-east-1.amazonaws.com", "inl123", false},
		"empty install id":        {"123456789012.dkr.ecr.us-east-1.amazonaws.com/", "", false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, repositoryNamedAfterInstall(tc.repository, tc.installID))
		})
	}
}
