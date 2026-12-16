package cmd

import (
	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/cli/internal/services/roles"
)

type roleScopeFlags struct {
	role   string
	roleID string
	scope  roles.ScopeInput
}

func (f *roleScopeFlags) bind(cmd *cobra.Command, requireRole, requireScope bool, extraExclusive ...string) {
	cmd.Flags().StringVar(&f.role, "role", "", "Standard Nuon role key (see `nuon roles list`), such as app_editor")
	cmd.Flags().StringVar(&f.roleID, "role-id", "", "Role definition ID for the current org (see `nuon roles get <role>`)")
	roleGroup := append([]string{"role", "role-id"}, extraExclusive...)
	cmd.MarkFlagsMutuallyExclusive(roleGroup...)
	if requireRole {
		cmd.MarkFlagsOneRequired(roleGroup...)
	}

	cmd.Flags().BoolVar(&f.scope.Org, "org", false, "Grant access at the current org scope")
	cmd.Flags().StringVar(&f.scope.AppID, "app-id", "", "Grant access to a specific app ID")
	cmd.Flags().StringVar(&f.scope.InstallID, "install-id", "", "Grant access to a specific install ID")
	cmd.Flags().BoolVar(&f.scope.AllApps, "all-apps", false, "Grant access to all current and future apps in the org")
	cmd.Flags().BoolVar(&f.scope.AllInstalls, "all-installs", false, "Grant access to all current and future installs in the org")
	cmd.Flags().StringVar(&f.scope.ScopeKind, "scope-kind", "", "Explicit scope kind (org, app, or install)")
	cmd.Flags().StringVar(&f.scope.ScopeID, "scope-id", "", "Explicit scope ID, or * for all resources of that kind")
	if requireScope {
		cmd.MarkFlagsOneRequired("org", "app-id", "install-id", "all-apps", "all-installs", "scope-kind")
	}
}

func (f *roleScopeFlags) scopeInput(cmd *cobra.Command) roles.ScopeInput {
	s := f.scope
	flags := cmd.Flags()
	s.AppIDSet = flags.Changed("app-id")
	s.InstallIDSet = flags.Changed("install-id")
	s.ScopeKindSet = flags.Changed("scope-kind")
	s.ScopeIDSet = flags.Changed("scope-id")
	return s
}

func (c *cli) rolesCmd() *cobra.Command {
	rolesCmd := &cobra.Command{
		Use:               "roles",
		Short:             "Discover Nuon roles and manage scoped account bindings",
		PersistentPreRunE: c.persistentPreRunE,
		GroupID:           AdditionalGroup.ID,
	}

	var includeAll bool
	listCmd := &cobra.Command{
		Use:         "list",
		Aliases:     []string{"ls"},
		Short:       "List standard Nuon roles and their supported scopes",
		Annotations: outputsAnnotation(OutputTable, OutputJSON, OutputAgent),
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.roles.ListRoles(cmd.Context(), includeAll, PrintJSON)
		}),
	}
	listCmd.Flags().BoolVar(&includeAll, "all", false, "Include workload-only roles")
	rolesCmd.AddCommand(listCmd)

	getCmd := &cobra.Command{
		Use:         "get <role>",
		Short:       "Inspect a Nuon role's scopes and permissions",
		Long:        "Inspect a Nuon role by its standard key (such as app_editor) or org-specific role ID.",
		Args:        cobra.ExactArgs(1),
		Annotations: outputsAnnotation(OutputTable, OutputJSON, OutputAgent),
		Run: c.wrapCmd(func(cmd *cobra.Command, args []string) error {
			return c.roles.GetRole(cmd.Context(), args[0], PrintJSON)
		}),
	}
	rolesCmd.AddCommand(getCmd)

	rolesCmd.AddCommand(&cobra.Command{
		Use:         "catalog",
		Short:       "List all role definitions, scope kinds, and workload eligibility",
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
		var accountID, bindingID string
		var target roleScopeFlags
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
				switch action {
				case "list":
					return c.roles.ListBindings(cmd.Context(), accountID, PrintJSON)
				case "grant":
					return c.roles.GrantBinding(cmd.Context(), accountID, target.role, target.roleID, target.scopeInput(cmd), PrintJSON)
				case "replace":
					return c.roles.ReplaceBinding(cmd.Context(), accountID, bindingID, target.role, target.roleID, target.scopeInput(cmd), PrintJSON)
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
			target.bind(cmd, true, true)
		}
		bindingsCmd.AddCommand(cmd)
	}
	return bindingsCmd
}
