package installs

import (
	"context"
	"fmt"

	"github.com/nuonco/nuon/bins/cli/internal/lookup"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
)

func (s *Service) ReconcileGet(ctx context.Context, installID string, asJSON bool) error {
	id, err := lookup.InstallID(ctx, s.api, installID)
	if err != nil {
		return ui.PrintError(err)
	}
	view, err := s.api.GetInstallReconcile(ctx, id)
	if err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(view)
		return nil
	}
	ui.Printf("Mode: %s\nDesired: config %s, inputs %s\n", view.Mode, view.AppConfigID, view.InputsID)
	if run := view.LatestRun; run != nil {
		ui.Printf("Latest cycle: %s (%s), pinned config %s, inputs %s\n", run.ID, run.Status, run.AppConfigID, run.InputsID)
		if run.HandoffFailed {
			ui.Printf("Could not start the next cycle. Review the latest target.\n")
		} else if run.RestartStage > 0 {
			ui.Printf("Restart requested from stage %d\n", run.RestartStage)
		} else if run.Active && run.FollowUp && view.Mode == "continuous" {
			ui.Printf("New changes will be checked together after this cycle.\n")
		}
	}
	rows := [][]string{{"STAGE", "RESOURCE", "ID", "STATUS", "PHASE", "FAILURES", "REASON"}}
	for _, r := range view.Resources {
		rows = append(rows, []string{fmt.Sprint(r.Stage), r.Name, r.ID, r.Status, string(r.Phase), fmt.Sprint(r.FailureCount), r.Reason})
	}
	ui.NewListView().Render(rows)
	return nil
}

func (s *Service) ReconcileHistory(ctx context.Context, installID, resourceID, before string, failures, asJSON bool) error {
	id, err := lookup.InstallID(ctx, s.api, installID)
	if err != nil {
		return ui.PrintError(err)
	}
	history, err := s.api.GetInstallReconcileHistory(ctx, id, resourceID, before, failures)
	if err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(history)
		return nil
	}
	for _, run := range history.Runs {
		ui.Printf("%s  %s  %s  stage %d  %s\n", run.CreatedAt, run.ID, run.Trigger, run.Stage, run.Status)
		for _, wf := range run.Workflows {
			ui.Printf("  Workflow %d  %s  %s\n", wf.Sequence, wf.WorkflowID, wf.Status)
		}
		for _, a := range run.Attempts {
			ui.Printf("  %s  %s  %s  %s  %s\n", a.WorkflowID, a.StepID, a.Name, a.Status, a.Failure)
		}
	}
	if len(history.Runs) == 0 {
		ui.Printf("No matching cycles.\n")
	}
	if history.Next != "" {
		ui.Printf("Older cycles: --before %s\n", history.Next)
	}
	return nil
}
