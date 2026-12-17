package cmd

import (
	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/cli/internal/config"
)

func (c *cli) accessCmd() *cobra.Command {
	accessCmd := &cobra.Command{
		Use:               "access",
		Short:             "Inspect and manage account access in the current org",
		Long:              "Inspect, grant, replace, revoke, or atomically set editable Nuon role bindings for a member or service account.\n\nFind a member's account ID with `nuon orgs list-members --search <email>`, or a service account's with `nuon service-accounts list`.",
		PersistentPreRunE: c.persistentPreRunE,
		GroupID:           AdditionalGroup.ID,
	}
	c.addAccessCommands(accessCmd, false)
	return accessCmd
}

func (c *cli) addAccessCommands(parent *cobra.Command, includeList bool) {
	if includeList {
		var accountID string
		listCmd := &cobra.Command{
			Use:         "list",
			Short:       "List all bindings for an account in the current org",
			Args:        cobra.NoArgs,
			Annotations: outputsAnnotation(OutputTable, OutputJSON, OutputAgent),
			Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
				return c.roles.ListBindings(cmd.Context(), accountID, PrintJSON)
			}),
		}
		listCmd.Flags().StringVar(&accountID, "account-id", "", "The member or service account ID")
		listCmd.MarkFlagRequired("account-id")
		config.MarkFlagExplicit(listCmd, "account-id")
		parent.AddCommand(listCmd)
	}

	var getAccountID string
	getCmd := &cobra.Command{
		Use:         "get",
		Short:       "Inspect editable and protected access for an account",
		Long:        "Inspect an account's editable and protected bindings. With --output json, exports a versioned access file you can edit and apply with `set --file`.",
		Args:        cobra.NoArgs,
		Annotations: outputsAnnotation(OutputTable, OutputJSON, OutputAgent),
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.roles.GetAccess(cmd.Context(), getAccountID, PrintJSON)
		}),
	}
	getCmd.Flags().StringVar(&getAccountID, "account-id", "", "The member or service account ID")
	getCmd.MarkFlagRequired("account-id")
	config.MarkFlagExplicit(getCmd, "account-id")
	parent.AddCommand(getCmd)

	for _, action := range []string{"grant", "replace", "revoke"} {
		var accountID, bindingID string
		var target roleScopeFlags
		cmd := &cobra.Command{
			Use: action,
			Short: map[string]string{
				"grant":   "Grant one scoped role binding to an account",
				"replace": "Replace one editable binding while preserving all other bindings",
				"revoke":  "Revoke one editable binding while preserving all other bindings",
			}[action],
			Args:        cobra.NoArgs,
			Annotations: outputsAnnotation(OutputTable, OutputJSON, OutputAgent),
			Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
				switch action {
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
			cmd.Flags().StringVar(&bindingID, "binding-id", "", "The single editable binding ID to change")
			cmd.MarkFlagRequired("binding-id")
		}
		config.MarkFlagExplicit(cmd, "account-id", "binding-id")
		if action == "grant" || action == "replace" {
			target.bind(cmd, true, true)
		}
		parent.AddCommand(cmd)
	}

	var setAccountID, filePath string
	var yes bool
	setCmd := &cobra.Command{
		Use:         "set",
		Short:       "Replace an account's complete editable binding set from a versioned JSON file",
		Long:        "Atomically replace an account's editable bindings using a versioned JSON file exported by `nuon access get --account-id <id> --output json`. Conflicts stop the write so you can reload and review changes.",
		Args:        cobra.NoArgs,
		Annotations: outputsAnnotation(OutputTable, OutputJSON, OutputAgent),
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			return c.roles.SetAccessFromFile(cmd.Context(), setAccountID, filePath, yes, PrintJSON)
		}),
	}
	setCmd.Flags().StringVar(&setAccountID, "account-id", "", "The member or service account ID")
	setCmd.MarkFlagRequired("account-id")
	setCmd.Flags().StringVar(&filePath, "file", "", "Path to the versioned access JSON file")
	setCmd.MarkFlagRequired("file")
	setCmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip the confirmation prompt (required in non-interactive, JSON, or agent mode; does not bypass version checks)")
	config.MarkFlagExplicit(setCmd, "account-id", "file", "yes")
	parent.AddCommand(setCmd)
}
