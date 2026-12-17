import { useCallback, useMemo } from 'react'
import { useParams } from 'react-router'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { matchesSelector } from '@/components/match/matches'
import { resolveInstallGroupMembership } from '@/components/branches/install-group-membership'
import { resolvePrLink } from '@/components/branches/shared/pr-link'
import { isPreviewBranchRun } from '@/components/branches/shared/preview-run-utils'
import { getRunTitle } from '@/components/branches/shared/run-title'
import { useApp } from '@/hooks/use-app'
import { useBranch } from '@/hooks/use-branch'
import { useInstallHref } from '@/hooks/use-install-path'
import { useOrg } from '@/hooks/use-org'
import {
  getAppInstalls,
  getBranchInstallGroupRuns,
  getBranchWorkflowRun,
  getBranchWorkflowRuns,
} from '@/lib'
import { latestBranchConfig } from '@/utils/branch-utils'
import type {
  TAppBranchConfig,
  TAppBranchInstallGroup,
  TAppBranchRun,
  TInstall,
  TInstallGroupRun,
  TInstallWorkflowStep,
} from '@/types'
import type { TOverviewRollout } from './overview-shared'
import { installGroupApprovalLabel } from '@/components/branches/install-group-approval'
import { installGroupMatch } from './InstallGroupMatch'
import type { TPreviewProgress } from './overview-loading'
import {
  buildRolloutStages,
  deployStepForGroup,
  planStepForGroup,
} from './rollout-stages'
import type { TTrackGroup, TTrackInstall } from './RolloutTrack'
import { commitUrl, resolveRunSource } from './run-source'

const TERMINAL = new Set(['success', 'failed', 'error', 'cancelled'])

export const installRolloutDetail = (
  install: NonNullable<TInstallGroupRun['installs']>[number]
) => {
  switch (install.release_reason) {
    case 'runner_offline':
      return 'Runner offline'
    case 'runner_error':
      return 'Runner error'
    case 'runner_disabled':
      return 'Runner disabled'
  }
  if (install.status === 'pending_customer') {
    return 'Waiting on customer'
  }
  if (install.status === 'queued') {
    return install.waiting_on_run_id
      ? `Queued behind run ${install.waiting_on_run_id}`
      : 'Queued behind an earlier run'
  }
  if (install.status === 'superseded') return 'Superseded by a later run'
  return install.runbooks?.length
    ? `${install.runbooks.length} post-deploy runbooks`
    : undefined
}

const installRegion = (install?: TInstall) =>
  install?.aws_account?.region ||
  install?.gcp_account?.region ||
  install?.azure_account?.location

type TInstallLinkFor = (installId: string, suffix?: string) => string

const installSnapshot = (
  install: TInstall | undefined,
  installLink?: TInstallLinkFor
): Pick<
  TTrackInstall,
  | 'resources'
  | 'deployment'
  | 'health'
  | 'overviewHref'
  | 'labels'
  | 'region'
  | 'appliedConfigId'
> => {
  if (!install?.id) return {}
  const resourcesActive =
    !!install.sandbox_health_status && install.sandbox_status === 'active'
  return {
    resources: (
      resourcesActive ? install.sandbox_health_status : install.sandbox_status
    )
      ? {
          status: (resourcesActive
            ? install.sandbox_health_status
            : install.sandbox_status) as string,
          detail: resourcesActive
            ? install.sandbox_health_message
            : install.sandbox_status_description,
        }
      : undefined,
    deployment: install.composite_component_status
      ? {
          status: install.composite_component_status,
          detail: install.composite_component_status_description,
        }
      : undefined,
    health: install.composite_health_status
      ? {
          status: install.composite_health_status,
          detail: install.composite_health_status_description,
        }
      : undefined,
    overviewHref: installLink?.(install.id) || undefined,
    labels: install.labels,
    region: installRegion(install),
    appliedConfigId: install.app_config_ref?.applied_config_id || undefined,
  }
}

