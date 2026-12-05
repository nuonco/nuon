package helpers_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	apphelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/helpers"
	installhelpers "github.com/nuonco/nuon/services/ctl-api/internal/app/installs/helpers"
)

// The sandbox phone home posts the generated data through the same account
// check as a real stack, so the data must satisfy it for any install.
func TestSandboxStackDataPassesAccountCheck(t *testing.T) {
	aws := &app.AppConfig{RunnerConfig: app.AppRunnerConfig{Type: app.AppRunnerTypeAWS}}
	gcp := &app.AppConfig{RunnerConfig: app.AppRunnerConfig{Type: app.AppRunnerTypeGCP}}

	tests := map[string]struct {
		cfg     *app.AppConfig
		install app.Install
		want    map[string]string
	}{
		"aws with expected account": {
			cfg:     aws,
			install: app.Install{CloudPlatform: app.CloudPlatformAWS, ExpectedAccountID: "123456783456"},
			want:    map[string]string{"account_id": "123456783456", "account": "123456783456"},
		},
		"aws without expected account": {
			cfg:     aws,
			install: app.Install{CloudPlatform: app.CloudPlatformAWS},
		},
		"gcp with expected project": {
			cfg:     gcp,
			install: app.Install{CloudPlatform: app.CloudPlatformGCP, ExpectedProjectID: "acme-project"},
			want:    map[string]string{"project_id": "acme-project"},
		},
		"gcp without expected project": {
			cfg:     gcp,
			install: app.Install{CloudPlatform: app.CloudPlatformGCP},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			data := phoneHomePayload(t, apphelpers.GetFakeSandboxStackData(tc.cfg, "us-west-2", nil, &tc.install))

			for key, want := range tc.want {
				require.Equal(t, want, data[key], key)
			}
			require.NoError(t, installhelpers.CheckObservedCloudAccount(&tc.install, data, false))
			if tc.install.ExpectedAccountID != "" || tc.install.ExpectedProjectID != "" {
				require.NoError(t, installhelpers.CheckObservedCloudAccount(&tc.install, data, true))
			}
		})
	}
}

// phoneHomePayload round-trips through JSON, as the request does on the wire.
func phoneHomePayload(t *testing.T, data map[string]any) map[string]any {
	t.Helper()
	body, err := json.Marshal(data)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(body, &payload))
	return payload
}

func TestSandboxStackDataAccountIDIsTwelveDigitsWithoutExpected(t *testing.T) {
	cfg := &app.AppConfig{RunnerConfig: app.AppRunnerConfig{Type: app.AppRunnerTypeAWS}}
	data := apphelpers.GetFakeSandboxStackData(cfg, "us-west-2", nil, &app.Install{CloudPlatform: app.CloudPlatformAWS})
	require.Regexp(t, `^\d{12}$`, data["account_id"])
}
