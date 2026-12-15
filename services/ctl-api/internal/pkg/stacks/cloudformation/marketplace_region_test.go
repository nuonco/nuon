package cloudformation

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/appbundle"
)

func TestSubstitutesStackRegionPlaceholder(t *testing.T) {
	resources := compile(t, map[string]any{
		"PhoneHomeFunction": phoneHomeFixture("mpinstall0000000000000000a"),
		"RdsSecrets": map[string]any{
			"Type": "AWS::IAM::Policy",
			"Properties": map[string]any{
				"PolicyName": "rds",
				"Roles":      []any{"mpinstall0000000000000000a-maintenance"},
				"PolicyDocument": map[string]any{
					"Version": "2012-10-17",
					"Statement": []any{
						map[string]any{
							"Effect":   "Allow",
							"Action":   "secretsmanager:GetSecretValue",
							"Resource": "arn:aws:secretsmanager:" + appbundle.StackRegionPlaceholder + "::secret:rds!*",
							"Condition": map[string]any{
								"StringEquals": map[string]any{"aws:ResourceTag/install.nuon.co/id": "mpinstall0000000000000000a"},
							},
						},
					},
				},
			},
		},
	})

	encoded, err := json.Marshal(resources)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), appbundle.StackRegionPlaceholder)

	stmt := resources["RdsSecrets"].(map[string]any)["Properties"].(map[string]any)["PolicyDocument"].(map[string]any)["Statement"].([]any)[0].(map[string]any)
	require.Equal(t, map[string]any{"Fn::Sub": "arn:aws:secretsmanager:${AWS::Region}::secret:rds!*"}, stmt["Resource"])
}
