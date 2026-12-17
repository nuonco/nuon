package serviceaccounts

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/nuonco/nuon/bins/cli/internal/services/roles"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (s *Service) CreateScopedServiceAccount(ctx context.Context, name, bindingsFile string, asJSON bool) error {
	if s.cfg.OrgID == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "current org is not set, use orgs select to set one"})
	}
	if strings.TrimSpace(name) == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "name is required"})
	}
	bindings, err := readBindingsFile(bindingsFile)
	if err != nil {
		return ui.PrintError(&ui.CLIUserError{Msg: err.Error()})
	}
	return s.createWithBindings(ctx, name, bindings, asJSON)
}

func (s *Service) CreateScopedServiceAccountWithBinding(ctx context.Context, name, roleKey, roleID string, scopeInput roles.ScopeInput, asJSON bool) error {
	if s.cfg.OrgID == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "current org is not set, use orgs select to set one"})
	}
	if strings.TrimSpace(name) == "" {
		return ui.PrintError(&ui.CLIUserError{Msg: "name is required"})
	}
	assignment, err := roles.ResolveBindingAssignment(ctx, s.api, s.cfg.OrgID, roleKey, roleID, scopeInput)
	if err != nil {
		return ui.PrintError(err)
	}
	return s.createWithBindings(ctx, name, []*models.AccountBindingAssignment{assignment}, asJSON)
}

func (s *Service) createWithBindings(ctx context.Context, name string, bindings []*models.AccountBindingAssignment, asJSON bool) error {
	account, err := s.api.CreateServiceAccount(ctx, &models.ServiceCreateServiceAccountRequest{
		Name:     &name,
		Bindings: bindings,
	})
	if err != nil {
		return ui.PrintError(err)
	}
	if asJSON {
		ui.PrintJSON(account)
		return nil
	}
	rows := [][]string{{"id", account.ID}, {"name", account.Name}, {"email", account.Email}}
	for _, binding := range account.RoleBindings {
		rows = append(rows, []string{"binding", fmt.Sprintf("%s: %s on %s/%s", binding.ID, binding.RoleID, binding.ScopeKind, binding.ScopeID)})
	}
	ui.NewGetView().Render(rows)
	return nil
}

func readBindingsFile(path string) ([]*models.AccountBindingAssignment, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read bindings file: %w", err)
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	var bindings []*models.AccountBindingAssignment
	if err := decoder.Decode(&bindings); err != nil {
		return nil, fmt.Errorf("bindings file must contain a JSON array of {role_id, scope: {kind, id}} assignments: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("bindings file must contain exactly one JSON array")
	}
	if len(bindings) == 0 {
		return nil, fmt.Errorf("bindings file must contain at least one assignment")
	}
	for i, binding := range bindings {
		if err := roles.ValidateBindingAssignment(binding); err != nil {
			return nil, fmt.Errorf("binding %d: %w", i+1, err)
		}
	}
	return bindings, nil
}
