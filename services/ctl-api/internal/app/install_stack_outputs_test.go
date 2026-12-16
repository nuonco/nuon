package app

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/generics"
)

func TestInstallStackOutputsRunnerDisabled(t *testing.T) {
	for name, tc := range map[string]struct {
		data pgtype.Hstore
		want bool
	}{
		"runner_enabled false": {pgtype.Hstore{"runner_enabled": generics.ToPtr("false")}, true},
		"runner_enabled true":  {pgtype.Hstore{"runner_enabled": generics.ToPtr("true")}, false},
		"key absent":           {pgtype.Hstore{"account_id": generics.ToPtr("123")}, false},
		"key present but null": {pgtype.Hstore{"runner_enabled": nil}, false},
	} {
		t.Run(name, func(t *testing.T) {
			for _, platform := range []string{"aws", "gcp"} {
				data := pgtype.Hstore{}
				for k, v := range tc.data {
					data[k] = v
				}
				if platform == "gcp" {
					data["runner_service_account_email"] = generics.ToPtr("runner@example.com")
				}

				outputs := InstallStackOutputs{Data: data}
				require.NoError(t, outputs.AfterQuery(nil))
				require.Equal(t, tc.want, outputs.RunnerDisabled(), platform)
			}
		})
	}
}

func TestInstallStackOutputsWorkloadBoundaryARN(t *testing.T) {
	const boundaryARN = "arn:aws:iam::123456789012:policy/acme-workload-boundary"

	t.Run("phone home payload with boundary populates the typed field", func(t *testing.T) {
		outputs := InstallStackOutputs{Data: pgtype.Hstore{
			"account_id":            generics.ToPtr("123456789012"),
			"region":                generics.ToPtr("us-east-1"),
			"workload_boundary_arn": generics.ToPtr(boundaryARN),
		}}
		require.NoError(t, outputs.AfterQuery(nil))

		require.NotNil(t, outputs.AWSStackOutputs)
		require.Equal(t, boundaryARN, outputs.AWSStackOutputs.WorkloadBoundaryARN)
		require.Equal(t, "123456789012", outputs.AWSStackOutputs.AccountID)
		require.Contains(t, outputs.DataContents, "workload_boundary_arn")
	})

	t.Run("payload without boundary leaves the field empty", func(t *testing.T) {
		outputs := InstallStackOutputs{Data: pgtype.Hstore{
			"account_id": generics.ToPtr("123456789012"),
			"region":     generics.ToPtr("us-east-1"),
		}}
		require.NoError(t, outputs.AfterQuery(nil))

		require.NotNil(t, outputs.AWSStackOutputs)
		require.Empty(t, outputs.AWSStackOutputs.WorkloadBoundaryARN)
		require.NotContains(t, outputs.DataContents, "workload_boundary_arn")
	})
}
