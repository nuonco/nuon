package cloudformation

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func roleWithInlinePolicy(actions []string) map[string]any {
	return map[string]any{
		"Type": "AWS::IAM::Role",
		"Properties": map[string]any{
			"Policies": []any{
				map[string]any{
					"PolicyName": "p",
					"PolicyDocument": map[string]any{
						"Version": "2012-10-17",
						"Statement": []any{
							map[string]any{"Effect": "Allow", "Resource": "*", "Action": actions},
						},
					},
				},
			},
		},
	}
}

func TestAddWorkloadBoundaryAcceptsSmallPolicy(t *testing.T) {
	resources := map[string]any{"Role": roleWithInlinePolicy([]string{"s3:GetObject"})}
	require.NoError(t, addWorkloadBoundary(resources))
	require.Contains(t, resources, "WorkloadPermissionBoundary")
}

func TestAddWorkloadBoundaryRejectsOversizedPolicy(t *testing.T) {
	actions := make([]string, 0, 800)
	for i := 0; i < 800; i++ {
		actions = append(actions, "service"+strings.Repeat("x", 4)+":Action"+strings.Repeat("y", 4))
	}
	resources := map[string]any{"Role": roleWithInlinePolicy(actions)}
	err := addWorkloadBoundary(resources)
	require.ErrorContains(t, err, "over the 6144 character IAM limit")
	require.NotContains(t, resources, "WorkloadPermissionBoundary")
}
