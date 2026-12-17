import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { AdminDashboardLink } from '@/components/admin/AdminDashboardLink'
import { ProviderError } from '@/components/layout/ProviderError'
import { PageTitle } from '@/components/navigation/PageTitle'
import { useBranchConfigSections } from '@/components/branches/BranchRunChangesSummary'
import {
  configDiagnosticLines,
  isConfigValidationError,
} from '@/components/branches/BranchRunChangesSummary/config-diagnostics'
import { ConfigParseFailure } from '@/components/branches/BranchRunChangesSummary/ConfigParseFailure'
import {
  TemplateChangesButton,
  TemplateChangesContent,
  configChangesBaseline,
} from '@/components/branches/ConfigChanges'
import {
  BuildPanel,
  buildPanelKey,
  parseBuildPanelKey,
} from '@/components/builds/BuildPanel'
import { CancelWorkflowButton } from '@/components/workflows/CancelWorkflow'
import {
  InstallWorkflowPanel,
  InstallWorkflowPanelContent,
  InstallWorkflowPanelLoading,
} from '@/components/workflows/InstallWorkflowPanel'
import { InstallProvider } from '@/providers/install-provider'
import { WorkflowProvider } from '@/providers/workflow-provider'
import {
  InstallDeploymentPanel,
  PendingInstallPanel,
  deploymentPanelKey,
  parseDeploymentPanelKey,
} from '@/components/installs/InstallDeploymentPanel'
import { usePanelDeepLinks } from '@/hooks/use-panel-deep-links'
import { useSurfaces } from '@/hooks/use-surfaces'
import { previewModeDisplayLabel } from '@/components/branches/shared/preview-mode'
import { commitUrl } from './run-source'
import type { TAPIError } from '@/types'
import { BranchOverview } from './BranchOverview'
import {
  buildOverviewLoadingStages,
  groupCompositeError,
  preRolloutCompositeError,
} from './overview-loading'
import { useGroupPlanApprovals } from '@/components/branches/BranchRunApproval/use-group-plan-approvals'
import { WarmPlanInstallChanges } from '@/components/branches/PlanInstallChanges/WarmPlanInstallChanges'
import { getBranchWorkflowRuns } from '@/lib'
import { groupCurrentRuns } from './group-current-run'
import { useRolloutGroups } from './use-rollout-groups'
import { mergedChangedBuildRows } from './changed-builds'
import {
  isTerminalRunStatus,
  useRunTemplateBuilds,
} from './use-run-template-builds'

