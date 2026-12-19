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
		stamp := stampDeployment(nil, "prod", "api.example.com", "acme payments")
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
		stamp := stampDeployment(nil, "prod", "api.example.com", "")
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
