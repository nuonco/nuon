package productanalytics

import (
	"testing"

	posthog "github.com/posthog/posthog-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStampDeploymentByocName(t *testing.T) {
	t.Parallel()

	t.Run("sets byoc_name when configured", func(t *testing.T) {
		t.Parallel()
		stamp := stampDeployment(nil, "prod", "api.example.com", "acme payments", "")
		msg := stamp(posthog.Capture{
			DistinctId: "user@example.com",
			Event:      "cli_command",
			Properties: posthog.NewProperties().Set("command", "apps list"),
		})
		capture, ok := msg.(posthog.Capture)
		require.True(t, ok)
		assert.Equal(t, "acme payments", capture.Properties["byoc_name"])
		assert.Equal(t, "prod", capture.Properties["env"])
		assert.Equal(t, "api.example.com", capture.Properties["api_host"])
	})

	t.Run("omits byoc_name when empty", func(t *testing.T) {
		t.Parallel()
		stamp := stampDeployment(nil, "prod", "api.example.com", "", "")
		msg := stamp(posthog.Capture{
			DistinctId: "user@example.com",
			Event:      "cli_command",
		})
		capture, ok := msg.(posthog.Capture)
		require.True(t, ok)
		_, present := capture.Properties["byoc_name"]
		assert.False(t, present)
	})
}

func TestStampDeployment(t *testing.T) {
	t.Parallel()

	t.Run("api_version_stamped", func(t *testing.T) {
		t.Parallel()
		stamp := stampDeployment(nil, "prod", "api.example.com", "acme payments", "0.19.1109")
		msg := stamp(posthog.Capture{
			DistinctId: "user@example.com",
			Event:      "cli_command",
		})
		capture, ok := msg.(posthog.Capture)
		require.True(t, ok)
		assert.Equal(t, "0.19.1109", capture.Properties["api_version"])
	})

	t.Run("omits_api_version_when_unset", func(t *testing.T) {
		t.Parallel()
		stamp := stampDeployment(nil, "prod", "api.example.com", "acme payments", "")
		msg := stamp(posthog.Capture{
			DistinctId: "user@example.com",
			Event:      "cli_command",
		})
		capture, ok := msg.(posthog.Capture)
		require.True(t, ok)
		_, present := capture.Properties["api_version"]
		assert.False(t, present)
	})

	t.Run("preserves_existing_event_properties", func(t *testing.T) {
		t.Parallel()
		stamp := stampDeployment(nil, "prod", "api.example.com", "acme payments", "0.19.1109")
		msg := stamp(posthog.Capture{
			DistinctId: "user@example.com",
			Event:      "cli_command",
			Properties: posthog.NewProperties().
				Set("command", "apps list").
				Set("agent", "claude"),
		})
		capture, ok := msg.(posthog.Capture)
		require.True(t, ok)
		assert.Equal(t, "apps list", capture.Properties["command"])
		assert.Equal(t, "claude", capture.Properties["agent"])
		assert.Equal(t, "acme payments", capture.Properties["byoc_name"])
		assert.Equal(t, "0.19.1109", capture.Properties["api_version"])
	})

	t.Run("preserves_cli_and_mcp_client_versions", func(t *testing.T) {
		t.Parallel()
		stamp := stampDeployment(nil, "prod", "api.example.com", "acme payments", "0.19.1107")
		msg := stamp(posthog.Capture{
			DistinctId: "user@example.com",
			Event:      "cli_command",
			Properties: posthog.NewProperties().
				Set("cli_version", "1.2.3").
				Set("$mcp_client_version", "4.5.6"),
		})
		capture, ok := msg.(posthog.Capture)
		require.True(t, ok)
		assert.Equal(t, "1.2.3", capture.Properties["cli_version"])
		assert.Equal(t, "4.5.6", capture.Properties["$mcp_client_version"])
		assert.Equal(t, "0.19.1107", capture.Properties["api_version"])
	})

	t.Run("promotes_mcp_client_version_fallback", func(t *testing.T) {
		t.Parallel()
		stamp := stampDeployment(nil, "prod", "api.example.com", "", "")
		msg := stamp(posthog.Capture{
			DistinctId: "user@example.com",
			Event:      "$mcp_tool_call",
			Properties: posthog.NewProperties().
				Set("mcp_client_version", "2.1.0").
				Set("mcp_client_name", "claude-code"),
		})
		capture, ok := msg.(posthog.Capture)
		require.True(t, ok)
		assert.Equal(t, "2.1.0", capture.Properties["$mcp_client_version"])
		assert.Equal(t, "claude-code", capture.Properties["$mcp_client_name"])
		_, present := capture.Properties["mcp_client_version"]
		assert.False(t, present)
		_, present = capture.Properties["mcp_client_name"]
		assert.False(t, present)
	})

	t.Run("preserves_mcp_client_version", func(t *testing.T) {
		t.Parallel()
		stamp := stampDeployment(nil, "prod", "api.example.com", "", "")
		msg := stamp(posthog.Capture{
			DistinctId: "user@example.com",
			Event:      "$mcp_tool_call",
			Properties: posthog.NewProperties().
				Set("$mcp_client_version", "3.0.0").
				Set("$mcp_client_name", "existing").
				Set("mcp_client_version", "2.1.0").
				Set("mcp_client_name", "claude-code"),
		})
		capture, ok := msg.(posthog.Capture)
		require.True(t, ok)
		assert.Equal(t, "3.0.0", capture.Properties["$mcp_client_version"])
		assert.Equal(t, "existing", capture.Properties["$mcp_client_name"])
		_, present := capture.Properties["mcp_client_version"]
		assert.False(t, present)
		_, present = capture.Properties["mcp_client_name"]
		assert.False(t, present)
	})

	t.Run("removes_mcp_client_fallback_properties", func(t *testing.T) {
		t.Parallel()
		stamp := stampDeployment(nil, "prod", "api.example.com", "", "")
		msg := stamp(posthog.Capture{
			DistinctId: "user@example.com",
			Event:      "$mcp_tool_call",
			Properties: posthog.NewProperties().
				Set("mcp_client_version", "").
				Set("mcp_client_name", ""),
		})
		capture, ok := msg.(posthog.Capture)
		require.True(t, ok)
		_, present := capture.Properties["$mcp_client_version"]
		assert.False(t, present)
		_, present = capture.Properties["$mcp_client_name"]
		assert.False(t, present)
		_, present = capture.Properties["mcp_client_version"]
		assert.False(t, present)
		_, present = capture.Properties["mcp_client_name"]
		assert.False(t, present)
	})
}
