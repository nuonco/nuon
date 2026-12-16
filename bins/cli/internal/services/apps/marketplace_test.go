package apps

import (
	"context"
	"io"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/bins/cli/internal/agentmode"
	"github.com/nuonco/nuon/bins/cli/internal/config"
	"github.com/nuonco/nuon/sdks/nuon-go"
	"github.com/nuonco/nuon/sdks/nuon-go/client/operations"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

type changeSetTestClient struct {
	nuon.Client
	calls int
	get   func(call int) (*models.AwsmarketplaceChangeSet, error)
}

func (c *changeSetTestClient) GetAppAWSMarketplaceChangeSet(context.Context, string, string) (*models.AwsmarketplaceChangeSet, error) {
	c.calls++
	return c.get(c.calls)
}

func machineOutput(t *testing.T) {
	t.Helper()
	agentmode.SetMachineOutput(true)
	t.Cleanup(func() { agentmode.SetMachineOutput(false) })
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w
	defer func() { os.Stdout = orig }()
	fn()
	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)
	return string(out)
}

func TestWaitMarketplaceChangeSetFailsFastOnClientError(t *testing.T) {
	for name, err := range map[string]error{
		"not found":   operations.NewGetAppAWSMarketplaceChangeSetNotFound(),
		"bad request": operations.NewGetAppAWSMarketplaceChangeSetBadRequest(),
	} {
		t.Run(name, func(t *testing.T) {
			client := &changeSetTestClient{get: func(int) (*models.AwsmarketplaceChangeSet, error) { return nil, err }}
			s := &Service{api: client, cfg: &config.Config{}}
			cs, waitErr := s.waitMarketplaceChangeSet(context.Background(), "app1", "cs1", time.Hour, true)
			require.Error(t, waitErr)
			require.Nil(t, cs)
			require.Equal(t, 1, client.calls)
		})
	}
}

func TestWaitMarketplaceChangeSetFailedReturnsChangeSet(t *testing.T) {
	machineOutput(t)
	client := &changeSetTestClient{get: func(int) (*models.AwsmarketplaceChangeSet, error) {
		return &models.AwsmarketplaceChangeSet{ID: "cs1", Status: "FAILED", FailureDescription: "acme failure"}, nil
	}}
	s := &Service{api: client, cfg: &config.Config{}}
	var (
		cs  *models.AwsmarketplaceChangeSet
		err error
	)
	stdout := captureStdout(t, func() {
		cs, err = s.waitMarketplaceChangeSet(context.Background(), "app1", "cs1", time.Hour, true)
	})
	require.ErrorContains(t, err, "acme failure")
	require.Equal(t, "FAILED", cs.Status)
	require.Empty(t, stdout)
}

func TestWaitMarketplaceChangeSetSucceedsWithoutWritingStdoutInMachineOutput(t *testing.T) {
	machineOutput(t)
	client := &changeSetTestClient{get: func(int) (*models.AwsmarketplaceChangeSet, error) {
		return &models.AwsmarketplaceChangeSet{ID: "cs1", Status: "SUCCEEDED"}, nil
	}}
	s := &Service{api: client, cfg: &config.Config{}}
	var (
		cs  *models.AwsmarketplaceChangeSet
		err error
	)
	stdout := captureStdout(t, func() {
		cs, err = s.waitMarketplaceChangeSet(context.Background(), "app1", "cs1", time.Hour, true)
	})
	require.NoError(t, err)
	require.Equal(t, "SUCCEEDED", cs.Status)
	require.Empty(t, stdout)
}

func TestWaitMarketplaceChangeSetRejectsNonPositiveTimeout(t *testing.T) {
	s := &Service{cfg: &config.Config{}}
	_, err := s.waitMarketplaceChangeSet(context.Background(), "app1", "cs1", 0, true)
	require.ErrorContains(t, err, "timeout must be positive")
}