export const BranchOverviewContainer = () => {
  const { addPanel } = useSurfaces()
  const {
    app,
    branch,
    orgId,
    appId,
    branchId,
    basePath,
    installsLoading,
    pinnedWorkflowId,
    rolloutHref,
    groupHref,
    rolloutError,
    branchRunId,
    branchRun,
    rollout,
    rolloutWorkflow,
    workflowSteps,
    showLoadingTrack,
    groups,
    hasPlan,
    showInstalls,
    previewMode,
    repoSlug,
    isLoading,
  } = useRolloutGroups()
  usePanelDeepLinks((key) => {
    const build = parseBuildPanelKey(key)
    if (build) return <BuildPanel {...build} />
    const deployment = parseDeploymentPanelKey(key)
    if (!deployment || isLoading) return null
    const install = groups
      .flatMap((group) => group.installs)
      .find((item) => item.id === deployment.installId)
    return (
      <InstallDeploymentPanel
        orgId={orgId}
        appId={appId}
        {...deployment}
        title={install?.name ?? deployment.installId}
        repo={repoSlug}
        initialTab="workflow"
      />
    )
  })
  const approvals = useGroupPlanApprovals(
    rollout?.id
      ? {
          id: rollout.id,
          status: { status: rollout.status },
          steps: workflowSteps,
        }
      : undefined,
    groups
  )
  const history = useQuery({
    queryKey: ['branch-current-runs', orgId, appId, branchId],
    queryFn: () =>
      getBranchWorkflowRuns({
        orgId: orgId!,
        appId: appId!,
        branchId,
        limit: 40,
        offset: 0,
        preview: false,
      }),
    enabled: !!orgId && !!appId && !!branchId && groups.length > 0,
    refetchInterval: 5000,
  })
  const currentRuns = useMemo(
    () => groupCurrentRuns(groups, history.data?.data ?? [], basePath, repoSlug),
    [groups, history.data?.data, basePath, repoSlug]
  )

  const {
    buildsPending,
    metaBuilds,
    runBuilds,
    sandboxBuildId,
    templateBuilds,
  } = useRunTemplateBuilds({
    orgId,
    appId,
    branchId,
    branchRunId,
    workflowSteps,
    isRunTerminal: isTerminalRunStatus(rolloutWorkflow?.status?.status),
  })
  const configSections = useBranchConfigSections({
    branchId,
    appBranchRunId: branchRunId,
    builds: metaBuilds,
  })
  const buildRows = useMemo(
    () =>
      mergedChangedBuildRows({
        metaBuilds,
        runBuilds,
        orgId,
        appId,
        sandboxBuildId,
        components: configSections.sections.find(
          (section) => section.sectionKey === 'components'
        )?.entities,
      }),
    [
      metaBuilds,
      runBuilds,
      orgId,
      appId,
      sandboxBuildId,
      configSections.sections,
    ]
  )
  const configPending =
    !!orgId &&
    !!appId &&
    !!branchId &&
    !!branchRunId &&
    configSections.comparison === undefined &&
    !configSections.isError
  const buildRowsLoading =
    buildRows.length === 0 && (buildsPending || configPending)
  const comparison = configSections.comparison
  const baseSha = configSections.previousSha
  const baseline = previewMode
    ? comparison
      ? {
          sha: baseSha,
          shaUrl: commitUrl(repoSlug, baseSha),
          runHref: comparison.base_run?.workflow_id
            ? `/${orgId}/apps/${appId}/branches/${branchId}/runs/${comparison.base_run.workflow_id}`
            : undefined,
        }
      : undefined
    : undefined

  const loadingStages = showLoadingTrack
    ? buildOverviewLoadingStages({
        steps: workflowSteps,
        sha: rollout?.sha,
        groupStatuses: groups.map((group) => group.status),
        previewMode,
      })
    : undefined
  const appConfigStage = loadingStages?.find(
    (stage) => stage.id === 'app-config'
  )
  const changesPending =
    appConfigStage?.status === 'pending' ||
    appConfigStage?.status === 'in-progress'
  const failure = preRolloutCompositeError(
    workflowSteps,
    branchRun?.composite_error
  )
  const configError = isConfigValidationError(failure) ? failure : undefined
  const changesProps = {
    sections: configSections.sections,
    builds: templateBuilds,
    previousSha: configSections.previousSha,
    sha: configSections.sha ?? rollout?.sha,
    message: rollout?.commit?.message,
    author: rollout?.commit?.author ?? rollout?.author,
    createdAt: rollout?.commit?.createdAt,
    source: rollout?.source,
    baseline: configChangesBaseline(comparison, { orgId, appId, branchId }),
    isPending: changesPending,
    isLoading: configSections.isLoading || buildsPending,
    isError: configSections.isError,
  }
  const configParseFailure = configError ? (
    <ConfigParseFailure
      className="w-full"
      lines={configDiagnosticLines(configError)}
    />
  ) : null
  const groupsWithErrors = groups.map((group) => {
    const error = groupCompositeError(
      workflowSteps,
      group,
      branchRun?.composite_error
    )
    return error ? { ...group, error } : group
  })

  if (pinnedWorkflowId && rolloutError && !rollout) {
    return (
      <>
        <PageTitle segments={['Run', app?.name]} />
        <ProviderError error={rolloutError as TAPIError} />
      </>
    )
  }

  return (
    <>
      <WarmPlanInstallChanges steps={workflowSteps} />
      <PageTitle
        segments={
          pinnedWorkflowId
            ? [rollout?.title ?? 'Run', app?.name]
            : [branch?.name, app?.name]
        }
      />
      <BranchOverview
        hasPlan={hasPlan}
        showInstalls={showInstalls}
        showRolloutLink={!previewMode}
        previewMode={previewMode}
        isLoading={isLoading}
        rollout={
          rollout
            ? {
                ...rollout,
                previewMode: previewMode
                  ? previewModeDisplayLabel(previewMode)
                  : undefined,
                baseline,
              }
            : undefined
        }
        changes={
          configParseFailure ??
          (branchRunId ? <TemplateChangesButton {...changesProps} /> : null)
        }
        configChanges={
          configParseFailure ??
          (branchRunId ? (
            <TemplateChangesContent {...changesProps} showCommit={false} />
          ) : null)
        }
        configChangesKey={[
          configError ? 'parse-error' : '',
          configSections.sections.length,
          templateBuilds?.length ?? 0,
          changesProps.sha,
          changesPending,
          configSections.isLoading || buildsPending,
          configSections.isError,
        ].join(':')}
        groups={groupsWithErrors}
        loadingStages={loadingStages}
        buildRows={buildRows}
        buildRowsLoading={buildRowsLoading}
        compositeError={failure}
        rolloutHref={rolloutHref}
        groupHref={groupHref}
        approvals={approvals}
        currentRuns={currentRuns}
        currentRunsLoading={history.isLoading || installsLoading}
        onSelectInstall={(install) => {
          if (!install.id || install.id.startsWith('queued-')) return
          if (!install.workflowId) {
            addPanel(
              <PendingInstallPanel title={install.name} status={install.status} />
            )
            return
          }
          addPanel(
            <InstallDeploymentPanel
              orgId={orgId}
              appId={appId}
              installId={install.id}
              workflowId={install.workflowId}
              title={install.name}
              repo={repoSlug}
              initialTab="workflow"
            />,
            deploymentPanelKey(install.id, install.workflowId)
          )
        }}
        onSelectRunbook={(install, runbook) => {
          if (!runbook.workflowId) return
          const loading = (
            <InstallWorkflowPanelLoading status={runbook.status} />
          )
          addPanel(
            <InstallWorkflowPanel heading={install.name}>
              <InstallProvider installId={install.id} loadingElement={loading}>
                <WorkflowProvider
                  workflowId={runbook.workflowId}
                  shouldPoll
                  loadingElement={loading}
                >
                  <InstallWorkflowPanelContent />
                </WorkflowProvider>
              </InstallProvider>
            </InstallWorkflowPanel>
          )
        }}
        onSelectBuild={(build) =>
          build.componentId
            ? addPanel(
                <BuildPanel
                  componentId={build.componentId}
                  buildId={build.id}
                  title={build.name}
                />,
                buildPanelKey(build.componentId, build.id)
              )
            : undefined
        }
        cancelRollout={
          rolloutWorkflow?.id ? (
            <CancelWorkflowButton workflow={rolloutWorkflow} size="sm">
              Cancel rollout
            </CancelWorkflowButton>
          ) : null
        }
        runHeaderAction={
          rollout?.id ? (
            <AdminDashboardLink path={`/workflows/${rollout.id}`} />
          ) : null
        }
      />
    </>
  )
}
