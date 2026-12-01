package cmd

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
)

func TestAdminProviderGraph(t *testing.T) {
	var deps adminDeps
	providers := append((&cli{}).providers(), fx.NopLogger, fx.Populate(&deps))
	require.NoError(t, fx.ValidateApp(providers...))
}
