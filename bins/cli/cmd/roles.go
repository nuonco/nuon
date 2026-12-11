package cmd

import (
	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (c *cli) rolesCmd() *cobra.Command {
	rolesCmd := &cobra.Command{
		Use:               "roles",
		Short:             "View roles and manage scoped account bindings",
		PersistentPreRunE: c.persistentPreRunE,
		GroupID:           AdditionalGroup.ID,
	}

	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List roles assignable to members and service accounts",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.roles
			return svc.ListRoles(cmd.Context(), PrintJSON)
		}),
	}
	rolesCmd.AddCommand(listCmd)

	rolesCmd.AddCommand(&cobra.Command{
		Use:         "catalog",
		Short:       "List native role definitions, scope kinds, and workload eligibility",
		Annotations: outputsAnnotation(OutputTable, OutputJSON, OutputAgent),
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.roles.Catalog(cmd.Context(), PrintJSON)
		}),
	})
	rolesCmd.AddCommand(c.roleBindingsCmd())

	return rolesCmd
}

func (c *cli) roleBindingsCmd() *cobra.Command {
	bindingsCmd := &cobra.Command{
		Use:   "bindings",
		Short: "List, grant, replace, or revoke individual account bindings",
	}
	for _, action := range []string{"list", "grant", "replace", "revoke"} {
		var accountID, bindingID, roleID, scopeKind, scopeID string
		cmd := &cobra.Command{
			Use: action,
			Short: map[string]string{
				"list":    "List all bindings for an account in the current org",
				"grant":   "Grant one scoped role binding to an account",
				"replace": "Replace only the specified binding, preserving all other bindings",
				"revoke":  "Revoke only the specified binding, preserving all other bindings",
			}[action],
			Annotations: outputsAnnotation(OutputTable, OutputJSON, OutputAgent),
			Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
				assignment := &models.AccountBindingAssignment{
					RoleID: roleID,
					Scope:  &models.PermissionsBindingScope{Kind: models.PermissionsResourceKind(scopeKind), ID: scopeID},
				}
				switch action {
				case "list":
					return c.roles.ListBindings(cmd.Context(), accountID, PrintJSON)
				case "grant":
					return c.roles.GrantBinding(cmd.Context(), accountID, assignment, PrintJSON)
				case "replace":
					return c.roles.ReplaceBinding(cmd.Context(), accountID, bindingID, assignment, PrintJSON)
				default:
					return c.roles.RevokeBinding(cmd.Context(), accountID, bindingID, PrintJSON)
				}
			}),
		}
		cmd.Flags().StringVar(&accountID, "account-id", "", "The member or service account ID")
		cmd.MarkFlagRequired("account-id")
		if action == "replace" || action == "revoke" {
			cmd.Flags().StringVar(&bindingID, "binding-id", "", "The single binding ID to change")
			cmd.MarkFlagRequired("binding-id")
		}
		if action == "grant" || action == "replace" {
			cmd.Flags().StringVar(&roleID, "role-id", "", "The native role definition ID (see nuon roles catalog)")
			cmd.Flags().StringVar(&scopeKind, "scope-kind", "", "The scope kind supported by the role, such as org, app, or install")
			cmd.Flags().StringVar(&scopeID, "scope-id", "", "The app or install ID, or the current org ID for org scope. Use * to cover every resource of that kind in the org, including ones created later")
			cmd.MarkFlagRequired("role-id")
			cmd.MarkFlagRequired("scope-kind")
			cmd.MarkFlagRequired("scope-id")
		}
		bindingsCmd.AddCommand(cmd)
	}
	return bindingsCmd
}
