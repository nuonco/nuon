package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/cli/internal/config"
	"github.com/nuonco/nuon/bins/cli/internal/services/orgs"
	"github.com/nuonco/nuon/bins/cli/internal/ui"
	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

func (c *cli) orgsCmd() *cobra.Command {
	var (
		id           string
		name         string
		sandbox      bool
		offset       int
		limit        int
		search       string
		email        string
		noSelect     bool
		connectionID string
		userID       string
		role         string
		inviteTarget roleScopeFlags
	)

	orgsCmd := &cobra.Command{
		Use:               "orgs",
		Short:             "Manage your organizations",
		Aliases:           []string{"a"},
		PersistentPreRunE: c.persistentPreRunE,
		GroupID:           AdditionalGroup.ID,
	}

	getCmd := &cobra.Command{
		Use:   "get",
		Short: "Get current org",
		Long:  "Get the org you are currently authenticated with",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.Current(cmd.Context(), PrintJSON)
		}),
	}
	orgsCmd.AddCommand(getCmd)

	currentCmd := &cobra.Command{
		Use:   "current",
		Short: "Get current org (deprecated)",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			printDeprecatedCommandWarning(cmd, "Use `nuon orgs get` instead")

			svc := c.orgs
			return svc.Current(cmd.Context(), PrintJSON)
		}),
	}
	currentCmd.Hidden = true
	orgsCmd.AddCommand(currentCmd)

	orgsCmd.AddCommand(c.apiTokensCmd())
	orgsCmd.AddCommand(c.oidcTrustPoliciesCmd())

	deprecatedAPITokenCmd := &cobra.Command{
		Use:    "api-token",
		Short:  "Get api token (deprecated)",
		Long:   "Get api token that is active for current org",
		Hidden: true,
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			printDeprecatedCommandWarning(cmd, "Use `nuon service-accounts tokens` instead")

			svc := c.orgs
			return svc.APIToken(cmd.Context(), PrintJSON)
		}),
	}
	orgsCmd.AddCommand(deprecatedAPITokenCmd)

	idCmd := &cobra.Command{
		Use:   "id",
		Short: "Get current org id",
		Long:  "Get id for current org",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.ID(cmd.Context(), PrintJSON)
		}),
	}
	orgsCmd.AddCommand(idCmd)

	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List orgs",
		Long:    "List all your orgs",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.List(cmd.Context(), offset, limit, search, PrintJSON)
		}),
	}
	listCmd.Flags().IntVarP(&offset, "offset", "o", 0, "Offset for pagination")
	listCmd.Flags().IntVarP(&limit, "limit", "l", 20, "Limit for pagination")
	listCmd.Flags().StringVar(&search, "search", "", "Search orgs by name")
	orgsCmd.AddCommand(listCmd)

	listVCSConnections := &cobra.Command{
		Use:   "list-vcs-connections",
		Short: "List VCS connections",
		Long:  "List all connected GitHub accounts",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.VCSConnections(cmd.Context(), offset, limit, PrintJSON)
		}),
	}
	listVCSConnections.Flags().IntVarP(&offset, "offset", "o", 0, "Offset for pagination")
	listVCSConnections.Flags().IntVarP(&limit, "limit", "l", 20, "Limit for pagination")
	orgsCmd.AddCommand(listVCSConnections)

	deleteVCSConnectionCmd := &cobra.Command{
		Use:   "delete-vcs-connection",
		Short: "Delete VCS Connection",
		Long:  "Delete a VCS connection from your Nuon org",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.DeleteVCSConnection(cmd.Context(), connectionID, PrintJSON)
		}),
	}
	deleteVCSConnectionCmd.MarkFlagRequired("org-id")
	deleteVCSConnectionCmd.Flags().StringVar(&connectionID, "connection-id", "", "The VCS Connection ID you want to remove")
	deleteVCSConnectionCmd.MarkFlagRequired("connection-id")
	orgsCmd.AddCommand(deleteVCSConnectionCmd)

	connectGithubCmd := &cobra.Command{
		Use:   "connect-github",
		Short: "Connect GitHub account",
		Long:  "Connect GitHub account to your Nuon org",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.ConnectGithub(cmd.Context())
		}),
	}
	connectGithubCmd.MarkFlagRequired("org-id")
	orgsCmd.AddCommand(connectGithubCmd)

	createCmd := &cobra.Command{
		Use:   "create",
		Short: "Create new org",
		Long:  "Create a new org and set it as the current org",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.Create(cmd.Context(), name, sandbox, noSelect, PrintJSON)
		}),
	}
	createCmd.Flags().StringVarP(&name, "name", "n", "", "The name of your new org")
	createCmd.MarkFlagRequired("name")
	createCmd.Flags().BoolVar(&sandbox, "sandbox-mode", false, "Create org in sandbox mode")
	createCmd.Flags().BoolVar(&noSelect, "no-select", false, "Do not automatically set the new org as the current org")
	orgsCmd.AddCommand(createCmd)

	selectOrgCmd := &cobra.Command{
		Use:         "select",
		Short:       "Select your current org",
		Long:        "Select your current org from a list or by org ID",
		Annotations: tuiAnnotation(TUIContextual),
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.Select(cmd.Context(), id, offset, limit, PrintJSON)
		}),
	}
	selectOrgCmd.Flags().StringVar(&id, "org", "", "The ID of the org you want to use")
	selectOrgCmd.Flags().IntVarP(&offset, "offset", "o", 0, "Offset for pagination")
	selectOrgCmd.Flags().IntVarP(&limit, "limit", "l", 50, "Limit for pagination")
	orgsCmd.AddCommand(selectOrgCmd)

	deselectOrgCmd := &cobra.Command{
		Use:   "deselect",
		Short: "Deselect your current org",
		Long:  "Deselect your current org",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.Deselect(cmd.Context())
		}),
	}
	orgsCmd.AddCommand(deselectOrgCmd)

	orgsCmd.AddCommand(&cobra.Command{
		Use:   "print-config",
		Short: "Print the current cli config",
		Long:  "Print the current cli config being used",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.PrintConfig(PrintJSON)
		}),
	})

	createInviteCmd := &cobra.Command{
		Use:   "invite",
		Short: "Invite a user to org",
		Long:  "Invite a user by email with a Nuon role (--role or --role-id) and a scope flag (--org, --app-id, --install-id, --all-apps, or --all-installs).\n\nCompatibility: omitting scope flags accepts org-wide presets (org_admin or org_read_only; default org_admin).",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			scope := inviteTarget.scopeInput(cmd)
			roleChanged := cmd.Flags().Changed("role")
			roleIDChanged := cmd.Flags().Changed("role-id")
			if roleChanged && strings.TrimSpace(inviteTarget.role) == "" {
				return ui.PrintError(&ui.CLIUserError{Msg: "--role cannot be empty"})
			}
			if roleIDChanged && strings.TrimSpace(inviteTarget.roleID) == "" {
				return ui.PrintError(&ui.CLIUserError{Msg: "--role-id cannot be empty"})
			}
			if !roleChanged && !roleIDChanged && !scope.Any() && hasAmbientInviteRole(c.cfg) {
				return ui.PrintError(&ui.CLIUserError{Msg: "orgs invite ignores ambient role configuration (NUON_ROLE, NUON_ROLE_ID, or config); pass --role or --role-id explicitly"})
			}
			svc := c.orgs
			return svc.CreateInvite(cmd.Context(), email, inviteTarget.role, inviteTarget.roleID, scope, PrintJSON)
		}),
	}
	createInviteCmd.Flags().StringVarP(&email, "email", "e", "", "Email of user to invite")
	inviteTarget.bind(createInviteCmd, false, false)
	orgsCmd.AddCommand(createInviteCmd)

	updateUserRoleCmd := &cobra.Command{
		Use:   "update-user-role",
		Short: "Change an org member's org-wide preset",
		Long:  "Set an org member's org-wide preset to org_admin or org_read_only without changing their app or install bindings. Find the member's account ID with `nuon orgs list-members`. For scoped roles or full access edits, use `nuon access`. Requires Org Admin.",
		Args:  cobra.NoArgs,
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.UpdateUserRole(cmd.Context(), userID, role, PrintJSON)
		}),
	}
	updateUserRoleCmd.Flags().StringVar(&userID, "account-id", "", "The member's account ID (see `nuon orgs list-members`)")
	updateUserRoleCmd.Flags().StringVar(&userID, "user-id", "", "Deprecated alias for --account-id")
	_ = updateUserRoleCmd.Flags().MarkDeprecated("user-id", "use --account-id instead")
	updateUserRoleCmd.MarkFlagsMutuallyExclusive("account-id", "user-id")
	updateUserRoleCmd.MarkFlagsOneRequired("account-id", "user-id")
	updateUserRoleCmd.Flags().StringVar(&role, "role", "", "The org-wide preset to set (org_admin or org_read_only)")
	updateUserRoleCmd.MarkFlagRequired("role")
	config.MarkFlagExplicit(updateUserRoleCmd, "account-id", "user-id", "role")
	orgsCmd.AddCommand(updateUserRoleCmd)

	var (
		memberOffset int
		memberLimit  int
		memberSearch string
	)
	listMembersCmd := &cobra.Command{
		Use:         "list-members",
		Short:       "List members and pending invites for the current org",
		Long:        "List active members and pending invites in the current org, including each member's account ID and assigned role bindings. Run `nuon access get --account-id <id>` to inspect binding validity and protected access.",
		Args:        cobra.NoArgs,
		Annotations: outputsAnnotation(OutputTable, OutputJSON, OutputAgent),
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.ListMembers(cmd.Context(), memberOffset, memberLimit, memberSearch, PrintJSON)
		}),
	}
	listMembersCmd.Flags().IntVarP(&memberOffset, "offset", "o", 0, "Offset for pagination")
	listMembersCmd.Flags().IntVarP(&memberLimit, "limit", "l", 20, "Maximum members to return")
	listMembersCmd.Flags().StringVar(&memberSearch, "search", "", "Search members by email or name")
	orgsCmd.AddCommand(listMembersCmd)

	listInvitesCmd := &cobra.Command{
		Use:         "list-invites",
		Short:       "List all org invites",
		Long:        "List all org invites and their assigned role bindings",
		Annotations: outputsAnnotation(OutputTable, OutputJSON, OutputAgent),
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.ListInvites(cmd.Context(), offset, limit, PrintJSON)
		}),
	}
	listInvitesCmd.Flags().IntVarP(&offset, "offset", "o", 0, "Offset for pagination")
	listInvitesCmd.Flags().IntVarP(&limit, "limit", "l", 20, "Maximum invites to return")
	orgsCmd.AddCommand(listInvitesCmd)

	orgsCmd.AddCommand(c.orgWebhooksCmd())
	orgsCmd.AddCommand(c.orgSlackCmd())

	return orgsCmd
}

