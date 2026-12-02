package helpers

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func fakeSandboxAppConfig(runnerType app.AppRunnerType) *app.AppConfig {
	return &app.AppConfig{
		RunnerConfig: app.AppRunnerConfig{Type: runnerType},
		BreakGlassConfig: app.AppBreakGlassConfig{
			Roles: []app.AppAWSIAMRoleConfig{{Name: "break-glass"}},
		},
		PermissionsConfig: app.AppPermissionsConfig{
			CustomRoles:   []app.AppAWSIAMRoleConfig{{Name: "custom"}},
			NamedPolicies: []app.AppNamedIAMPolicyConfig{{Name: "named"}},
		},
	}
}

func TestGetFakeSandboxStackData_AWSUsesInstallExpectedAccount(t *testing.T) {
	install := &app.Install{ID: "inlacme", ExpectedAccountID: "123456789124"}

	data := GetFakeSandboxStackData(fakeSandboxAppConfig(app.AppRunnerTypeAWS), install, "us-east-1", nil)

	require.Equal(t, "123456789124", data["account_id"])
	require.Equal(t, "123456789124", data["account"])
	for _, key := range []string{"maintenance_iam_role_arn", "provision_iam_role_arn", "deprovision_iam_role_arn", "reprovision_iam_role_arn", "runner_iam_role_arn"} {
		require.Contains(t, data[key], "arn:aws:iam::123456789124:", key)
	}
	for _, key := range []string{"break_glass_role_arns", "custom_role_arns", "named_policy_arns"} {
		for name, arn := range data[key].(map[string]string) {
			require.Contains(t, arn, "arn:aws:iam::123456789124:", key+"."+name)
		}
	}
}

func TestGetFakeSandboxStackData_AWSWithoutExpectedAccountUsesFakeAccount(t *testing.T) {
	data := GetFakeSandboxStackData(fakeSandboxAppConfig(app.AppRunnerTypeAWS), &app.Install{ID: "inlacme"}, "us-east-1", nil)

	require.Regexp(t, regexp.MustCompile(`^[0-9]{12}$`), data["account_id"])
	require.Equal(t, data["account_id"], data["account"])
}

func TestGetFakeSandboxStackData_GCPUsesInstallExpectedProject(t *testing.T) {
	install := &app.Install{ID: "inlacme", ExpectedProjectID: "acme-prod"}

	data := GetFakeSandboxStackData(fakeSandboxAppConfig(app.AppRunnerTypeGCP), install, "us-central1", nil)

	require.Equal(t, "acme-prod", data["project_id"])
	suffix := "@acme-prod.iam.gserviceaccount.com"
	for key, value := range data {
		switch v := value.(type) {
		case string:
			if strings.HasSuffix(key, "_sa_email") || key == "runner_service_account_email" {
				require.True(t, strings.HasSuffix(v, suffix), "%s = %s", key, v)
			}
		case map[string]string:
			if strings.HasSuffix(key, "_sa_emails") {
				for name, email := range v {
					require.True(t, strings.HasSuffix(email, suffix), "%s.%s = %s", key, name, email)
				}
			}
		}
	}
}
