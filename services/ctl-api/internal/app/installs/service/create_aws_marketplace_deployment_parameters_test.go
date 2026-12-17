package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	pkgappbundle "github.com/nuonco/nuon/pkg/appbundle"
)

func TestAWSMarketplaceDeploymentParametersMarshalJSON(t *testing.T) {
	params := AWSMarketplaceDeploymentParameters{
		InstallID:      "inl_123",
		RunnerID:       "rnr_123",
		PhoneHomeID:    "phm_123",
		Region:         "us-east-1",
		PhoneHomeToken: "tok_secret",
		AgreementID:    "agmt-abc123",
		StackInputs: map[string]string{
			"root_domain":            "app.example.com",
			"kms_identity_unique_id": "",
		},
	}

	raw, err := json.Marshal(params)
	require.NoError(t, err)

	var decoded map[string]any
	require.NoError(t, json.Unmarshal(raw, &decoded))

	require.Equal(t, "inl_123", decoded["install_id"])
	require.Equal(t, "rnr_123", decoded["runner_id"])
	require.Equal(t, "phm_123", decoded["phone_home_id"])
	require.Equal(t, "us-east-1", decoded["region"])
	require.Equal(t, "tok_secret", decoded["phone_home_token"])
	require.Equal(t, "agmt-abc123", decoded["agreement_id"])
	require.Equal(t, "app.example.com", decoded["input_root_domain"])
	require.Contains(t, decoded, "input_kms_identity_unique_id")
	require.Equal(t, "", decoded["input_kms_identity_unique_id"])
}

func TestMarketplaceStackInputValues(t *testing.T) {
	ptr := func(s string) *string { return &s }
	specs := []pkgappbundle.InputSpec{{Name: "root_domain"}, {Name: "workspace_id"}}
	defaults := map[string]string{"root_domain": "sandbox-{{ .nuon.install.id | substr 0 15 }}.example.com"}

	got, err := marketplaceStackInputValues(specs, map[string]*string{"root_domain": ptr(""), "workspace_id": ptr("ws")}, defaults, "inlabc123def456ghi789jkl0")
	require.NoError(t, err)
	require.Equal(t, map[string]string{"root_domain": "sandbox-inlabc123def456.example.com", "workspace_id": "ws"}, got)

	got, err = marketplaceStackInputValues(specs, map[string]*string{"root_domain": ptr("app.acme.com")}, defaults, "inlabc123def456ghi789jkl0")
	require.NoError(t, err)
	require.Equal(t, "app.acme.com", got["root_domain"])
}

func TestCheckMarketplacePolicyInputs(t *testing.T) {
	policyInputs := []pkgappbundle.InputSpec{{Name: "root_domain"}}
	require.NoError(t, checkMarketplacePolicyInputs(policyInputs, map[string]string{"root_domain": "app.acme.com", "note": "a*b"}))
	for _, bad := range []string{"*", "*.com", "app.?.com", "${aws:username}", `a"b`} {
		require.Error(t, checkMarketplacePolicyInputs(policyInputs, map[string]string{"root_domain": bad}), bad)
	}
}