func (c *cli) apiTokensCmd() *cobra.Command {
	var (
		name     string
		duration string
		role     string
		personal bool
		tokenID  string
	)

	apiTokensCmd := &cobra.Command{
		Use:               "api-tokens",
		Short:             "Manage static API tokens (deprecated)",
		Long:              "Create, list, and delete static API tokens. Deprecated: use `nuon service-accounts` and `nuon service-accounts tokens` instead.",
		Hidden:            true,
		PersistentPreRunE: c.persistentPreRunE,
	}

	createCmd := &cobra.Command{
		Use:   "create",
		Short: "Create a static API token (deprecated)",
		Long:  "Create a static API token backed by a dedicated service account with the given role. The token is only shown once. Deprecated: use `nuon service-accounts create` and `nuon service-accounts tokens create` instead. The --personal flag is also deprecated: personal tokens carry all of your access.",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			if personal {
				printDeprecatedCommandWarning(cmd, "Personal tokens are deprecated because they carry all of your access; use `nuon service-accounts create` and `nuon service-accounts tokens create` instead")
			} else {
				printDeprecatedCommandWarning(cmd, "Use `nuon service-accounts create --name <name> --role <role>`, then `nuon service-accounts tokens create --id <account-id>` instead")
			}

			svc := c.orgs
			return svc.CreateStaticToken(cmd.Context(), name, duration, role, personal, PrintJSON)
		}),
	}
	createCmd.Flags().StringVarP(&name, "name", "n", "", "A human-friendly name to identify the token")
	createCmd.MarkFlagRequired("name")
	createCmd.Flags().StringVar(&duration, "duration", "8760h", "How long the token is valid (Go duration, e.g. 720h)")
	createCmd.Flags().StringVar(&role, "role", "org_read_only", "The org preset granted to the token (org_admin or org_read_only)")
	createCmd.Flags().BoolVar(&personal, "personal", false, "(deprecated) Issue the token against your own account instead of a dedicated service account")
	apiTokensCmd.AddCommand(createCmd)

	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List static API tokens (deprecated)",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			printDeprecatedCommandWarning(cmd, "Use `nuon service-accounts tokens list` instead")

			svc := c.orgs
			return svc.ListStaticTokens(cmd.Context(), PrintJSON)
		}),
	}
	apiTokensCmd.AddCommand(listCmd)

	deleteCmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete a static API token (deprecated)",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			printDeprecatedCommandWarning(cmd, "Use `nuon service-accounts tokens delete --token-id <token-id>` instead")

			svc := c.orgs
			return svc.DeleteStaticToken(cmd.Context(), tokenID, PrintJSON)
		}),
	}
	deleteCmd.Flags().StringVar(&tokenID, "id", "", "The ID of the token to delete")
	deleteCmd.MarkFlagRequired("id")
	apiTokensCmd.AddCommand(deleteCmd)

	return apiTokensCmd
}

