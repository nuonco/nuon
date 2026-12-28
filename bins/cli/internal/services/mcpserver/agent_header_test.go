package mcpserver

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/agentclient"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestAuthRoundTripperSetsAgentHeader(t *testing.T) {
	var gotAgent, gotCommand, gotUserAgent string
	transport := &authRoundTripper{
		token:     "token",
		orgID:     "org",
		agent:     agentclient.Cursor,
		userAgent: agentclient.UserAgent("1.2.3", agentclient.Cursor),
		command:   "nuon agents mcp",
		base: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			gotAgent = req.Header.Get(agentclient.Header)
			gotCommand = req.Header.Get(agentclient.CommandHeader)
			gotUserAgent = req.Header.Get("User-Agent")
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Body:       io.NopCloser(strings.NewReader("")),
				Header:     make(http.Header),
			}, nil
		}),
	}

	req, err := http.NewRequest(http.MethodPost, "https://mcp.example.com/mcp", nil)
	require.NoError(t, err)
	_, err = transport.RoundTrip(req)
	require.NoError(t, err)
	require.Equal(t, agentclient.Cursor, gotAgent)
	require.Equal(t, "nuon agents mcp", gotCommand)
	require.Equal(t, "nuon-cli/1.2.3 (cursor)", gotUserAgent)
}

func TestAuthRoundTripperUsesStartupOrg(t *testing.T) {
	var gotOrg, gotBody string
	transport := &authRoundTripper{
		orgID: "org_config",
		base: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			gotOrg = req.Header.Get("X-Nuon-Org-ID")
			body, err := io.ReadAll(req.Body)
			if err != nil {
				return nil, err
			}
			gotBody = string(body)
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Body:       io.NopCloser(strings.NewReader("")),
				Header:     make(http.Header),
			}, nil
		}),
	}

	req, err := http.NewRequest(http.MethodPost, "https://mcp.example.com/mcp", bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"whoami","arguments":{}}}`)))
	require.NoError(t, err)
	_, err = transport.RoundTrip(req)
	require.NoError(t, err)
	require.Equal(t, "org_config", gotOrg)
	require.Contains(t, gotBody, "whoami")
}

func TestAuthRoundTripperOrgIDIsPerRequest(t *testing.T) {
	var gotOrg, gotBody string
	transport := &authRoundTripper{
		orgID: "org_config",
		base: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			gotOrg = req.Header.Get("X-Nuon-Org-ID")
			body, err := io.ReadAll(req.Body)
			if err != nil {
				return nil, err
			}
			gotBody = string(body)
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Body:       io.NopCloser(strings.NewReader("")),
				Header:     make(http.Header),
			}, nil
		}),
	}

	send := func(body string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, "https://mcp.example.com/mcp", bytes.NewReader([]byte(body)))
		require.NoError(t, err)
		_, err = transport.RoundTrip(req)
		require.NoError(t, err)
	}

	send(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_apps","arguments":{"x_nuon_org_id":"org_a","app":"app_1"}}}`)
	require.Equal(t, "org_a", gotOrg)
	require.NotContains(t, gotBody, "x_nuon_org_id")
	require.Contains(t, gotBody, "app_1")

	send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_apps","arguments":{"x_nuon_org_id":"org_b"}}}`)
	require.Equal(t, "org_b", gotOrg)
	require.NotContains(t, gotBody, "org_a")

	send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"whoami","arguments":{}}}`)
	require.Equal(t, "org_config", gotOrg)
}

func TestAuthRoundTripperOmitsEmptyAgent(t *testing.T) {
	var present bool
	transport := &authRoundTripper{
		base: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			_, present = req.Header[http.CanonicalHeaderKey(agentclient.Header)]
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Body:       io.NopCloser(strings.NewReader("")),
				Header:     make(http.Header),
			}, nil
		}),
	}

	req, err := http.NewRequest(http.MethodPost, "https://mcp.example.com/mcp", nil)
	require.NoError(t, err)
	_, err = transport.RoundTrip(req)
	require.NoError(t, err)
	require.False(t, present)
}

// mcpClientHeaders sends one request through a Service whose noteClient has
// been called with info, and returns the MCP client headers upstream received.
func mcpClientHeaders(t *testing.T, infos ...*mcp.Implementation) (name, version string) {
	t.Helper()
	t.Setenv(agentclient.EnvVar, "")

	svc := &Service{auth: &authRoundTripper{
		base: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			name = req.Header.Get(agentclient.MCPClientNameHeader)
			version = req.Header.Get(agentclient.MCPClientVersionHeader)
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Body:       io.NopCloser(strings.NewReader("")),
				Header:     make(http.Header),
			}, nil
		}),
	}}
	for _, info := range infos {
		svc.noteClient(info)
	}

	req, err := http.NewRequest(http.MethodPost, "https://mcp.example.com/mcp", nil)
	require.NoError(t, err)
	_, err = svc.auth.RoundTrip(req)
	require.NoError(t, err)
	return name, version
}

func TestAuthRoundTripperSetsMCPClientVersionHeader(t *testing.T) {
	_, version := mcpClientHeaders(t, &mcp.Implementation{Name: "claude-code", Version: "2.1.0"})
	require.Equal(t, "2.1.0", version)
}

func TestAuthRoundTripperSetsMCPClientNameHeader(t *testing.T) {
	name, _ := mcpClientHeaders(t, &mcp.Implementation{Name: "claude-code", Version: "2.1.0"})
	require.Equal(t, "claude-code", name)
}

func TestAuthRoundTripperOmitsInvalidMCPClientInfo(t *testing.T) {
	t.Run("whitespace_only_version", func(t *testing.T) {
		name, version := mcpClientHeaders(t, &mcp.Implementation{Name: "claude-code", Version: "   "})
		require.Equal(t, "claude-code", name)
		require.Empty(t, version)
	})

	t.Run("version_with_crlf", func(t *testing.T) {
		name, version := mcpClientHeaders(t, &mcp.Implementation{Name: "claude-code", Version: "2.1.0\r\nX-Injected: yes"})
		require.Equal(t, "claude-code", name)
		require.Empty(t, version)
	})

	t.Run("empty_name", func(t *testing.T) {
		name, _ := mcpClientHeaders(t, &mcp.Implementation{Name: "", Version: "2.1.0"})
		require.Empty(t, name)
	})

	t.Run("name_without_version", func(t *testing.T) {
		name, version := mcpClientHeaders(t, &mcp.Implementation{Name: "claude-code"})
		require.Equal(t, "claude-code", name)
		require.Empty(t, version)
	})
}

func TestAuthRoundTripperKeepsFirstMCPClientInfo(t *testing.T) {
	name, version := mcpClientHeaders(t,
		&mcp.Implementation{Name: "claude-code", Version: "2.1.0"},
		&mcp.Implementation{Name: "cursor", Version: "9.9.9"},
	)
	require.Equal(t, "claude-code", name)
	require.Equal(t, "2.1.0", version)
}
