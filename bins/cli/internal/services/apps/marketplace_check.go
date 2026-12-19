package apps

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/pkg/marketplacecheck"
)

func (s *Service) MarketplaceCheck(plans, manifests []string, opts marketplacecheck.Options, stdin io.Reader, asJSON bool) error {
	if len(plans)+len(manifests) == 0 {
		return ui.PrintError(&ui.CLIUserError{Msg: "pass at least one --plan or --manifests file"})
	}
	fromStdin := 0
	for _, path := range append(slices.Clone(plans), manifests...) {
		if path == "-" {
			fromStdin++
		}
	}
	if fromStdin > 1 {
		return ui.PrintError(&ui.CLIUserError{Msg: "only one --plan or --manifests can be read from stdin, pass the others as files"})
	}
	report, err := marketplaceCheck(plans, manifests, opts, stdin)
	if err != nil {
		return ui.PrintError(&ui.CLIUserError{Msg: err.Error()})
	}

	failed := report.Errors()
	var failure error
	if failed > 0 {
		failure = &ui.ErrExitCode{Err: fmt.Errorf("%d of the AWS Marketplace checks failed", failed), Code: "checks_failed", Exit: 1}
	}
	if asJSON {
		if failure != nil {
			return ui.PrintJSONFailure(report, failure)
		}
		ui.PrintJSON(report)
		return nil
	}
	if len(report.Findings) > 0 {
		rows := [][]string{{"SEVERITY", "RULE", "RESOURCE", "PROBLEM", "FILE"}}
		for _, f := range report.Findings {
			rows = append(rows, []string{string(f.Severity), string(f.Rule), f.Resource, f.Message, f.Source})
		}
		ui.NewListView().Render(rows)
	}
	if failure != nil {
		return ui.PrintError(failure)
	}
	ui.PrintSuccess(fmt.Sprintf("checked %d AWS resources, %d warnings", report.Checked, len(report.Findings)))
	return nil
}

func marketplaceCheck(plans, manifests []string, opts marketplacecheck.Options, stdin io.Reader) (*marketplacecheck.Report, error) {
	read := func(path string) ([]byte, error) {
		if path == "-" {
			return io.ReadAll(stdin)
		}
		return os.ReadFile(path)
	}
	report := &marketplacecheck.Report{Findings: []marketplacecheck.Finding{}}
	for _, path := range plans {
		data, err := read(path)
		if err != nil {
			return nil, err
		}
		r, err := marketplacecheck.CheckPlan(path, data, opts)
		if err != nil {
			return nil, err
		}
		report.Merge(r)
	}
	if len(manifests) == 0 {
		return report, nil
	}
	sources := map[string]io.Reader{}
	for _, path := range manifests {
		data, err := read(path)
		if err != nil {
			return nil, err
		}
		sources[path] = bytes.NewReader(data)
	}
	r, err := marketplacecheck.CheckManifests(sources, manifests, opts)
	if err != nil {
		return nil, err
	}
	report.Merge(r)
	return report, nil
}