func (c *cli) oidcTrustPoliciesCmd() *cobra.Command {
	trustPoliciesCmd := &cobra.Command{
		Use:               "oidc-trust-policies",
		Short:             "Manage OIDC workload identity trust policies for the current org",
		Long:              "OIDC trust policies let CI workloads (e.g. GitHub Actions) exchange their OIDC ID tokens for short-lived Nuon API tokens via `nuon auth exchange-token`, with no stored secrets",
		PersistentPreRunE: c.persistentPreRunE,
	}

	var (
		name     string
		issuer   string
		audience string
		role     string
		ttl      int64
		claims   []string
		policyID string
	)

	createCmd := &cobra.Command{
		Use:   "create",
		Short: "Create an OIDC trust policy for the current org",
		Long: `Create an OIDC trust policy. Tokens whose issuer, audience, and claims match the
policy can be exchanged for Nuon API tokens with the policy's role.

Claim patterns are exact strings, or globs where '*' does not cross ':' segments. A --claim
condition on "sub" is required.

Example (GitHub Actions, main branch of acme/app only):

  nuon orgs oidc-trust-policies create \
    --name gh-actions-main \
    --issuer https://token.actions.githubusercontent.com \
    --audience https://api.nuon.co \
    --claim "sub=repo:acme/app:ref:refs/heads/main"`,
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			conditions, err := orgs.ParseClaimConditions(claims)
			if err != nil {
				return err
			}
			svc := c.orgs
			return svc.CreateOIDCTrustPolicy(cmd.Context(), name, issuer, audience, role, ttl, conditions, PrintJSON)
		}),
	}
	createCmd.Flags().StringVarP(&name, "name", "n", "", "A human-friendly name to identify the policy")
	createCmd.MarkFlagRequired("name")
	createCmd.Flags().StringVar(&issuer, "issuer", "", "The OIDC issuer URL (exact `iss` claim value)")
	createCmd.MarkFlagRequired("issuer")
	createCmd.Flags().StringVar(&audience, "audience", "", "The expected `aud` claim value")
	createCmd.MarkFlagRequired("audience")
	createCmd.Flags().StringArrayVar(&claims, "claim", nil, "A claim condition as claim=pattern (repeatable; a sub condition is required)")
	createCmd.MarkFlagRequired("claim")
	createCmd.Flags().StringVar(&role, "role", "org_read_only", "The org-wide preset granted to exchanged tokens (org_admin or org_read_only; scoped roles are not yet supported for OIDC trust policies)")
	createCmd.Flags().Int64Var(&ttl, "ttl", 0, "Lifetime of exchanged tokens in seconds (default 3600, max 86400)")
	trustPoliciesCmd.AddCommand(createCmd)

	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List OIDC trust policies for the current org",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.ListOIDCTrustPolicies(cmd.Context(), PrintJSON)
		}),
	}
	trustPoliciesCmd.AddCommand(listCmd)

	getCmd := &cobra.Command{
		Use:   "get",
		Short: "Get an OIDC trust policy",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.GetOIDCTrustPolicy(cmd.Context(), policyID, PrintJSON)
		}),
	}
	getCmd.Flags().StringVar(&policyID, "id", "", "The ID of the policy")
	getCmd.MarkFlagRequired("id")
	trustPoliciesCmd.AddCommand(getCmd)

	var (
		updateName     string
		updateIssuer   string
		updateAudience string
		updateRole     string
		updateTTL      int64
		updateClaims   []string
		enable         bool
		disable        bool
	)
	updateCmd := &cobra.Command{
		Use:   "update",
		Short: "Update an OIDC trust policy",
		Long:  "Update an OIDC trust policy. Only the provided flags are changed; --claim replaces all existing claim conditions.",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			if enable && disable {
				return fmt.Errorf("--enable and --disable are mutually exclusive")
			}

			conditions, err := orgs.ParseClaimConditions(updateClaims)
			if err != nil {
				return err
			}

			req := &models.ServiceUpdateOIDCTrustPolicyRequest{
				Name:                 updateName,
				IssuerURL:            updateIssuer,
				Audience:             updateAudience,
				ClaimConditions:      conditions,
				Role:                 updateRole,
				TokenDurationSeconds: updateTTL,
			}
			if enable || disable {
				req.Enabled = &enable
			}

			svc := c.orgs
			return svc.UpdateOIDCTrustPolicy(cmd.Context(), policyID, req, PrintJSON)
		}),
	}
	updateCmd.Flags().StringVar(&policyID, "id", "", "The ID of the policy")
	updateCmd.MarkFlagRequired("id")
	updateCmd.Flags().StringVar(&updateName, "name", "", "A new name for the policy")
	updateCmd.Flags().StringVar(&updateIssuer, "issuer", "", "A new OIDC issuer URL")
	updateCmd.Flags().StringVar(&updateAudience, "audience", "", "A new expected `aud` claim value")
	updateCmd.Flags().StringArrayVar(&updateClaims, "claim", nil, "Replacement claim conditions as claim=pattern (repeatable)")
	updateCmd.Flags().StringVar(&updateRole, "role", "", "New org-wide preset for exchanged tokens (org_admin or org_read_only; also updates the policy's service account)")
	updateCmd.Flags().Int64Var(&updateTTL, "ttl", 0, "A new lifetime for exchanged tokens in seconds")
	updateCmd.Flags().BoolVar(&enable, "enable", false, "Enable the policy")
	updateCmd.Flags().BoolVar(&disable, "disable", false, "Disable the policy")
	trustPoliciesCmd.AddCommand(updateCmd)

	deleteCmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete an OIDC trust policy",
		Long:  "Delete an OIDC trust policy and its service account. Tokens already exchanged under the policy stop working immediately.",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.DeleteOIDCTrustPolicy(cmd.Context(), policyID, PrintJSON)
		}),
	}
	deleteCmd.Flags().StringVar(&policyID, "id", "", "The ID of the policy to delete")
	deleteCmd.MarkFlagRequired("id")
	trustPoliciesCmd.AddCommand(deleteCmd)

	return trustPoliciesCmd
}

