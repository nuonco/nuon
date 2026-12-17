package cmd

import (
	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/cli/internal/config"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
)

func (c *cli) serviceAccountsCmd() *cobra.Command {
	var (
		id             string
		name           string
		role           string
		createTarget   roleScopeFlags
		bindingsFile   string
		offset         int
		limit          int
		includeRunners bool
		includeStacks  bool
		duration       string
		invalidate     bool
		tokenID        string
		search         string
	)

	serviceAccountsCmd := &cobra.Command{
		Use:               "service-accounts",
		Short:             "Manage machine users for the current org",
		Long:              "Create, list, update, and delete service accounts (machine users) and their API tokens for the current org",
		Aliases:           []string{"service-account", "sa"},
		PersistentPreRunE: c.persistentPreRunE,
		GroupID:           AdditionalGroup.ID,
	}

	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List service accounts for the current org",
		Long:    "List service accounts in the current org and their assigned role bindings. Run `nuon access get --account-id <id>` to inspect binding validity and protected access.",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.serviceAccounts
			return svc.ListServiceAccounts(cmd.Context(), includeRunners, includeStacks, offset, limit, PrintJSON)
		}),
	}
	listCmd.Flags().IntVarP(&offset, "offset", "o", 0, "The offset of results to return")
	listCmd.Flags().IntVarP(&limit, "limit", "l", 20, "The limit of results to return")
	listCmd.Flags().BoolVar(&includeRunners, "include-runners", false, "Include service accounts with the runner role (excluded by default)")
	listCmd.Flags().BoolVar(&includeStacks, "include-stacks", false, "Include service accounts with the stack role (excluded by default)")
	serviceAccountsCmd.AddCommand(listCmd)

	createCmd := &cobra.Command{
		Use:         "create",
		Short:       "Create a service account for the current org",
		Long:        "Create a service account with a scoped Nuon role (--role or --role-id with a scope flag) or multiple assignments via --bindings-file.\n\nCompatibility: omitting scope flags with --role accepts org-wide presets (org_admin or org_read_only).",
		Annotations: outputsAnnotation(OutputTable, OutputJSON, OutputAgent),
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.serviceAccounts
			scope := createTarget.scopeInput(cmd)
			if cmd.Flags().Changed("bindings-file") {
				if scope.Any() {
					return ui.PrintError(&ui.CLIUserError{Msg: "--bindings-file cannot be combined with scope flags"})
				}
				return svc.CreateScopedServiceAccount(cmd.Context(), name, bindingsFile, PrintJSON)
			}
			if scope.Any() || createTarget.roleID != "" {
				return svc.CreateScopedServiceAccountWithBinding(cmd.Context(), name, createTarget.role, createTarget.roleID, scope, PrintJSON)
			}
			return svc.CreateServiceAccount(cmd.Context(), name, createTarget.role, PrintJSON)
		}),
	}
	createCmd.Flags().StringVarP(&name, "name", "n", "", "A human-friendly name for the service account")
	createCmd.MarkFlagRequired("name")
	createCmd.Flags().StringVar(&bindingsFile, "bindings-file", "", "Path to a JSON array of scoped role assignments")
	config.MarkFlagExplicit(createCmd, "bindings-file")
	createTarget.bind(createCmd, true, false, "bindings-file")
	serviceAccountsCmd.AddCommand(createCmd)

	updateNameCmd := &cobra.Command{
		Use:   "update-name",
		Short: "Update the name of a service account",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.serviceAccounts
			return svc.UpdateServiceAccountName(cmd.Context(), id, name, PrintJSON)
		}),
	}
	updateNameCmd.Flags().StringVar(&id, "id", "", "The ID of the service account")
	updateNameCmd.MarkFlagRequired("id")
	updateNameCmd.Flags().StringVarP(&name, "name", "n", "", "The new name for the service account")
	updateNameCmd.MarkFlagRequired("name")
	serviceAccountsCmd.AddCommand(updateNameCmd)

	updateRoleCmd := &cobra.Command{
		Use:   "update-role",
		Short: "Change a service account's org-wide preset",
		Long:  "Set a service account's org-wide preset to org_admin or org_read_only without changing its app or install bindings. For scoped roles or full access edits, use `nuon access`. Requires Org Admin.",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.serviceAccounts
			return svc.UpdateServiceAccountRole(cmd.Context(), id, role, PrintJSON)
		}),
	}
	updateRoleCmd.Flags().StringVar(&id, "id", "", "The ID of the service account")
	updateRoleCmd.MarkFlagRequired("id")
	updateRoleCmd.Flags().StringVar(&role, "role", "", "The org-wide preset to set (org_admin or org_read_only)")
	updateRoleCmd.MarkFlagRequired("role")
	config.MarkFlagExplicit(updateRoleCmd, "id", "role")
	serviceAccountsCmd.AddCommand(updateRoleCmd)

	deleteCmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete a service account for the current org",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.serviceAccounts
			return svc.DeleteServiceAccount(cmd.Context(), id, PrintJSON)
		}),
	}
	deleteCmd.Flags().StringVar(&id, "id", "", "The ID of the service account to delete")
	deleteCmd.MarkFlagRequired("id")
	serviceAccountsCmd.AddCommand(deleteCmd)

	tokensCmd := &cobra.Command{
		Use:               "tokens",
		Short:             "Manage API tokens for service accounts",
		PersistentPreRunE: c.persistentPreRunE,
	}

	createTokenCmd := &cobra.Command{
		Use:   "create",
		Short: "Create an API token for a service account",
		Long:  "Create an API token for a service account. The token is only shown once.",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.serviceAccounts
			return svc.CreateToken(cmd.Context(), id, name, duration, invalidate, PrintJSON)
		}),
	}
	createTokenCmd.Flags().StringVar(&id, "id", "", "The ID of the service account")
	createTokenCmd.MarkFlagRequired("id")
	createTokenCmd.Flags().StringVarP(&name, "name", "n", "", "A human-friendly name to identify the token")
	createTokenCmd.Flags().StringVar(&duration, "duration", "8760h", "How long the token is valid (Go duration, e.g. 720h)")
	createTokenCmd.Flags().BoolVar(&invalidate, "invalidate", false, "Invalidate the service account's existing tokens before creating the new one")
	tokensCmd.AddCommand(createTokenCmd)

	listTokensCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List API tokens for service accounts",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.serviceAccounts
			return svc.ListTokens(cmd.Context(), id, search, offset, limit, PrintJSON)
		}),
	}
	listTokensCmd.Flags().StringVar(&id, "id", "", "Only list tokens for this service account")
	listTokensCmd.Flags().StringVar(&search, "search", "", "Search tokens by name or ID")
	listTokensCmd.Flags().IntVarP(&offset, "offset", "o", 0, "The offset of results to return")
	listTokensCmd.Flags().IntVarP(&limit, "limit", "l", 20, "The limit of results to return")
	tokensCmd.AddCommand(listTokensCmd)

	deleteTokensCmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete a service account API token",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.serviceAccounts
			return svc.DeleteToken(cmd.Context(), tokenID, PrintJSON)
		}),
	}
	deleteTokensCmd.Flags().StringVar(&tokenID, "token-id", "", "The ID of the token to delete")
	deleteTokensCmd.MarkFlagRequired("token-id")
	tokensCmd.AddCommand(deleteTokensCmd)

	serviceAccountsCmd.AddCommand(tokensCmd)

	return serviceAccountsCmd
}