const fromGroupRun = (
  groupRun: TInstallGroupRun,
  groups: TAppBranchInstallGroup[],
  installsById: Record<string, TInstall>,
  installLink?: TInstallLinkFor
): TTrackGroup => {
  const group =
    groups.find((item) => item.id === groupRun.install_group_id) ??
    groupRun.install_group
  return {
    id: groupRun.install_group_id ?? groupRun.id ?? '',
    name: groupRun.install_group_name || group?.name || 'Install group',
    status: groupRun.status?.status || 'pending',
    plannedCount: groupRun.total_installs,
    startedAt: groupRun.started_at,
    match: installGroupMatch(group),
    approval: installGroupApprovalLabel(group),
    maxParallel: group ? (group.max_parallel ?? 1) : undefined,
    installs: (groupRun.installs ?? []).map((install) => {
      const id = install.install_id ?? ''
      return {
        id,
        name: installsById[id]?.name ?? id,
        status: install.status || 'pending',
        detail: installRolloutDetail(install),
        runbooks: install.runbooks?.map((runbook) => ({
          id: runbook.runbook_id || runbook.runbook_name || '',
          name: runbook.runbook_name || runbook.runbook_id || 'Runbook',
          status: runbook.status || 'pending',
          workflowId: runbook.workflow_id,
          attempt: runbook.attempt,
        })),
        ...installSnapshot(installsById[id], installLink),
        workflowId: install.workflow_id,
        workflowHref:
          id && install.workflow_id
            ? installLink?.(id, `/workflows/${install.workflow_id}`) ||
              undefined
            : undefined,
      }
    }),
  }
}

const sameName = (a?: string, b?: string) =>
  !!a && !!b && a.toLowerCase() === b.toLowerCase()

// A run keeps the install groups it was planned with. The branch's latest
// config is only a fallback for a run whose config has not loaded yet.
export const rolloutConfig = (
  branchRun: TAppBranchRun | undefined,
  latest: TAppBranchConfig | undefined
): TAppBranchConfig | undefined => {
  const pinned = branchRun?.app_branch_config
  if ((pinned?.install_groups?.length ?? 0) > 0) return pinned
  return latest
}

export const rolloutHrefForWorkflow = (
  basePath: string,
  workflowId?: string
) =>
  workflowId ? `${basePath}/runs/${workflowId}/rollout` : `${basePath}/rollout`

export const rolloutGroupHrefForWorkflow = (
  basePath: string,
  groupId: string,
  workflowId?: string
) => `${rolloutHrefForWorkflow(basePath, workflowId)}/groups/${groupId}`

const groupBelongsToRun = (
  group: TTrackGroup,
  steps: TInstallWorkflowStep[]
) => {
  if (group.status !== 'pending') return true
  if (
    group.installs.some(
      (install) => install.workflowId || install.status !== 'pending'
    )
  ) {
    return true
  }
  return (
    !!planStepForGroup(steps, group.name) ||
    !!deployStepForGroup(steps, group.name)
  )
}

export const historyPreviewMode = (
  branchRun: TAppBranchRun | undefined,
  pinned: boolean
): TPreviewProgress | undefined => {
  if (!pinned || !isPreviewBranchRun(branchRun)) return undefined
  const mode = branchRun?.preview?.mode
  if (mode === 'build-only' || mode === 'plan-only' || mode === 'apply') {
    return mode
  }
  return 'plan-only'
}

export const previewAffectedInstalls = (
  installs: TInstall[],
  branchRun?: TAppBranchRun
): TInstall[] => {
  const preview = branchRun?.preview
  const resolved = preview?.resolved_preview_config
  const installId = preview?.install_id || resolved?.install_id
  const installName = preview?.install_name || resolved?.install_name
  if (installId) {
    const match = installs.find((install) => install.id === installId)
    if (match) return [match]
    return [
      {
        id: installId,
        name: installName || installId,
      } as TInstall,
    ]
  }
  if (installName) {
    return installs.filter((install) => install.name === installName)
  }
  const selector = resolved?.label_selector
  if (Object.keys(selector?.match_labels ?? {}).length > 0) {
    return installs.filter((install) =>
      matchesSelector(install.labels, selector)
    )
  }
  return []
}

export const historicalRunGroups = (
  groups: TTrackGroup[],
  steps: TInstallWorkflowStep[]
) => groups.filter((group) => groupBelongsToRun(group, steps))

export const mergeGroupRuns = (
  planned: TTrackGroup[],
  groupRuns: TInstallGroupRun[],
  groups: TAppBranchInstallGroup[],
  installsById: Record<string, TInstall>,
  installLink?: TInstallLinkFor
): TTrackGroup[] => {
  const used = new Set<TInstallGroupRun>()
  const merged = planned.map((group) => {
    const groupRun = groupRuns.find(
      (run) =>
        !used.has(run) &&
        (run.install_group_id === group.id ||
          sameName(run.install_group_name, group.name))
    )
    if (!groupRun) return group
    used.add(groupRun)
    return fromGroupRun(groupRun, groups, installsById, installLink)
  })
  const extra = groupRuns
    .filter((run) => !used.has(run))
    .map((run) => fromGroupRun(run, groups, installsById, installLink))
  return [...merged, ...extra]
}