// subscriptionJSONHelp documents the shape accepted by --subscription-json
// and --subscription-file. The unified payload combines the events filter
// (interests) and the optional scope predicate (match) into a single
// committable artifact. Mirrors:
//   - services/ctl-api/internal/pkg/interests/types.go (SubOps map + Outcome constants)
//   - pkg/labels/match.go (SubscriptionMatch / TargetMatch / Selector)
//   - the "Filtering events with interests" + "Scoping deliveries" sections
//     of docs/guides/webhooks.mdx
//
// Update all four in lockstep.
const subscriptionJSONHelp = `SUBSCRIPTION JSON SHAPE

  Top-level keys (both optional):
    interests  events filter — which events fire for this subscription
    match      scope predicate — which entities are in scope (omit for
               org-wide / every entity)

  The create/update semantics of omitted flags differ per command — see the
  command's own help above this section.

INTERESTS

  Top-level keys (one of):
    all_events: bool             subscribe to every supported event
    resources:  map<kind, cfg>   per-resource opt-in (omit kinds you don't want)

  Resource kinds and the ops they support:
    installs                provision, deprovision, reprovision, label_added, app_branch_changed
    components              deploy, teardown
    sandboxes               provision, reprovision, deprovision
    install_configurations  inputs, secrets
    runners                 provision, reprovision, inactive, unhealthy
    actions                 run

  Note: to subscribe to drift, use "drift_detected" (below) — it fires only when
  drift is actually found, not on every clean scan.

  Per-resource cfg fields (all optional):
    ops                 list of sub-ops; empty/omitted = every sub-op
    outcome             "all" (default) | "completion" | "failures" | "none"
                        ("none" mutes lifecycle for this resource — combine
                        with drift_detected / approval_requests /
                        approval_responses for drift-only or approvals-only
                        subscriptions)
    approval_requests   bool, deliver workflow-step approval requests
                        (independent of outcome)
    approval_responses  bool, deliver workflow-step approval responses
                        (independent of outcome)
    drift_detected      bool, deliver a notification ONLY when drift is
                        actually detected during a drift scan (independent
                        of outcome). Only meaningful for components and
                        sandboxes.
    component_health    bool, deliver a notification when a component's live
                        health crosses into degraded or unhealthy AND when it
                        recovers (independent of outcome). An unknown verdict
                        (runner offline / stale observations) never notifies.
                        Only meaningful for components.
    install_degraded    bool, deliver a notification when the install's
                        composite health crosses into degraded or unhealthy
                        AND when it returns to healthy (independent of
                        outcome). Only meaningful for installs.

MATCH

  Top-level keys (any combination; OR across kinds):
    installs    target match for install-scoped events
    components  target match for component-scoped events
    actions     target match for action-scoped events

  Per-kind TargetMatch fields (all optional; an empty {} means "any entity
  of this kind"):
    ids       list of entity IDs (OR within the list)
    selector  label selector with:
                match_labels     {key: value} (AND across keys; value "*"
                                 means "key must exist")
                not_match_labels {key: value} exclusions — rejects entities
                                 where the key is present with that value
                                 ("*" = key exists at all). Installs without
                                 the key still match, so
                                 {"not_match_labels": {"monitor": "false"}}
                                 means "everything except monitor=false".

  Composition: the match matches an event when ANY populated kind matches.
  Within a kind, the entity matches when its ID is in ids OR the selector
  hits its labels.

EXAMPLES

  Subscribe to every supported event in the org (equivalent to omitting the
  flag entirely):
    {"interests": {"all_events": true}}

  Component deploy failures across the whole org:
    {
      "interests": {
        "resources": {
          "components": {"ops": ["deploy"], "outcome": "failures"}
        }
      }
    }

  Every event, but only for two specific installs:
    {
      "interests": {"all_events": true},
      "match":     {"installs": {"ids": ["ins_abc123", "ins_def456"]}}
    }

  Drift-only on components carrying env=prod:
    {
      "interests": {
        "resources": {
          "components": {"outcome": "none", "drift_detected": true}
        }
      },
      "match": {
        "components": {"selector": {"match_labels": {"env": "prod"}}}
      }
    }

  Per-resource baseline — terminal events plus approvals for the four most
  common resources, scoped to a label-selected install:
    {
      "interests": {
        "resources": {
          "installs":               {"outcome": "completion", "approval_requests": true, "approval_responses": true},
          "stacks":                 {"outcome": "completion"},
          "components":             {"outcome": "completion", "approval_requests": true, "approval_responses": true, "drift_detected": true},
          "sandboxes":              {"outcome": "completion", "approval_requests": true, "approval_responses": true, "drift_detected": true},
          "install_configurations": {"outcome": "completion", "approval_requests": true, "approval_responses": true}
        }
      },
      "match": {
        "installs": {"selector": {"match_labels": {"team": "platform"}}}
      }
    }
`

