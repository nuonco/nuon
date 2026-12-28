import { useState } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { getReconcileResourceAttempts } from '@/lib/ctl-api/installs/install-reconcile'
import { getStepKind, retryStepName } from '@/utils/workflow-utils'
import {
  ResourceAttempts,
  type IResourceAttempts,
  type TResourceAttempt,
} from './ResourceAttempts'

export interface IResourceAttemptsContainer
  extends Omit<
    IResourceAttempts,
    | 'events'
    | 'historyFooter'
    | 'isLoading'
    | 'isSuccess'
    | 'onStatusFilterChange'
    | 'statusFilter'
  > {
  orgId: string
  installId: string
}

export const ResourceAttemptsContainer = ({
  orgId,
  installId,
  resource,
  ...panel
}: IResourceAttemptsContainer) => {
  const [statusFilter, setStatusFilter] = useState<Set<string>>(new Set())
  const history = useInfiniteQuery({
    queryKey: [
      'reconcile-history',
      orgId,
      installId,
      'attempts',
      resource.id,
    ],
    enabled: !!resource.id,
    initialPageParam: '',
    queryFn: ({ pageParam }) =>
      getReconcileResourceAttempts(
        orgId,
        installId,
        resource.id!,
        false,
        pageParam
      ),
    getNextPageParam: (page) => page.next,
    refetchInterval: (query) =>
      query.state.data?.pages[0]?.runs?.[0]?.active ? 15000 : false,
  })
  const attempts =
    history.data?.pages
      .flatMap(
        (page) =>
          page.runs?.flatMap(
            (run) =>
              run.attempts?.map(
                (attempt): TResourceAttempt => ({
                  ...attempt,
                  run,
                })
              ) ?? []
          ) ?? []
      )
      .sort((a, b) => Date.parse(b.created_at!) - Date.parse(a.created_at!)) ??
    []
  const groups = Object.groupBy(attempts, (a) =>
    JSON.stringify([
      a.workflow_id,
      a.group_retry_idx,
      getStepKind({ group_idx: a.group_idx, name: retryStepName(a.name) }),
    ])
  )
  const events = Object.values(groups)
    .flatMap((group) => {
      const rows = group ?? []
      const results: (TResourceAttempt & { retries: TResourceAttempt[] })[] =
        []
      for (const row of rows) {
        const latest = results.at(-1)
        if (row.automatic && latest) latest.retries.push(row)
        else results.push({ ...row, retries: [] })
      }
      return results
    })
    .sort((a, b) => Date.parse(b.created_at!) - Date.parse(a.created_at!))

  return (
    <ResourceAttempts
      {...panel}
      resource={resource}
      events={events}
      statusFilter={statusFilter}
      onStatusFilterChange={setStatusFilter}
      isLoading={history.isLoading}
      isSuccess={history.isSuccess}
      historyFooter={{
        isError: history.isError,
        hasNextPage: history.hasNextPage,
        isFetchingNextPage: history.isFetchingNextPage,
        onLoadMore: () => void history.fetchNextPage(),
        onRetry: () =>
          void (history.isFetchNextPageError
            ? history.fetchNextPage()
            : history.refetch()),
      }}
    />
  )
}
