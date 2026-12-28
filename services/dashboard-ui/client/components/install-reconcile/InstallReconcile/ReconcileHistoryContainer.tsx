import { useState } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { DEPLOYMENT_FILTER_TYPES } from '@/components/installs/DeploymentsList/DeploymentsListPresenter'
import { useInstallPage } from '@/hooks/use-install-path'
import { getReconcileHistory } from '@/lib/ctl-api/installs/install-reconcile'
import { getInstallDeploymentSummaries } from '@/lib/ctl-api/installs/get-install-deployment-summaries'
import { mergeHistory } from './merge-history'
import { ReconcileHistory } from './ReconcileHistory'

const useHistory = (orgId: string, installId: string, resourceId?: string) =>
  useInfiniteQuery({
    queryKey: ['reconcile-history', orgId, installId, 'cycles', resourceId],
    initialPageParam: '',
    queryFn: ({ pageParam }) =>
      getReconcileHistory(orgId, installId, resourceId, pageParam),
    getNextPageParam: (page) => page.next,
    refetchInterval: (query) =>
      query.state.data?.pages[0]?.runs?.[0]?.active ? 15000 : 30000,
  })

export const ReconcileHistoryContainer = () => {
  const { org, install, href } = useInstallPage()
  const [filter, setFilter] = useState<string>()
  const [resourceId, setResourceId] = useState<string>()
  const resources = (install.install_components ?? [])
    .flatMap(({ id, component }) =>
      id && component?.name ? [{ value: id, label: component.name }] : []
    )
    .sort((a, b) => a.label.localeCompare(b.label))
  if (install.sandbox?.id)
    resources.unshift({ value: install.sandbox.id, label: 'sandbox' })
  const resource = resources.find(({ value }) => value === resourceId)?.label
  const cycles = useHistory(org.id, install.id, resourceId)
  const workflows = useInfiniteQuery({
    queryKey: [
      'install-deployments',
      { orgId: org.id, installId: install.id },
      'reconcile-history',
      resource,
    ],
    initialPageParam: '',
    queryFn: ({ pageParam }) =>
      getInstallDeploymentSummaries({
        orgId: org.id,
        installId: install.id,
        type: DEPLOYMENT_FILTER_TYPES.join(','),
        resource,
        cursor: pageParam || undefined,
      }),
    getNextPageParam: (page) => page.next_cursor || undefined,
    refetchInterval: 30000,
  })
  const { events, next } = mergeHistory(
    cycles.data?.pages ?? [],
    workflows.data?.pages ?? [],
    filter
  )
  const history = next === 'workflows' ? workflows : cycles
  const failure = cycles.isError
    ? cycles
    : workflows.isError
      ? workflows
      : undefined
  const footerSource = failure ?? history

  return (
    <ReconcileHistory
      events={events}
      filter={filter}
      resourceId={resourceId}
      resources={resources}
      isLoading={cycles.isLoading || workflows.isLoading}
      hasMoreLoaded={history.hasNextPage}
      onFilterChange={setFilter}
      onResourceChange={setResourceId}
      workflowHref={(deploymentId) => href(`/deployments/${deploymentId}`)}
      footer={{
        isError: footerSource.isError,
        hasNextPage: footerSource.hasNextPage,
        isFetchingNextPage: footerSource.isFetchingNextPage,
        onLoadMore: () => void footerSource.fetchNextPage(),
        onRetry: () =>
          void (footerSource.isFetchNextPageError
            ? footerSource.fetchNextPage()
            : footerSource.refetch()),
      }}
    />
  )
}
