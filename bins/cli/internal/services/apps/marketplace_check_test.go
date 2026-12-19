package apps

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/bins/cli/internal/agentmode"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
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

func TestMarketplaceCheckReadsStdinOnce(t *testing.T) {
	opts := marketplacecheck.Options{InstallID: "inlexample", TagDomain: "nuon.co"}
	s := &Service{}
	require.ErrorContains(t, s.MarketplaceCheck([]string{"-"}, []string{"-"}, opts, strings.NewReader("{}"), true), "stdin")
	require.ErrorContains(t, s.MarketplaceCheck([]string{"-", "-"}, nil, opts, strings.NewReader("{}"), true), "stdin")
}

func TestMarketplaceCheckAgentEnvelopeReportsFailure(t *testing.T) {
	agentmode.SetEnabled(true)
	t.Cleanup(func() {
		agentmode.SetEnabled(false)
		ui.ResetMachineErrorEmitted()
	})
	stdout := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w
	t.Cleanup(func() { os.Stdout = stdout })

	manifest := "apiVersion: v1\nkind: Service\nmetadata: {name: web}\nspec: {type: LoadBalancer}\n"
	checkErr := (&Service{}).MarketplaceCheck(nil, []string{"-"}, marketplacecheck.Options{InstallID: "inlexample", TagDomain: "nuon.co"}, strings.NewReader(manifest), true)
	require.NoError(t, w.Close())
	os.Stdout = stdout
	require.Error(t, checkErr)

	out, err := io.ReadAll(r)
	require.NoError(t, err)
	var envelope struct {
		OK    bool                    `json:"ok"`
		Data  marketplacecheck.Report `json:"data"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(out, &envelope), "stdout must be a single envelope")
	require.False(t, envelope.OK)
	require.Equal(t, "checks_failed", envelope.Error.Code)
	require.Len(t, envelope.Data.Findings, 1)
}
