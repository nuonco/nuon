package cmd

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestMarketplaceListingCommandSurface(t *testing.T) {
	c := &cli{}
	root := &cobra.Command{Use: "nuon"}
	root.AddCommand(c.marketplaceCmd())
	previous := ReadOnly
	t.Cleanup(func() { ReadOnly = previous })
	ReadOnly = true

	for _, name := range []string{"create", "status", "publish"} {
		cmd, _, err := root.Find([]string{"marketplace", "listing", name})
		require.NoError(t, err)
		require.Equal(t, name, cmd.Name())
		require.NotNil(t, cmd.Run)
		if name == "status" {
			require.NoError(t, guardReadOnly(cmd))
		} else {
			require.Error(t, guardReadOnly(cmd))
		}
	}
	for _, path := range [][]string{{"marketplace", "change-set"}, {"marketplace", "package"}} {
		cmd, _, err := root.Find(path)
		require.NoError(t, err)
		require.NoError(t, guardReadOnly(cmd))
	}
	for _, name := range []string{"stage", "release", "enroll"} {
		cmd, _, err := root.Find([]string{"marketplace", name})
		require.NoError(t, err)
		require.Error(t, guardReadOnly(cmd))
	}
	create, _, err := root.Find([]string{"marketplace", "listing", "create"})
	require.NoError(t, err)
	require.NotNil(t, create.Flags().Lookup("wait"))
	publish, _, err := root.Find([]string{"marketplace", "listing", "publish"})
	require.NoError(t, err)
	require.NotNil(t, publish.Flags().Lookup("yes"))

	other := &cobra.Command{Use: "status"}
	root.AddCommand(other)
	require.Error(t, guardReadOnly(other))
}
