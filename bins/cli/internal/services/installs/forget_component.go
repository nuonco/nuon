package installs

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/bins/cli/internal/lookup"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/bins/cli/internal/ui/bubbles"
)

func (s *Service) ForgetComponent(ctx context.Context, installID, componentID string, skipConfirm, asJSON bool) error {
	installID, err := lookup.InstallID(ctx, s.api, installID)
	if err != nil {
		return ui.PrintError(err)
	}

	install, err := s.api.GetInstall(ctx, installID)
	if err != nil {
		return ui.PrintError(err)
	}

	installComponent, err := lookup.InstallComponent(ctx, s.api, install.ID, componentID)
	if err != nil {
		return ui.PrintError(err)
	}
	componentID = installComponent.ComponentID
	componentName := componentID
	if installComponent.Component != nil {
		componentName = installComponent.Component.Name
	}

	if !skipConfirm {
		ok, err := bubbles.ShowConfirmDialog(
			fmt.Sprintf("Forget %s? This removes it from Nuon's tracking without destroying its infrastructure and cannot be undone.", componentName),
			s.cfg.Interactive,
		)
		if err != nil {
			return ui.PrintError(err)
		}
		if !ok {
			return nil
		}
	}

	if err := s.api.ForgetInstallComponent(ctx, installID, componentID); err != nil {
		return ui.PrintJSONError(err)
	}

	printActionResult(asJSON, "successfully forgot component", actionResult{
		InstallID: installID,
		Status:    "component_forgotten",
	})
	return nil
}