func (c *cli) orgWebhooksCmd() *cobra.Command {
	var (
		webhookURL    string
		webhookSecret string
		webhookID     string

		createSubscription orgs.SubscriptionFlags
		updateSubscription orgs.SubscriptionFlags
	)

	webhooksCmd := &cobra.Command{
		Use:               "webhooks",
		Short:             "Manage operation lifecycle webhooks for the current org",
		Long:              "Manage operation lifecycle webhooks delivered to your endpoints for the current org",
		PersistentPreRunE: c.persistentPreRunE,
	}

	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List webhooks for the current org",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.ListWebhooks(cmd.Context(), PrintJSON)
		}),
	}
	webhooksCmd.AddCommand(listCmd)

	createCmd := &cobra.Command{
		Use:   "create",
		Short: "Create a webhook for the current org",
		Long: `Create a webhook subscription for operation lifecycle events on the current org.

When neither --subscription-json nor --subscription-file is passed in an
interactive terminal, the CLI drops into a picker that walks you through
the same fields the dashboard's Slack subscription modal collects.

In non-interactive sessions (NUON_NO_TTY=true, CI, piped stdout) the
default is to subscribe to every supported event in the org. To narrow
events and/or scope the webhook to specific entities non-interactively,
pass either --subscription-json '<json>' or --subscription-file
path/to/subscription.json.

` + subscriptionJSONHelp,
		Annotations: tuiAnnotation(TUIContextual),
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.CreateWebhook(cmd.Context(), webhookURL, webhookSecret, createSubscription, PrintJSON)
		}),
	}
	createCmd.Flags().StringVarP(&webhookURL, "url", "u", "", "Webhook URL (must be an absolute http/https URL)")
	createCmd.MarkFlagRequired("url")
	createCmd.Flags().StringVarP(&webhookSecret, "secret", "s", "", "Optional shared secret used to sign webhook payloads (HMAC-SHA256, X-Nuon-Signature header)")
	createCmd.Flags().StringVar(&createSubscription.JSON, "subscription-json", "", "Inline JSON subscription describing interests + match (mutually exclusive with --subscription-file)")
	createCmd.Flags().StringVar(&createSubscription.File, "subscription-file", "", "Path to a JSON file containing the subscription describing interests + match (mutually exclusive with --subscription-json)")
	webhooksCmd.AddCommand(createCmd)

	updateCmd := &cobra.Command{
		Use:   "update",
		Short: "Update a webhook for the current org",
		Long: `Replace the subscription on a webhook and optionally rotate its signing secret.

The webhook URL is immutable — delete and recreate to rename. The signing
secret is preserved unless --secret <new> is passed, in which case it is
rotated to the provided value.

The subscription (interests + match) is replaced wholesale on every update.

When neither --subscription-json nor --subscription-file is passed in an
interactive terminal, the CLI drops into a picker so you can rebuild the
subscription from scratch (the previous subscription is NOT pre-loaded —
the picker starts at "all events" / "every entity").

In non-interactive sessions (NUON_NO_TTY=true, CI, piped stdout) omitting
both flags resets the webhook to the implicit default (every event in
the org, no scoping). Pass the existing subscription alongside any edits
to preserve it.

` + subscriptionJSONHelp,
		Annotations: tuiAnnotation(TUIContextual),
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.UpdateWebhook(cmd.Context(), webhookID, webhookSecret, updateSubscription, PrintJSON)
		}),
	}
	updateCmd.Flags().StringVar(&webhookID, "webhook-id", "", "The ID of the webhook to update")
	updateCmd.MarkFlagRequired("webhook-id")
	updateCmd.Flags().StringVarP(&webhookSecret, "secret", "s", "", "New signing secret. Omit to keep the existing secret unchanged")
	updateCmd.Flags().StringVar(&updateSubscription.JSON, "subscription-json", "", "Inline JSON subscription describing interests + match (mutually exclusive with --subscription-file)")
	updateCmd.Flags().StringVar(&updateSubscription.File, "subscription-file", "", "Path to a JSON file containing the subscription describing interests + match (mutually exclusive with --subscription-json)")
	webhooksCmd.AddCommand(updateCmd)

	deleteCmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete a webhook for the current org",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.DeleteWebhook(cmd.Context(), webhookID, PrintJSON)
		}),
	}
	deleteCmd.Flags().StringVar(&webhookID, "webhook-id", "", "The ID of the webhook to delete")
	deleteCmd.MarkFlagRequired("webhook-id")
	webhooksCmd.AddCommand(deleteCmd)

	return webhooksCmd
}

