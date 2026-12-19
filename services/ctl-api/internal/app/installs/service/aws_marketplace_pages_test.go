package service

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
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
			"db": map[string]any{"outputs": map[string]any{
				"endpoint":      "acme-db.cluster-abc.us-east-1.rds.amazonaws.com",
				"s3_endpoint":   "https://s3.us-east-1.amazonaws.com",
				"lb_dns_url":    "acme-lb-123.us-east-1.elb.amazonaws.com",
				"nlb_dns_url":   "acme-nlb-456.elb.us-east-1.amazonaws.com",
				"gateway_url":   "https://abc123.execute-api.us-east-1.amazonaws.com",
				"bucket_domain": "acme.s3.us-east-1.amazonaws.com",
			}},
		},
		"sandbox": map[string]any{"outputs": map[string]any{
			"nuon_dns": map[string]any{"public_domain": map[string]any{"name": "x"}},
			"cluster": map[string]any{
				"endpoint":        "https://B45486269F5E4D74.gr7.us-east-1.eks.amazonaws.com",
				"oidc_issuer_url": "https://oidc.eks.us-east-1.amazonaws.com/id/B45486269F5E4D74",
			},
		}},
	}, func(string) bool { return false })
	require.Equal(t, []string{"https://api.acme.example.com", "https://app.acme.example.com", "https://abc123.execute-api.us-east-1.amazonaws.com", "https://acme-lb-123.us-east-1.elb.amazonaws.com", "https://acme-nlb-456.elb.us-east-1.amazonaws.com"}, urls)
}

func TestMarketplacePageTemplateEscapes(t *testing.T) {
	enrollment := &AWSMarketplaceEnrollment{
		Status: AWSMarketplaceEnrollmentStatusReady, InstallID: "inst123", AccountID: "111122223333",
		AgreementID: "agmt-1", ProductID: "prod-a", Region: "us-west-2", StackName: "nuon-install-1",
		LaunchURL: "https://console.aws.amazon.com/marketplace/subscriptions/prod-a/launch?agreementId=agmt-1",
	}
	views := []*marketplacePage{
		{View: "message", Title: "t", Message: "<script>alert(1)</script>"},
		{View: "region", Title: "t", Token: `"><script>x</script>`, Regions: marketplaceRegions, Inputs: []app.AppInput{{Name: "tenant", DisplayName: "Tenant", Required: true}}},
		{View: "addon", Title: "t", Recheck: true, AddOnURL: "https://aws.amazon.com/marketplace/procurement?productId=prod-b"},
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

	buf.Reset()
	require.NoError(t, marketplacePageTemplate.Execute(&buf, views[2]))
	require.Contains(t, buf.String(), `href="https://aws.amazon.com/marketplace/procurement?productId=prod-b"`)
}

func TestMarketplacePagesSayToDeleteTheStack(t *testing.T) {
	for name, tc := range map[string]struct {
		page marketplacePage
		want bool
	}{
		"ready":     {marketplacePage{View: "ready"}, true},
		"launched":  {marketplacePage{View: "launch", AppURL: "https://app.acme.example.com"}, true},
		"deploying": {marketplacePage{View: "launch", Recheck: true}, false},
		"failed":    {marketplacePage{View: "launch", Failed: true}, false},
	} {
		t.Run(name, func(t *testing.T) {
			tc.page.Enrollment = &AWSMarketplaceEnrollment{StackName: "nuon-install-acme"}
			var buf bytes.Buffer
			require.NoError(t, marketplacePageTemplate.Execute(&buf, &tc.page))
			require.Equal(t, tc.want, strings.Contains(buf.String(), "also delete the CloudFormation stack <code>nuon-install-acme</code>"))
		})
	}
}

func TestMarketplacePageWithoutSubscriptionDetails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &service{l: zap.NewNop()}
	for name, form := range map[string]url.Values{
		"token only":   {marketplaceFormToken: {"token"}},
		"no product":   {marketplaceFormToken: {"token"}, marketplaceFormAgreement: {"agmt-1"}},
		"no agreement": {marketplaceFormToken: {"token"}, marketplaceFormProduct: {"prod-a"}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, handle := range []gin.HandlerFunc{s.AWSMarketplaceFulfillment, s.AWSMarketplaceLaunch} {
				rec := httptest.NewRecorder()
				ctx, _ := gin.CreateTestContext(rec)
				ctx.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
				ctx.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				handle(ctx)
				require.Equal(t, http.StatusBadRequest, rec.Code)
				require.Contains(t, rec.Body.String(), "Quick Launch allowlist")
			}
		})
	}
}

func TestMarketplaceRegionsAreDefaultEnabled(t *testing.T) {
	known := map[string]bool{}
	for _, r := range app.CloudPlatformAWS.Regions() {
		known[r.Value] = true
	}
	optIn := []string{"af-south-1", "ap-east-1", "ap-south-2", "ap-southeast-3", "ap-southeast-4", "ca-west-1", "eu-south-1", "eu-south-2", "eu-central-2", "il-central-1", "me-south-1", "me-central-1"}
	seen := map[string]bool{}
	for _, r := range marketplaceRegions {
		require.True(t, known[r.Code], "%s is not a known AWS region", r.Code)
		require.NotContains(t, optIn, r.Code)
		require.NotContains(t, r.Code, "gov")
		require.False(t, seen[r.Code], "%s is listed twice", r.Code)
		seen[r.Code] = true
	}
	require.Len(t, marketplaceRegions, 17)
}

