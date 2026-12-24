package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	posthog "github.com/posthog/posthog-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/pkg/agentclient"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/api"
)

func TestAttributionProperties(t *testing.T) {
	t.Parallel()

	t.Run("maps_mcp_client_version_header", func(t *testing.T) {
		t.Parallel()
		req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{
			agentclient.MCPClientVersionHeader: []string{"2.1.0"},
		}}}
		props, err := attributionProperties(context.Background(), req, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, "2.1.0", props["mcp_client_version"])
	})

	t.Run("maps_mcp_client_name_header", func(t *testing.T) {
		t.Parallel()
		req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{
			agentclient.MCPClientNameHeader: []string{"claude-code"},
		}}}
		props, err := attributionProperties(context.Background(), req, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, "claude-code", props["mcp_client_name"])
	})

	t.Run("ignores_invalid_mcp_client_headers", func(t *testing.T) {
		t.Parallel()
		req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{
			agentclient.MCPClientNameHeader:    []string{"   "},
			agentclient.MCPClientVersionHeader: []string{"2.1.0\r\nX-Injected: yes"},
		}}}
		props, err := attributionProperties(context.Background(), req, nil, nil)
		require.NoError(t, err)
		_, hasName := props["mcp_client_name"]
		_, hasVersion := props["mcp_client_version"]
		assert.False(t, hasName)
		assert.False(t, hasVersion)
	})
}

// captureClient records every message enqueued by the PostHog MCP middleware.
type captureClient struct {
	posthog.Client

	mu       sync.Mutex
	captures []posthog.Capture
}

func (c *captureClient) Enqueue(msg posthog.Message) error {
	c.record(msg)
	return nil
}

func (c *captureClient) EnqueueWithContext(_ context.Context, msg posthog.Message) error {
	c.record(msg)
	return nil
}

func (c *captureClient) Close() error { return nil }

func (c *captureClient) Flush() error { return nil }

func (c *captureClient) FlushWithContext(context.Context) error { return nil }

func (c *captureClient) record(msg posthog.Message) {
	capture, ok := msg.(posthog.Capture)
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.captures = append(c.captures, capture)
}

func (c *captureClient) toolCalls() []posthog.Capture {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []posthog.Capture
	for _, capture := range c.captures {
		if capture.Event == "$mcp_tool_call" {
			out = append(out, capture)
		}
	}
	return out
}

// TestStatelessRoundTripModernProtocolCarriesClientVersion guards that the
// PostHog middleware reports the MCP client version on tool calls over the
// modern stateless protocol.
func TestStatelessRoundTripModernProtocolCarriesClientVersion(t *testing.T) {
	fake := &captureClient{}
	s := &Server{
		posthog:            fake,
		l:                  zap.NewNop(),
		mcpServices:        []api.MCPService{stubMCPService{}},
		schemaCache:        mcp.NewSchemaCache(),
		implementationName: "nuon-ctl",
	}
	s.posthogMiddleware = s.newPostHogMiddleware()
	require.NotNil(t, s.posthogMiddleware)

	handler := s.newMCPHandler()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(withMCPAuth(r.Context(), "org_a", "acc_test")))
	}))
	t.Cleanup(ts.Close)

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	require.NoError(t, err)
	defer session.Close()

	_, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "echo_org"})
	require.NoError(t, err)

	calls := fake.toolCalls()
	require.NotEmpty(t, calls, "expected a $mcp_tool_call capture")
	assert.Equal(t, "0.0.1", calls[len(calls)-1].Properties["$mcp_client_version"])
}