func (c *cli) orgSlackCmd() *cobra.Command {
	var (
		subID       string
		channelID   string
		channelName string
		orgLinkID   string

		createSubscription orgs.SubscriptionFlags
		updateSubscription orgs.SubscriptionFlags
	)

	slackCmd := &cobra.Command{
		Use:               "slack",
		Short:             "Manage Slack notifications for the current org",
		Long:              "Manage Slack channel subscriptions for the current org — the per-channel rules that decide which org events post into which Slack channel",
		PersistentPreRunE: c.persistentPreRunE,
	}

	channelSubsCmd := &cobra.Command{
		Use:               "channel-subscriptions",
		Short:             "Manage Slack channel subscriptions for the current org",
		Long:              "Manage Slack channel subscriptions for the current org. Subscriptions combine a scope (which resources match) with an events filter (which of those events post).",
		PersistentPreRunE: c.persistentPreRunE,
	}

	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List Slack channel subscriptions for the current org",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.ListChannelSubscriptions(cmd.Context(), PrintJSON)
		}),
	}
	channelSubsCmd.AddCommand(listCmd)

	createCmd := &cobra.Command{
		Use:   "create",
		Short: "Create a Slack channel subscription for the current org",
		Long: `Create a Slack channel subscription for the current org.

Requires --channel-id (the Slack channel ID, e.g. C0123ABCDEF). When
--org-link-id is omitted, the org's single linked Slack workspace is used;
with multiple linked workspaces, pass --org-link-id explicitly (see
` + "`nuon orgs slack channel-subscriptions list`" + `).

When neither --subscription-json nor --subscription-file is passed in an
interactive terminal, the CLI drops into a picker that walks you through
events and scope. In non-interactive sessions the default is every event
in the org, unscoped.

` + subscriptionJSONHelp,
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.CreateChannelSubscription(cmd.Context(), channelID, channelName, orgLinkID, createSubscription, PrintJSON)
		}),
	}
	createCmd.Flags().StringVar(&channelID, "channel-id", "", "Slack channel ID (e.g. C0123ABCDEF)")
	createCmd.MarkFlagRequired("channel-id")
	createCmd.Flags().StringVar(&channelName, "channel-name", "", "Slack channel name (display only)")
	createCmd.Flags().StringVar(&orgLinkID, "org-link-id", "", "Org link ID (omit when this org has exactly one linked Slack workspace)")
	createCmd.Flags().StringVar(&createSubscription.JSON, "subscription-json", "", "Inline JSON subscription describing interests + match (mutually exclusive with --subscription-file)")
	createCmd.Flags().StringVar(&createSubscription.File, "subscription-file", "", "Path to a JSON file containing the subscription describing interests + match (mutually exclusive with --subscription-json)")
	channelSubsCmd.AddCommand(createCmd)

	updateCmd := &cobra.Command{
		Use:   "update",
		Short: "Update a Slack channel subscription for the current org",
		Long: `Update a Slack channel subscription for the current org.

Updates are partial: keys omitted from the JSON leave the stored value
untouched (the events filter and scope are NOT replaced wholesale).
Pass "match": null to reset the scope to org-wide.

Unlike webhooks, there is no interactive picker here — the picker writes
one resource kind at a time and would destroy multi-kind matches. JSON is
the only lossless way to express a scope like "every event except installs
labeled monitor=false":

  --subscription-json '{"match": {"installs": {"selector":
    {"not_match_labels": {"monitor": "false"}}}, "components": {}, "actions": {}}}'

` + subscriptionJSONHelp,
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.UpdateChannelSubscription(cmd.Context(), subID, updateSubscription, PrintJSON)
		}),
	}
	updateCmd.Flags().StringVar(&subID, "sub-id", "", "The ID of the channel subscription to update")
	updateCmd.MarkFlagRequired("sub-id")
	updateCmd.Flags().StringVar(&updateSubscription.JSON, "subscription-json", "", "Inline JSON subscription patch describing interests + match (mutually exclusive with --subscription-file)")
	updateCmd.Flags().StringVar(&updateSubscription.File, "subscription-file", "", "Path to a JSON file containing the subscription patch (mutually exclusive with --subscription-json)")
	channelSubsCmd.AddCommand(updateCmd)

	deleteCmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete a Slack channel subscription for the current org",
		Run: c.wrapCmd(func(cmd *cobra.Command, _ []string) error {
			svc := c.orgs
			return svc.DeleteChannelSubscription(cmd.Context(), subID, PrintJSON)
		}),
	}
	deleteCmd.Flags().StringVar(&subID, "sub-id", "", "The ID of the channel subscription to delete")
	deleteCmd.MarkFlagRequired("sub-id")
	channelSubsCmd.AddCommand(deleteCmd)

	slackCmd.AddCommand(channelSubsCmd)

	return slackCmd
}

func hasAmbientInviteRole(cfg *config.Config) bool {
	if cfg == nil || cfg.Viper == nil {
		return false
	}
	return strings.TrimSpace(cfg.GetString("role")) != "" || strings.TrimSpace(cfg.GetString("role_id")) != ""
}