func TestMarketplaceMissingBuyerInputs(t *testing.T) {
	cfg := &app.AppAWSMarketplaceConfig{BuyerInputs: []string{"tenant", "team", "secret", "note"}}
	appInputs := []app.AppInput{
		{Name: "tenant", DisplayName: "Tenant name", Required: true},
		{Name: "team", Required: true},
		{Name: "secret", Required: true, Sensitive: true},
		{Name: "note"},
		{Name: "vendor_only", Required: true},
	}
	blank, set := "", "acme"

	err := marketplaceMissingBuyerInputs(cfg, appInputs, map[string]*string{"tenant": &blank})
	var inputsErr marketplaceInputsRequiredError
	require.ErrorAs(t, err, &inputsErr)
	require.Equal(t, "Enter a value for Tenant name, team.", inputsErr.Error())
	var userErr stderr.ErrUser
	require.ErrorAs(t, err, &userErr, "the JSON enroll endpoint must still answer 400")

	require.NoError(t, marketplaceMissingBuyerInputs(cfg, appInputs, map[string]*string{"tenant": &set, "team": &set}))
}

func TestMarketplaceRegionFormKeepsSubmission(t *testing.T) {
	page := &marketplacePage{
		View: "region", Title: "t", Status: 400, Region: "eu-west-2", Regions: marketplaceRegions,
		Message: "Enter a value for Tenant name.",
		Inputs:  []app.AppInput{{Name: "tenant", DisplayName: "Tenant name", Required: true}, {Name: "team", Default: "platform"}},
	}
	var buf bytes.Buffer
	require.NoError(t, marketplacePageTemplate.Execute(&buf, page))
	out := buf.String()
	require.Contains(t, out, `role="alert">Enter a value for Tenant name.</p>`)
	require.Contains(t, out, `<option value="eu-west-2" selected>`)
	require.Equal(t, 1, strings.Count(out, " selected>"))
	require.Contains(t, out, `name="input.team" value="platform"`)
}

func TestMarketplaceLaunchInputsForm(t *testing.T) {
	inputs := []app.AppInput{
		{Name: "client_id", DisplayName: "Client ID"},
		{Name: "bootstrap_token", DisplayName: "Bootstrap token", Sensitive: true, Default: "old-secret"},
	}
	values := map[string]*string{}
	form := map[string]string{"input.client_id": " acme ", "input.bootstrap_token": ""}
	missing := marketplaceSubmittedInputs(inputs, func(k string) string { return form[k] }, values)
	require.Equal(t, []string{"Bootstrap token"}, missing)
	require.Equal(t, "acme", *values["client_id"])

	form["input.bootstrap_token"] = "new-secret"
	require.Empty(t, marketplaceSubmittedInputs(inputs, func(k string) string { return form[k] }, values))
	require.Equal(t, "new-secret", *values["bootstrap_token"])

	var buf bytes.Buffer
	require.NoError(t, marketplacePageTemplate.Execute(&buf, &marketplacePage{View: "inputs", Title: "x", Inputs: inputs}))
	require.Contains(t, buf.String(), `type="password" id="input-bootstrap_token"`)
	require.Contains(t, buf.String(), `value="acme"`)
	require.NotContains(t, buf.String(), "secret")
}

func TestMarketplaceAppURLsDropDomainsWithoutARecord(t *testing.T) {
	var asked []string
	lookup := func(_ context.Context, host string) ([]string, error) {
		asked = append(asked, host)
		switch host {
		case "previews.acme.example.com.":
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		case "slow.acme.example.com.":
			return nil, &net.DNSError{Err: "i/o timeout", Name: host, IsTimeout: true}
		}
		return []string{"192.0.2.10"}, nil
	}
	urls := func(outputs map[string]any) []string {
		return marketplaceAppURLs(map[string]any{"components": map[string]any{"nlb": map[string]any{"outputs": outputs}}},
			marketplaceHostMissing(t.Context(), lookup))
	}

	require.Empty(t, urls(map[string]any{"preview_domain": "previews.acme.example.com"}))
	require.Equal(t, []string{"https://app.acme.example.com"}, urls(map[string]any{"preview_domain": "previews.acme.example.com", "app_domain": "app.acme.example.com"}))
	require.Equal(t, []string{"https://slow.acme.example.com"}, urls(map[string]any{"app_domain": "slow.acme.example.com"}), "a DNS outage hides nothing")

	asked = nil
	require.Equal(t, []string{"https://previews.acme.example.com"}, urls(map[string]any{"app_url": "https://previews.acme.example.com"}), "a full URL is the vendor's choice")
	require.Empty(t, asked)
}
