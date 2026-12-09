package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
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
