package migrations

import (
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/plugins/migrations"
)

func (m *Migrations) All() []migrations.Migration {
	all := []migrations.Migration{
		{
			Name: "01-create-internal-accounts",
			Fn:   m.migration01InternalAccounts,
		},
		{
			Name: "002-drop-old-actions-run-index",
			Fn:   m.Migration002DropOldActionsRunIndex,
		},
		{
			Name: "086-runner-group-settings-backfill-groups",
			Fn:   m.Migration086RunnerGroupSettingsBackfillGroups,
		},
		{
			Name: "04",
			SQL:  `ALTER TABLE action_workflow_step_configs ALTER COLUMN command DROP NOT NULL;`,
		},
		{
			Name: "087-install-workflows-backfill-ownership",
			Fn:   m.Migration087InstallWorkflowsBackfillOwnership,
		},
		{
			Name: "088-accounts-email-not-empty",
			Fn:   m.Migration088AccountsEmailsNotEmpty,
		},
		{
			Name: "089-app-branches-cleanup",
			Fn:   m.Migration089AppBracnhesCleanup,
		},
		{
			Name: "090-workflow-step-null-install-id",
			Fn:   m.Migration09NullWorkflowInstallID,
		},
		{
			Name: "091-delete-orphaned-action-triggers",
			Fn:   m.Migration091DeleteOrphanedActionTriggers,
		},
		{
			Name: "092-backfill-org-id",
			Fn:   m.Migration092BackfillOrgID,
		},
		{
			Name: "093-add-adhoc-actions",
			Fn:   m.Migration093AddAdhocActions,
		},
		{
			Name: "094-vcs-commit-polymorphic-ownership",
			Fn:   m.Migration094VCSCommitPolymorphicOwnership,
		},
		{
			Name: "095-backfill-org-support-role",
			Fn:   m.Migration095BackfillOrgSupportRole,
		},
		{
			Name: "096-backfill-install-sandbox-mode",
			Fn:   m.Migration096BackfillInstallSandboxMode,
		},
		{
			Name: "097-backfill-runner-group-owner-name",
			Fn:   m.Migration097BackfillRunnerGroupOwnerName,
		},
		{
			Name: "098-backfill-queue-signal-enqueue-finished-at",
			Fn:   m.Migration098BackfillQueueSignalEnqueueFinishedAt,
		},
		{
			Name: "099-app-config-backfill-status-v2",
			Fn:   m.Migration099AppConfigBackfillStatusV2,
		},
		{
			Name: "100-fix-approval-option-default",
			Fn:   m.Migration100FixApprovalOptionDefault,
		},
		{
			Name: "101-slack-channel-subs-creator-check",
			Fn:   m.Migration101SlackChannelSubsCreatorCheck,
		},
		{
			Name: "102-webhooks-match",
			Fn:   m.Migration102WebhooksMatch,
		},
		{
			Name: "103-queue-signals-inflight-index",
			Fn:   m.Migration103QueueSignalsInflightIndex,
		},
		{
			Name: "104-fix-stuck-generate-workflow-steps-signals",
			Fn:   m.Migration104FixStuckGenerateWorkflowStepsSignals,
		},
		{
			Name: "105-fix-skip-noops-default",
			Fn:   m.Migration105FixSkipNoopsDefault,
		},
		{
			Name: "106-backfill-queue-signal-expires-at",
			Fn:   m.Migration106BackfillQueueSignalExpiresAt,
		},
		{
			Name: "107-backfill-emitter-signal-expires-in",
			Fn:   m.Migration107BackfillEmitterSignalExpiresIn,
		},
		{
			Name: "108-install-workflows-name-hook-managed",
			Fn:   m.Migration108InstallWorkflowsNameHookManaged,
		},
		{
			Name: "109-backfill-runbook-step-deploy-dependents",
			Fn:   m.Migration109BackfillRunbookStepDeployDependents,
		},
		{
			Name: "110-canonicalize-runbook-step-deploy-type",
			Fn:   m.Migration110CanonicalizeRunbookStepDeployType,
		},
		{
			Name: "111-backfill-lifecycle-phase",
			Fn:   m.Migration111BackfillLifecyclePhase,
		},
		{
			Name: "112-runner-job-available-notify-trigger",
			Fn:   m.Migration112RunnerJobAvailableNotifyTrigger,
		},
		{
			Name: "113-backfill-runner-healthcheck-emitter",
			Fn:   m.Migration113BackfillRunnerHealthcheckEmitter,
		},
		{
			Name: "114-helm-releases-drop-body-column",
			SQL:  `ALTER TABLE helm_releases DROP COLUMN IF EXISTS body;`,
		},
		{
			Name: "115-vcs-connection-unique-with-deleted-at",
			Fn:   m.Migration115VcsConnectionUniqueWithDeletedAt,
		},
		{
			Name: "116-install-app-config-version-metadata-backfill",
			Fn:   m.Migration116InstallAppConfigVersionMetadataBackfill,
		},
		{
			Name: "117-app-branch-unique-with-deleted-at",
			Fn:   m.Migration117AppBranchUniqueWithDeletedAt,
		},
		{
			Name: "118-backfill-read-only-role",
			Fn:   m.Migration118BackfillReadOnlyRole,
		},
		{
			Name: "119-backfill-workflow-names",
			Fn:   m.Migration119BackfillWorkflowNames,
		},
		{
			Name: "120-installs-last-health-report-at-index",
			Fn:   m.Migration120InstallsLastHealthReportAtIndex,
		},
		{
			Name: "121-backfill-org-builder-role",
			Fn:   m.Migration121BackfillOrgBuilderRole,
		},
		{
			Name: "122-reconcile-org-builder-roles",
			Fn:   m.Migration122ReconcileOrgBuilderRoles,
		},
		{
			Name: "123-dedupe-queue-emitters",
			Fn:   m.Migration123DedupeQueueEmitters,
		},
		{
			Name: "124-drop-stale-app-branch-columns",
			Fn:   m.Migration124DropStaleAppBranchColumns,
		},
		{
			Name: "125-remove-org-builder-roles",
			Fn:   m.Migration125RemoveOrgBuilderRoles,
		},
		{
			Name: "126-backfill-role-metadata",
			Fn:   m.Migration126BackfillRoleMetadata,
		},
		{
			Name: "127-backfill-org-email-notifications",
			Fn:   m.Migration127BackfillOrgEmailNotifications,
		},
		{
			Name: "128-runner-job-available-tail-indexes",
			Fn:   m.Migration128RunnerJobAvailableTailIndexes,
		},
		{
			Name: "129-identity-providers-multi-per-type",
			Fn:   m.Migration129IdentityProvidersMultiPerType,
		},
		{
			Name: "130-runner-job-dashboard-index",
			Fn:   m.Migration130RunnerJobDashboardIndex,
		},
		{
			Name: "131-repoint-orphaned-install-role-usages",
			Fn:   m.Migration131RepointOrphanedInstallRoleUsages,
		},
		{
			Name: "132-backfill-app-branch-run-config",
			Fn:   m.Migration132BackfillAppBranchRunConfig,
		},
		{
			Name: "133-dedupe-queues",
			Fn:   m.Migration133DedupeQueues,
		},
		{
			Name: "134-backfill-app-sandbox-build-app-branch-run",
			Fn:   m.Migration133BackfillAppSandboxBuildAppBranchRun,
		},
		// {
		// 	Name: "135-backfill-install-expected-actual-state",
		// 	Fn:   m.Migration135BackfillInstallExpectedActualState,
		// },
		// {
		// 	Name: "136-migrate-app-config-ref",
		// 	Fn:   m.Migration136MigrateAppConfigRef,
		// },
		{
			Name: "137-install-app-branch-connections",
			Fn:   m.Migration137InstallAppBranchConnections,
		},
		{
			Name: "138-migrate-install-group-ids-to-connections",
			Fn:   m.Migration138MigrateInstallGroupIDsToConnections,
		},
		{
			Name: "139-migrate-all-installs-to-default",
			Fn:   m.Migration139MigrateAllInstallsToDefault,
		},
		{
			Name: "140-retry-install-app-branch-connections",
			Fn:   m.Migration140RetryInstallAppBranchConnections,
		},
		{
			Name: "141-backfill-install-app-branch-group-assignment-source",
			Fn:   m.Migration141BackfillInstallAppBranchGroupAssignmentSource,
		},
		{
			Name: "142-merge-new-app-ia-features",
			Fn:   m.Migration142MergeNewAppIAFeatures,
		},
		{
			Name: "143-activity-feed-indexes",
			Fn:   m.Migration143ActivityFeedIndexes,
		},
	}
	all = append(all, m.installStateInvalidationMigrations()...)
	return append(all,
		migrations.Migration{
			Name: "146-install-state-heads",
			Fn:   m.Migration146InstallStateHeads,
		},
		migrations.Migration{
			Name: "147-install-states-unarchived-index",
			Fn:   m.Migration147InstallStatesUnarchivedIndex,
		},
		migrations.Migration{
			Name: "148-drop-device-codes",
			Fn:   m.Migration148DropDeviceCodes,
		},
		migrations.Migration{
			Name: "149-backfill-phone-home-roles",
			Fn:   m.Migration148BackfillPhoneHomeRoles,
		},
		migrations.Migration{
			Name: "150-rebackfill-role-metadata",
			Fn:   m.Migration150RebackfillRoleMetadata,
		},
		migrations.Migration{
			Name: "151-backfill-vcs-connection-github-account",
			Fn:   m.Migration151BackfillVCSConnectionGithubAccount,
		},
		migrations.Migration{
			Name: "152-dedupe-account-roles",
			Fn:   m.Migration152DedupeAccountRoles,
		},
		migrations.Migration{
			Name: "153-backfill-service-account-api",
			Fn:   m.Migration153BackfillServiceAccountAPI,
		},
		migrations.Migration{
			Name: "154-cloud-connections-shared-principals",
			SQL: `CREATE INDEX IF NOT EXISTS idx_cloud_connections_org_platform_principal
				ON cloud_connections (org_id, platform, principal, deleted_at);
				DROP INDEX IF EXISTS idx_cloud_connections_org_platform_principal_deleted;`,
		},
		migrations.Migration{
			Name: "155-tokens-account-roles-indexes",
			Fn:   m.Migration155TokensAccountRolesIndexes,
		},
		migrations.Migration{
			Name: "156-convert-standard-org-roles",
			Fn:   m.Migration156ConvertStandardOrgRoles,
		},
		migrations.Migration{
			Name: "157-app-config-child-indexes",
			Fn:   m.Migration157AppConfigChildIndexes,
		},
		migrations.Migration{
			Name: authz.NativeCutoverMigration,
			Fn:   m.Migration158NativeRBACCutover,
		},
		migrations.Migration{
			Name: "159-seed-editor-roles",
			Fn:   m.Migration159SeedEditorRoles,
		},
		migrations.Migration{
			Name: "160-app-roles-org-scope",
			Fn:   m.Migration160AppRolesOrgScope,
		},
		migrations.Migration{
			Name: "161-scoped-invite-bindings",
			Fn:   m.Migration161ScopedInviteBindings,
		},
		migrations.Migration{
			Name: "162-dedupe-app-aws-marketplace-configs",
			Fn:   m.Migration162DedupeAppAWSMarketplaceConfigs,
		},
		migrations.Migration{
			Name: "163-install-aws-marketplace-license-arn",
			Fn:   m.Migration163InstallAWSMarketplaceLicenseARN,
		},
		migrations.Migration{
			Name: "164-app-aws-marketplace-template-revision-title-unique",
			Fn:   m.Migration164AppAWSMarketplaceTemplateRevisionTitleUnique,
		},
		migrations.Migration{
			Name: "165-seed-marketplace-signup-role",
			Fn:   m.Migration165SeedMarketplaceSignupRole,
		},
	)
}
