package lookup

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func ComponentID(ctx context.Context, apiClient nuon.Client, appID string, compIDOrName string) (string, error) {
	if appID == "" {
		return "", &ui.CLIUserError{
			Msg: "app must be set using nuon apps select first",
		}
	}

	app, err := apiClient.GetApp(ctx, appID)
	if err != nil {
		return "", &ui.CLIUserError{
			Msg: "unable to lookup app id",
		}
	}

	appID = app.ID
	appComp, err := apiClient.GetAppComponent(ctx, appID, compIDOrName)

	if err != nil {
		return "", &ui.CLIUserError{
			Msg: fmt.Sprintf("component id or name is not valid: %s", compIDOrName),
		}
	}

	return appComp.ID, nil
}

func InstallComponent(ctx context.Context, apiClient nuon.Client, installID string, compIDOrName string) (*models.AppInstallComponent, error) {
	const limit = 100
	for _, synced := range []bool{true, false} {
		for offset := 0; ; offset += limit {
			cmps, hasMore, err := apiClient.GetInstallComponents(ctx, installID, &models.GetPaginatedQuery{Offset: offset, Limit: limit},
				nuon.GetInstallComponentsOpts{Synced: &synced})
			if err != nil {
				return nil, err
			}
			for _, cmp := range cmps {
				if cmp.ComponentID == compIDOrName || (cmp.Component != nil && cmp.Component.Name == compIDOrName) {
					return cmp, nil
				}
			}
			if !hasMore {
				break
			}
		}
	}
	return nil, &ui.CLIUserError{
		Msg: fmt.Sprintf("component id or name is not valid for this install: %s", compIDOrName),
	}
}
