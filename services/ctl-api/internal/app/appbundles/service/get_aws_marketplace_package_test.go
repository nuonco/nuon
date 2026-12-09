package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNestedTemplateKey(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   string
	}{
		{"vpc", "https://example.com/aws/v0.4.0/vpc.yaml", "vpc.yaml"},
		{"runner", "https://example.com/aws/runner.json", "runner.json"},
		{"custom-db", "https://example.com/stacks/db.template", "custom-db.template"},
		{"runner", "https://example.com/aws/runner", "runner.yaml"},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, nestedTemplateKey(tc.name, tc.source))
	}
}