export const useRolloutGroups = () => {
  const { org } = useOrg()
  const { app } = useApp()
  const { branch } = useBranch()
  const params = useParams()
  const orgId = org?.id
  const appId = app?.id
  const branchId = params.branchId as string
  const pinnedWorkflowId = params.runId
  const basePath = `/${orgId}/apps/${appId}/branches/${branchId}`
  const installHref = useInstallHref()
  const installLink = useCallback<TInstallLinkFor>(
    (installId, suffix) => installHref({ orgId, appId, installId, suffix }),
    [installHref, orgId, appId]
  )

  const latestConfig = useMemo(() => latestBranchConfig(branch), [branch])

  const { data: installsResult, isLoading: installsLoading } = useQuery({
    queryKey: ['app-installs', orgId, appId, branchId],
    queryFn: () =>
      getAppInstalls({
        orgId: orgId!,
        appId: appId!,
        app_branch_id: branchId,
        limit: 100,
      }),
    enabled: !!orgId && !!appId && !!branchId,
    refetchInterval: 5000,
  })

  const { data: latestResult, isLoading: isLoadingLatest } = useQuery({
    queryKey: ['branch-latest-run', orgId, appId, branchId, 'rollout'],
    queryFn: () =>
      getBranchWorkflowRuns({
        orgId: orgId!,
        appId: appId!,
        branchId,
        limit: 1,
        offset: 0,
        preview: false,
      }),
    enabled: !!orgId && !!appId && !!branchId,
    refetchInterval: 5000,
    placeholderData: keepPreviousData,
  })

  const latestId = latestResult?.data?.[0]?.id
  const workflowId = pinnedWorkflowId ?? latestId
  const {
    data: fetchedRun,
    isLoading: isLoadingRollout,
    isPlaceholderData,
    error: rolloutError,
  } = useQuery({
    queryKey: ['branch-run', orgId, appId, branchId, workflowId],
    queryFn: () =>
      getBranchWorkflowRun({
        orgId: orgId!,
        appId: appId!,
        branchId,
        runId: workflowId!,
      }),
    enabled: !!orgId && !!appId && !!branchId && !!workflowId,
    refetchInterval: (query) =>
      TERMINAL.has(query.state.data?.status?.status ?? '') ? false : 5000,
    placeholderData: keepPreviousData,
  })
  const rolloutRun =
    pinnedWorkflowId && isPlaceholderData ? undefined : fetchedRun

  const branchRun = rolloutRun?.app_branch_runs?.at(0)
  const branchRunId = branchRun?.id
  const isTerminal = TERMINAL.has(rolloutRun?.status?.status ?? '')
  const planConfig = useMemo(
    () => rolloutConfig(branchRun, latestConfig),
    [branchRun, latestConfig]
  )
  const groups = useMemo(() => planConfig?.install_groups ?? [], [planConfig])
  const vcs =
    planConfig?.connected_github_vcs_config ?? planConfig?.public_git_vcs_config
  const repoSlug = vcs?.repo

  const { data: groupRuns } = useQuery({
    queryKey: [
      'branch-install-group-runs',
      orgId,
      appId,
      branchId,
      branchRunId,
    ],
    queryFn: () =>
      getBranchInstallGroupRuns({
        orgId: orgId!,
        appId: appId!,
        branchId,
        runId: branchRunId!,
      }),
    enabled: !!orgId && !!appId && !!branchRunId,
    refetchInterval: isTerminal ? false : 5000,
    placeholderData: keepPreviousData,
  })

  const installs = useMemo(
    () => installsResult?.data ?? [],
    [installsResult?.data]
  )
  const installsById = useMemo(
    () => Object.fromEntries(installs.map((install) => [install.id, install])),
    [installs]
  )
  const membership = useMemo(
    () => resolveInstallGroupMembership(installs, groups),
    [installs, groups]
  )

  const trackGroups = useMemo<TTrackGroup[]>(() => {
    const planned = buildRolloutStages({
      groups,
      steps: rolloutRun?.steps ?? [],
      installsByGroup: membership.installsByGroup,
      runStatus: rolloutRun?.status?.status,
    })
      .filter((stage) => stage.kind === 'group')
      .map((stage): TTrackGroup => {
        const index = groups.findIndex((item) => item.id === stage.groupId)
        const group = groups[index]
        const members = membership.installsByGroup[index] ?? []
        const installs: {
          id: string
          name: string
          status: string
          region?: string
        }[] =
          stage.installs ??
          members.map((install) => ({
            id: install.id ?? '',
            name: install.name ?? install.id ?? 'Install',
            status: 'pending',
          }))
        return {
          id: stage.groupId ?? stage.id,
          name: stage.name,
          status: stage.status,
          match: installGroupMatch(group),
          approval: installGroupApprovalLabel(group),
          maxParallel: group ? (group.max_parallel ?? 1) : undefined,
          installs: installs.map((install) => ({
            id: install.id,
            name: install.name,
            status: install.status,
            ...installSnapshot(installsById[install.id], installLink),
          })),
        }
      })
    return groupRuns?.length
      ? mergeGroupRuns(planned, groupRuns, groups, installsById, installLink)
      : planned
  }, [
    groupRuns,
    groups,
    installsById,
    rolloutRun?.steps,
    rolloutRun?.status?.status,
    membership,
    installLink,
  ])

  const previewMode = historyPreviewMode(branchRun, !!pinnedWorkflowId)
  const isHistoricalRun =
    !!pinnedWorkflowId && !!latestId && pinnedWorkflowId !== latestId
  const visibleGroups = useMemo<TTrackGroup[]>(() => {
    if (previewMode === 'build-only') return []
    if (previewMode === 'plan-only' || previewMode === 'apply') {
      const previewRuns = (groupRuns ?? []).filter((run) =>
        sameName(run.install_group_name, 'preview')
      )
      if (previewRuns.length) {
        return previewRuns.map((run) =>
          fromGroupRun(run, groups, installsById, installLink)
        )
      }
      const affected = previewAffectedInstalls(installs, branchRun)
      return [
        {
          id: 'preview',
          name: 'Preview',
          status: 'pending',
          installs: affected.map((install) => ({
            id: install.id ?? '',
            name: install.name ?? install.id ?? 'Install',
            status: 'pending',
            ...installSnapshot(install, installLink),
          })),
        },
      ]
    }
    return isHistoricalRun
      ? historicalRunGroups(trackGroups, rolloutRun?.steps ?? [])
      : trackGroups
  }, [
    previewMode,
    groupRuns,
    groups,
    installsById,
    installLink,
    installs,
    branchRun,
    isHistoricalRun,
    trackGroups,
    rolloutRun?.steps,
  ])

  const sha = branchRun?.vcs_connection_commit?.sha ?? branchRun?.head_sha
  const commitMessage = branchRun?.vcs_connection_commit?.message
  const rollout: TOverviewRollout | undefined = rolloutRun?.id
    ? {
        id: rolloutRun.id,
        href: `${basePath}/runs/${rolloutRun.id}`,
        source: resolveRunSource(branchRun, repoSlug),
        title: getRunTitle(rolloutRun),
        sha,
        shaUrl: commitUrl(repoSlug, sha),
        author: branchRun?.vcs_connection_commit?.author_name,
        status: rolloutRun.status?.status || 'unknown',
        activity: rolloutRun.status?.status_human_description,
        commit:
          sha || commitMessage
            ? {
                message: commitMessage,
                author: branchRun?.vcs_connection_commit?.author_name,
                avatarUrl: branchRun?.vcs_connection_commit?.author_avatar_url,
                sha,
                shaUrl: commitUrl(repoSlug, sha),
                createdAt: branchRun?.vcs_connection_commit?.created_at,
                committedAt: branchRun?.vcs_connection_commit?.committed_at,
                pullRequest: resolvePrLink({
                  repoSlug,
                  prNumber: branchRun?.pr_number,
                  commitMessage,
                }),
              }
            : undefined,
        runAt: branchRun?.created_at ?? rolloutRun.created_at,
      }
    : undefined

  const workflowSteps = rolloutRun?.steps ?? []
  const isLoading = pinnedWorkflowId
    ? !rolloutRun && !rolloutError
    : isLoadingLatest || (!!latestId && isLoadingRollout && !rolloutRun)

  return {
    app,
    branch,
    orgId,
    appId,
    branchId,
    basePath,
    installsLoading,
    repoSlug,
    pinnedWorkflowId,
    rolloutHref: rolloutHrefForWorkflow(basePath, pinnedWorkflowId),
    groupHref: (groupId: string) =>
      rolloutGroupHrefForWorkflow(basePath, groupId, pinnedWorkflowId),
    rolloutError,
    branchRunId,
    rollout,
    rolloutWorkflow: rolloutRun,
    workflowSteps,
    branchRun,
    showLoadingTrack: isLoading || !!rollout,
    groups: visibleGroups,
    hasPlan: isHistoricalRun ? visibleGroups.length > 0 : groups.length > 0,
    showInstalls:
      previewMode === 'build-only'
        ? false
        : previewMode === 'plan-only' || previewMode === 'apply'
          ? true
          : isHistoricalRun
            ? visibleGroups.length > 0
            : groups.length > 0,
    previewMode,
    isLoading,
  }
}
