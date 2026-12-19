package apps

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/marketplacecheck"
)

func TestMarketplaceCheckFailsOnlyOnErrors(t *testing.T) {
	opts := marketplacecheck.Options{InstallID: "inlexample", TagDomain: "nuon.co"}
	plan := func(after, unknown string) string {
		return `{"format_version":"1.2","planned_values":{},"resource_changes":[{"address":"aws_sqs_queue.q","mode":"managed","type":"aws_sqs_queue","name":"q","change":{"actions":["create"],"after":` + after + `,"after_unknown":` + unknown + `}}]}`
	}
	s := &Service{}
	require.Error(t, s.MarketplaceCheck(nil, nil, opts, nil, true))
	require.Error(t, s.MarketplaceCheck([]string{"-"}, nil, opts, strings.NewReader(plan(`{"tags_all":{}}`, `{}`)), true))
	require.NoError(t, s.MarketplaceCheck([]string{"-"}, nil, opts, strings.NewReader(plan(`{}`, `{"tags":true,"tags_all":true}`)), true))

	file := filepath.Join(t.TempDir(), "m.yaml")
	require.NoError(t, os.WriteFile(file, []byte("apiVersion: v1\nkind: Service\nmetadata: {name: web}\nspec: {type: LoadBalancer}\n"), 0o600))
	require.Error(t, s.MarketplaceCheck(nil, []string{file}, opts, nil, true))
}
