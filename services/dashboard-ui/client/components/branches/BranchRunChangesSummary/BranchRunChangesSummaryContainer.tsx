import { useMemo, type ReactNode } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import {
  computeSummary,
  extractSections,
} from '@/components/approvals/plan-diffs/app-config/AppConfigDiff'
import type { TBuildMeta } from '@/components/branches/BranchOverview/changed-builds'
import {
  scopedComparisonConfigDiff,
  type TComparisonScope,
} from '@/components/branches/BranchRunChanges/comparison-scope'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import { getAppConfigDiff, getBranchRunComparison } from '@/lib'
import type { TCompositeError } from '@/types'
import {
  BranchRunChangesSummary,
  overlaySectionDetail,
  summarySectionsFromComparisonConfigDiff,
  withBuildChangeKinds,
} from './BranchRunChangesSummary'

interface IBranchConfigSections {
  branchId?: string
  appBranchRunId?: string
  builds?: TBuildMeta[]
  scope?: TComparisonScope
  enabled?: boolean
}

export const useBranchConfigSections = ({
  branchId,
  appBranchRunId,
  builds = [],
  scope,
  enabled = true,
}: IBranchConfigSections) => {
  const { org } = useOrg()
  const { app } = useApp()

  const comparisonEnabled =
    enabled && !!org?.id && !!app?.id && !!branchId && !!appBranchRunId
  const {
    data,
    isPending: comparisonPending,
    isPlaceholderData: comparisonPlaceholder,
    isError,
  } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: [
      'branch-run-comparison',
      org?.id,
      app?.id,
      branchId,
      appBranchRunId,
      'config',
    ],
    queryFn: () =>
      getBranchRunComparison({
        orgId: org!.id,
        appId: app!.id,
        branchId: branchId!,
        runId: appBranchRunId!,
        includeDiff: ['config'],
      }),
    enabled: comparisonEnabled,
    retry: 1,
  })

  const headConfigId = data?.head_run?.app_config_id
  const baseConfigId = data?.base_run?.app_config_id
  const detailEnabled = !!org?.id && !!app?.id && !!headConfigId
  const {
    data: configDiff,
    isPending: detailPending,
    isPlaceholderData: detailPlaceholder,
    isError: detailError,
  } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: ['app-config-diff', org?.id, app?.id, headConfigId, baseConfigId],
    queryFn: () =>
      getAppConfigDiff({
        orgId: org!.id,
        appId: app!.id,
        configId: headConfigId!,
        oldConfigId: baseConfigId,
      }),
    enabled: detailEnabled,
    retry: 1,
    staleTime: Number.POSITIVE_INFINITY,
    refetchOnWindowFocus: false,
  })

  const sections = useMemo(() => {
    const summary = summarySectionsFromComparisonConfigDiff(
      scopedComparisonConfigDiff(data?.config_diff_content, scope)
    )
    const detailed = configDiff?.diff ? extractSections(configDiff.diff) : []
    return withBuildChangeKinds(overlaySectionDetail(summary, detailed), builds)
  }, [data?.config_diff_content, configDiff?.diff, builds, scope])

  const visibleSections = isError ? [] : sections
  const summary =
    visibleSections.length > 0 ? computeSummary(visibleSections) : null

  return {
    comparison: data,
    sections: visibleSections,
    summary,
    isLoading:
      (comparisonEnabled &&
        !isError &&
        (comparisonPending || comparisonPlaceholder)) ||
      (detailEnabled && !detailError && (detailPending || detailPlaceholder)),
    isError,
    previousSha: (() => {
      const head = data?.head_sha ?? data?.head_run?.vcs_connection_commit?.sha
      const base = data?.base_run?.vcs_connection_commit?.sha ?? data?.base_sha
      return base && base !== head ? base : undefined
    })(),
    sha: data?.head_sha ?? data?.head_run?.vcs_connection_commit?.sha,
    headConfigId,
    baseConfigId,
  }
}

interface IBranchRunChangesSummaryContainer {
  branchId: string
  appBranchRunId: string
  builds?: TBuildMeta[]
  className?: string
  title?: string
  headerAction?: ReactNode
  isPending?: boolean
  scope?: TComparisonScope
  configError?: TCompositeError
  bare?: boolean
}

export const BranchRunChangesSummaryContainer = ({
  branchId,
  appBranchRunId,
  builds = [],
  className,
  title = 'Config Changes',
  headerAction,
  isPending,
  scope,
  configError,
  bare = false,
}: IBranchRunChangesSummaryContainer) => {
  const {
    sections: visibleSections,
    summary,
    isLoading: loading,
  } = useBranchConfigSections({
    branchId,
    appBranchRunId,
    builds,
    scope,
  })

  return (
    <BranchRunChangesSummary
      sections={visibleSections}
      summary={summary}
      loading={loading}
      className={className}
      title={title}
      headerAction={headerAction}
      isPending={isPending}
      configError={configError}
      bare={bare}
    />
  )
}
