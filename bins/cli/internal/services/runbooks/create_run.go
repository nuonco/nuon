package runbooks

import (
	"context"

	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (s *Service) CreateRun(ctx context.Context, installID, runbookID, role, requestID string, asJSON bool) error {
	view := ui.NewGetView()

	var req *models.ServiceCreateRunbookRunRequest
	if role != "" || requestID != "" {
		req = &models.ServiceCreateRunbookRunRequest{
			Role:      role,
			RequestID: requestID,
		}
	}
	run, err := s.api.CreateInstallRunbookRunWithRequest(ctx, installID, runbookID, req)
	if err != nil {
		return view.Error(err)
	}

	if asJSON {
		ui.PrintJSON(run)
		return nil
	}

	view.Render([][]string{
		{"id", run.ID},
		{"status", run.Status},
		{"status description", run.StatusDescription},
		{"install workflow id", run.InstallWorkflowID},
		{"created at", run.CreatedAt},
	})

	return nil
}
