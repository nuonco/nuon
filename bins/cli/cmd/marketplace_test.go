package cmd

import (
	"testing"
	"time"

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
	for _, path := range [][]string{{"marketplace", "change-set"}, {"marketplace", "package"}, {"marketplace", "check"}} {
		cmd, _, err := root.Find(path)
		require.NoError(t, err)
		require.NoError(t, guardReadOnly(cmd))
	}
	for _, name := range []string{"stage", "release", "enroll"} {
		cmd, _, err := root.Find([]string{"marketplace", name})
		require.NoError(t, err)
		require.Error(t, guardReadOnly(cmd))
	}
	list, _, err := root.Find([]string{"marketplace", "templates", "list"})
	require.NoError(t, err)
	require.NoError(t, guardReadOnly(list))
	retire, _, err := root.Find([]string{"marketplace", "templates", "retire"})
	require.NoError(t, err)
	require.Equal(t, "retire", retire.Name())
	require.Error(t, guardReadOnly(retire))
	require.NotNil(t, retire.Flags().Lookup("yes"))

	create, _, err := root.Find([]string{"marketplace", "listing", "create"})
	require.NoError(t, err)
	require.NotNil(t, create.Flags().Lookup("wait"))
	publish, _, err := root.Find([]string{"marketplace", "listing", "publish"})
	require.NoError(t, err)
	require.NotNil(t, publish.Flags().Lookup("yes"))

	release, _, err := root.Find([]string{"marketplace", "release"})
	require.NoError(t, err)
	for _, flag := range []string{"version", "image", "notes", "wait", "timeout", "wait-timeout", "runner", "runner-tag", "runner-source", "runner-repository", "aws-profile", "dry-run", "record-only"} {
		require.NotNil(t, release.Flags().Lookup(flag), flag)
	}
	require.Nil(t, release.Flags().Lookup("skip-runner"))
	require.Empty(t, release.Flags().Lookup("timeout").Deprecated)
	require.True(t, release.Flags().Lookup("wait-timeout").Hidden)
	require.Equal(t, "false", release.Flags().Lookup("app-images").DefValue)
	require.Equal(t, "false", release.Flags().Lookup("runner").DefValue)
	require.Equal(t, "false", release.Flags().Lookup("wait").DefValue)
	timeout, err := release.Flags().GetDuration("timeout")
	require.NoError(t, err)
	require.Equal(t, 2*time.Hour, timeout)
	timeout, err = release.Flags().GetDuration("wait-timeout")
	require.NoError(t, err)
	require.Equal(t, 2*time.Hour, timeout)

	require.NoError(t, release.ParseFlags([]string{"--version", "1.0.0", "--image", "a", "--image", "b", "--wait", "--timeout", "30m"}))
	images, err := release.Flags().GetStringArray("image")
	require.NoError(t, err)
	require.Equal(t, []string{"a", "b"}, images)
	timeout, err = release.Flags().GetDuration("timeout")
	require.NoError(t, err)
	require.Equal(t, 30*time.Minute, timeout)

	require.NoError(t, release.ParseFlags([]string{"--runner-tag", "0.19.700", "--dry-run", "--wait-timeout", "90m"}))
	tag, err := release.Flags().GetString("runner-tag")
	require.NoError(t, err)
	require.Equal(t, "0.19.700", tag)
	dryRun, err := release.Flags().GetBool("dry-run")
	require.NoError(t, err)
	require.True(t, dryRun)
	timeout, err = release.Flags().GetDuration("timeout")
	require.NoError(t, err)
	require.Equal(t, 90*time.Minute, timeout)

	other := &cobra.Command{Use: "status"}
	root.AddCommand(other)
	require.Error(t, guardReadOnly(other))
}
