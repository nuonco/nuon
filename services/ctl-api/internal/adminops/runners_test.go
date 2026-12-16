package adminops

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

func TestUpdateRunnerGroupSkipsMarketplaceImages(t *testing.T) {
	group := &app.RunnerGroup{
		ID:      "rungrp",
		Runners: []app.Runner{{ID: "runner1"}, {ID: "runner2"}},
		Settings: app.RunnerGroupSettings{
			ContainerImageURL: app.AWSMarketplaceECRDomain + "/acme/enterprise/runner",
			ContainerImageTag: "0.19.700",
			BinaryVersion:     "0.19.700",
		},
	}

	var res UpdateRunnersResult
	(&Ops{}).updateRunnerGroup(context.Background(), group, "0.19.800", UpdateRunnersOptions{}, &res)

	require.Equal(t, 2, res.Total)
	require.Equal(t, 2, res.Skipped)
	require.Zero(t, res.Updated)
	require.Zero(t, res.Failed)
	require.Equal(t, "0.19.700", group.Settings.ContainerImageTag)
}
