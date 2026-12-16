import { useState } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { EmptyState } from '@/components/common/EmptyState'
import { Link } from '@/components/common/Link'
import { RadioFilterDropdown } from '@/components/common/RadioFilterDropdown'
import { Text } from '@/components/common/Text'
import { Timeline } from '@/components/common/Timeline'
import { TimelineEvent } from '@/components/common/TimelineEvent'
import { DEPLOYMENT_FILTER_TYPES } from '@/components/installs/DeploymentsList/DeploymentsListPresenter'
import { useInstallPage } from '@/hooks/use-install-path'
import { getReconcileHistory } from '@/lib/ctl-api/installs/install-reconcile'
import { getInstallDeploymentSummaries } from '@/lib/ctl-api/installs/get-install-deployment-summaries'
import { humanize } from '@/utils/string-utils'
import { mergeHistory } from './merge-history'
import { CycleEvent } from './CycleEvent'
import { HistoryFooter } from './HistoryFooter'
import { DRIFT_TYPES } from './reconcile-utils'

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

export const ReconcileHistory = () => {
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
  const loading = cycles.isLoading || workflows.isLoading
  const failure = cycles.isError
    ? cycles
    : workflows.isError
      ? workflows
      : undefined
  return (
    <div className="flex flex-col gap-4">
      {(!!events.length || filter || resourceId) && (
        <div className="flex flex-wrap items-center gap-2">
          <Text variant="subtext" theme="neutral" className="mr-auto">
            {events.length} {events.length === 1 ? 'event' : 'events'}
            {history.hasNextPage ? ' loaded' : ''}
          </Text>
          {resources.length > 0 && (
            <RadioFilterDropdown
              id="reconcile-resource"
              label="Resource"
              selected={resourceId}
              onChange={setResourceId}
              options={resources}
            />
          )}
          <RadioFilterDropdown
            id="reconcile-changes"
            label="Change type"
            selected={filter}
            onChange={setFilter}
            options={[
              { value: 'workflow', label: 'Standalone workflows' },
              ...DRIFT_TYPES.map(({ key, label }) => ({
                value: key,
                label,
              })),
            ]}
          />
        </div>
      )}
      {loading || events.length ? (
        <Timeline
          isLoading={loading}
          events={events}
          getEventKey={(run) => run.id!}
          pagination={{ offset: 0, limit: 10, hasNext: false }}
          renderEvent={(event) =>
            'steps' in event ? (
              <TimelineEvent
                title={event.title}
                badge={{ children: 'Workflow' }}
                createdAt={event.created_at}
                status={event.status}
                caption={humanize(event.status)}
                actions={
                  <Link href={href(`/deployments/${event.id}`)}>
                    View workflow
                  </Link>
                }
              />
            ) : (
              <CycleEvent run={event} />
            )
          }
        />
      ) : (
        !failure && (
          <EmptyState
            emptyTitle={
              filter || resourceId ? 'No matching events' : 'No history yet'
            }
            emptyMessage={
              filter || resourceId
                ? 'Clear the filters to see all events.'
                : 'Reconcile cycles and deployment workflows will appear here.'
            }
          />
        )
      )}
      {!loading && (
        <HistoryFooter history={failure ?? history} label="Load older events" />
      )}
    </div>
  )
}
