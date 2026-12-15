package service

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func TestMarketplaceLaunchSteps(t *testing.T) {
	steps, ready, failed := marketplaceLaunchSteps(map[string]any{
		"runner":  map[string]any{"status": "active"},
		"sandbox": map[string]any{"status": "active"},
		"components": map[string]any{
			"api": map[string]any{"status": "active"},
			"db":  map[string]any{"status": "pending"},
		},
	})
	require.False(t, ready)
	require.False(t, failed)
	require.Equal(t, "Deploy your app (1 of 2 parts)", steps[2].Label)
	require.Equal(t, []string{"done", "done", "wait"}, []string{steps[0].Class, steps[1].Class, steps[2].Class})

	_, ready, failed = marketplaceLaunchSteps(map[string]any{
		"runner":     map[string]any{"status": "active"},
		"sandbox":    map[string]any{"status": "error"},
		"components": map[string]any{"api": map[string]any{"status": "active"}},
	})
	require.False(t, ready)
	require.True(t, failed)

	_, ready, _ = marketplaceLaunchSteps(map[string]any{
		"runner":     map[string]any{"status": "active"},
		"sandbox":    map[string]any{"status": "active"},
		"components": map[string]any{},
	})
	require.False(t, ready, "an install with no components is not ready")
}

func TestMarketplaceAppURLs(t *testing.T) {
	urls := marketplaceAppURLs(map[string]any{
		"components": map[string]any{
			"api": map[string]any{"outputs": map[string]any{
				"endpoint":      "https://api.acme.example.com",
				"image_url":     "111122223333.dkr.ecr.us-east-1.amazonaws.com/api",
				"target_domain": "internal.example.com",
				"name":          "api",
			}},
			"web": map[string]any{"outputs": map[string]any{
				"domain": "app.acme.example.com",
			}},
		},
		"sandbox": map[string]any{"outputs": map[string]any{
			"nuon_dns": map[string]any{"public_domain": map[string]any{"name": "x"}},
		}},
	})
	require.Equal(t, []string{"https://api.acme.example.com", "https://app.acme.example.com"}, urls)
}

func TestMarketplacePageTemplateEscapes(t *testing.T) {
	enrollment := &AWSMarketplaceEnrollment{
		Status: AWSMarketplaceEnrollmentStatusReady, InstallID: "inst123", AccountID: "111122223333",
		AgreementID: "agmt-1", ProductID: "prod-a", Region: "us-west-2", StackName: "nuon-install-1",
		LaunchURL: "https://aws.amazon.com/marketplace/launch?agreementId=agmt-1&productId=prod-a",
	}
	views := []*marketplacePage{
		{View: "message", Title: "t", Message: "<script>alert(1)</script>"},
		{View: "region", Title: "t", Token: `"><script>x</script>`, Regions: marketplaceRegions, Inputs: []app.AppInput{{Name: "tenant", DisplayName: "Tenant", Required: true}}},
		{View: "addon", Title: "t", Recheck: true},
		{View: "setup", Title: "t", Recheck: true, Enrollment: enrollment, LaunchURL: enrollment.LaunchURL},
		{View: "pending", Title: "t", Recheck: true, Enrollment: enrollment},
		{View: "ready", Title: "t", Enrollment: enrollment},
		{View: "launch", Title: "t", Enrollment: enrollment, Steps: []marketplaceStep{{Label: "Connect", Class: "done"}}, AppURL: "https://app.acme.example.com"},
	}
	for _, page := range views {
		t.Run(page.View, func(t *testing.T) {
			var buf bytes.Buffer
			require.NoError(t, marketplacePageTemplate.Execute(&buf, page))
			out := buf.String()
			require.NotContains(t, out, "<script>alert(1)</script>")
			require.NotContains(t, out, `"><script>x</script>`)
		})
	}

	var buf bytes.Buffer
	require.NoError(t, marketplacePageTemplate.Execute(&buf, views[5]))
	require.Contains(t, buf.String(), "nuon-install-1")
	require.Contains(t, buf.String(), "AWS offers to copy the launch values")

	buf.Reset()
	require.NoError(t, marketplacePageTemplate.Execute(&buf, views[1]))
	require.Contains(t, buf.String(), `name="input.tenant"`)
	require.Contains(t, buf.String(), `value="us-west-2"`)
}
