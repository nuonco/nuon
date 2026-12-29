import { useMemo, useState, type ReactNode } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useApp } from '@/hooks/use-app'
import { useOrg } from '@/hooks/use-org'
import { getAppConfigSourceFile, getBranchRunComparison } from '@/lib'
import type { TComparisonScope } from './comparison-scope'
import { BranchRunChanges } from './BranchRunChanges'

interface IBranchRunChangesContainer {
  branchId: string
  appBranchRunId: string
  className?: string
  showRunComparison?: boolean
  repoSlug?: string
  title?: string
  headerAction?: ReactNode
  isPending?: boolean
  scope?: TComparisonScope
  showConfigChanges?: boolean
  bare?: boolean
}

export const BranchRunChangesContainer = ({
  branchId,
  appBranchRunId,
  className,
  showRunComparison = true,
  repoSlug,
  title,
  headerAction,
  isPending,
  scope,
  showConfigChanges = true,
  bare = false,
}: IBranchRunChangesContainer) => {
  const { org } = useOrg()
  const { app } = useApp()
  const [selectedPath, setSelectedPath] = useState<string | undefined>()

  const { data, isError } = useQuery({
    placeholderData: keepPreviousData,
    queryKey: [
      'branch-run-comparison',
      org?.id,
      app?.id,
      branchId,
      appBranchRunId,
    ],
    queryFn: () =>
      getBranchRunComparison({
        orgId: org!.id,
        appId: app!.id,
        branchId,
        runId: appBranchRunId,
        includeDiff: ['config', 'source'],
      }),
    enabled: !!org?.id && !!app?.id && !!branchId && !!appBranchRunId,
    retry: 1,
  })

  const selectedFile = data?.source_diff_content?.files.find(
    ({ path }) => path === selectedPath
  )
  const headConfigId = data?.head_run?.app_config_id
  const baseConfigId = data?.base_run?.app_config_id
  const needBefore =
    !!selectedFile &&
    (selectedFile.op === 'removed' || selectedFile.op === 'modified') &&
    !!baseConfigId
  const needAfter =
    !!selectedFile && selectedFile.op !== 'removed' && !!headConfigId

  const beforeQuery = useQuery({
    queryKey: [
      'branch-run-source-file-before',
      org?.id,
      app?.id,
      baseConfigId,
      selectedPath,
    ],
    queryFn: () =>
      getAppConfigSourceFile({
        orgId: org!.id,
        appId: app!.id,
        configId: baseConfigId!,
        path: selectedPath!,
      }),
    enabled: needBefore,
  })
  const afterQuery = useQuery({
    queryKey: [
      'branch-run-source-file-after',
      org?.id,
      app?.id,
      headConfigId,
      selectedPath,
    ],
    queryFn: () =>
      getAppConfigSourceFile({
        orgId: org!.id,
        appId: app!.id,
        configId: headConfigId!,
        path: selectedPath!,
      }),
    enabled: needAfter,
  })

  const loadingFile =
    (needBefore && beforeQuery.isPending) || (needAfter && afterQuery.isPending)

  const beforeContent = useMemo(
    () =>
      needBefore && !beforeQuery.isPending
        ? beforeQuery.data?.content
        : undefined,
    [needBefore, beforeQuery.isPending, beforeQuery.data?.content]
  )
  const afterContent = useMemo(
    () =>
      needAfter && !afterQuery.isPending ? afterQuery.data?.content : undefined,
    [needAfter, afterQuery.isPending, afterQuery.data?.content]
  )

  return (
    <BranchRunChanges
      comparison={data}
      isError={isError}
      beforeContent={beforeContent}
      afterContent={afterContent}
      loadingFile={loadingFile}
      selectedPath={selectedPath}
      onSelectPath={setSelectedPath}
      orgId={org?.id}
      appId={app?.id}
      branchId={branchId}
      className={className}
      showRunComparison={showRunComparison}
      repoSlug={repoSlug}
      title={title}
      headerAction={headerAction}
      isPending={isPending}
      scope={scope}
      showConfigChanges={showConfigChanges}
      bare={bare}
    />
  )
}
