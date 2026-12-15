import { useState } from 'react'
import {
  useInfiniteQuery,
  type UseInfiniteQueryResult,
} from '@tanstack/react-query'
import { Disclosure } from '@/components/diffs/Disclosure'
import { cycleStatus } from './history-changes'
import { Button } from '@/components/common/Button'
import { EmptyState } from '@/components/common/EmptyState'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { RadioFilterDropdown } from '@/components/common/RadioFilterDropdown'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Timeline } from '@/components/common/Timeline'
import { TimelineEvent } from '@/components/common/TimelineEvent'
import { DEPLOYMENT_FILTER_TYPES } from '@/components/installs/DeploymentsList/DeploymentsListPresenter'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import { useInstallPage } from '@/hooks/use-install-path'
import { useSurfaces } from '@/hooks/use-surfaces'
import { getReconcileHistory } from '@/lib/ctl-api/installs/install-reconcile'
import { getInstallDeploymentSummaries } from '@/lib/ctl-api/installs/get-install-deployment-summaries'
import { humanize } from '@/utils/string-utils'
import { mergeHistory } from './merge-history'
import type { TInstallReconcileResource, TInstallReconcileRun } from '@/types'
import { AttemptFailure, CycleEvent } from './CycleEvent'
import { DRIFT_TYPES } from './reconcile-utils'

const useHistory = (
  orgId: string,
  installId: string,
  filters: Parameters<typeof getReconcileHistory>[2]
) =>
  useInfiniteQuery({
    queryKey: ['reconcile-history', orgId, installId, filters],
    initialPageParam: '',
    queryFn: ({ pageParam }) =>
      getReconcileHistory(orgId, installId, filters, pageParam),
    getNextPageParam: (page) => page.next,
    refetchInterval: (query) =>
      query.state.data?.pages[0]?.runs?.[0]?.active
        ? 15000
        : filters.summary
          ? 30000
          : false,
  })

const HistoryFooter = ({
  history,
  label = 'Load older cycles',
}: {
  history: UseInfiniteQueryResult
  label?: string
}) => {
  if (history.isError)
    return (
      <EmptyState
        variant="diagram"
        size="sm"
        emptyTitle="History failed to load"
        emptyMessage="This is usually temporary. Try again."
        action={
          <Button
            onClick={() =>
              void (history.isFetchNextPageError
                ? history.fetchNextPage()
                : history.refetch())
            }
          >
            Try again
          </Button>
        }
      />
    )
  return history.hasNextPage ? (
    <Button
      className="self-center"
      disabled={history.isFetchingNextPage}
      onClick={() => void history.fetchNextPage()}
    >
      {label}
    </Button>
  ) : null
}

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
  const cycles = useHistory(org.id, install.id, { resourceId, summary: true })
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
                title={`Workflow: ${event.title}`}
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

interface IAttempts extends Omit<IPanel, 'resource'> {
  resource: TInstallReconcileResource
  orgId: string
  installId: string
  sourceHref: (run: TInstallReconcileRun) => string | undefined
  openAttempt: (workflow: string, step: string) => void
}

export const ResourceAttempts = ({
  resource,
  orgId,
  installId,
  sourceHref,
  openAttempt,
  ...panel
}: IAttempts) => {
  const { removePanel } = useSurfaces()
  const [failures, setFailures] = useState(!!resource.failure_count)
  const history = useHistory(orgId, installId, {
    resourceId: resource.id,
  })
  const attempts =
    history.data?.pages
      .flatMap(
        (page) =>
          page.runs?.flatMap(
            (run) =>
              run.attempts?.map((attempt) => ({
                ...attempt,
                run,
              })) ?? []
          ) ?? []
      )
      .sort((a, b) => Date.parse(b.created_at!) - Date.parse(a.created_at!)) ??
    []
  const groups = Object.groupBy(attempts, (a) =>
    JSON.stringify([
      a.workflow_id,
      a.group_idx,
      a.group_retry_idx,
      a.name?.replace(/\s+\(retry \d+\)$/, ''),
    ])
  )
  const events = Object.values(groups)
    .flatMap((group) => {
      const rows = group ?? []
      const results: ((typeof rows)[number] & { retries: typeof rows })[] = []
      for (const row of rows) {
        const latest = results.at(-1)
        if (row.automatic && latest) latest.retries.push(row)
        else results.push({ ...row, retries: [] })
      }
      return results
    })
    .filter((a) => !failures || a.failed)
    .sort((a, b) => Date.parse(b.created_at!) - Date.parse(a.created_at!))
  const viewStep = (a: (typeof attempts)[number]) => (
    <Button
      size="sm"
      onClick={() => {
        removePanel(panel.panelId, panel.panelKey)
        openAttempt(a.workflow_id!, a.step_id!)
      }}
    >
      View step
    </Button>
  )
  return (
    <Panel {...panel} heading={resource.name} size="half">
      <div className="flex flex-col gap-6">
        <div className="grid grid-cols-2 gap-4">
          <LabeledValue label="Last applied">
            {resource.applied_deploy_at ? (
              <Time variant="subtext" time={resource.applied_deploy_at} />
            ) : (
              <Text variant="subtext">No recorded deployment</Text>
            )}
          </LabeledValue>
          <LabeledValue label="Last drift scan">
            {resource.state_checked_at ? (
              <Time variant="subtext" time={resource.state_checked_at} />
            ) : (
              <Text variant="subtext">Never</Text>
            )}
          </LabeledValue>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Text weight="strong">
            {failures
              ? `${resource.failure_count} failed ${resource.failure_count === 1 ? 'attempt' : 'attempts'}`
              : 'Attempts'}
          </Text>
          {resource.failure_count ? (
            <RadioFilterDropdown
              id={`attempts-${resource.id}`}
              label="Show"
              selected={failures ? 'failed' : undefined}
              onChange={(value) => setFailures(value === 'failed')}
              options={[{ value: 'failed', label: 'Failed only' }]}
            />
          ) : null}
        </div>
        {history.isSuccess && !events.length ? (
          <EmptyState
            variant="table"
            size="sm"
            emptyTitle={
              failures ? 'No failures in these cycles' : 'No attempts yet'
            }
            emptyMessage={
              failures
                ? 'Show all attempts or load earlier cycles.'
                : 'Attempts appear here once a reconcile reaches this resource.'
            }
          />
        ) : null}
        <Timeline
          events={events}
          isLoading={history.isLoading}
          pagination={{ offset: 0, limit: 10, hasNext: false }}
          getEventKey={(a) => a.step_id!}
          renderEvent={(a) => {
            const source = sourceHref(a.run)
            return (
              <TimelineEvent
                createdAt={a.created_at!}
                status={a.failed ? 'error' : (a.status ?? 'unknown')}
                title={humanize(a.name || 'Step')}
                actions={viewStep(a)}
                caption={`${a.failed ? 'Failed' : cycleStatus(a.status)} · Cycle: ${cycleStatus(a.run.status)}`}
                underline={
                  <div className="flex min-w-0 flex-col items-start gap-1">
                    {a.failure && <AttemptFailure message={a.failure} />}
                    {source ? (
                      <Link
                        href={source}
                        variant="inline"
                        onClick={() =>
                          removePanel(panel.panelId, panel.panelKey)
                        }
                      >
                        <Text as="span" variant="subtext" family="mono">
                          {a.run.branch_run?.sha?.slice(0, 8) || 'Branch run'}
                        </Text>
                      </Link>
                    ) : null}
                    {a.retries.length > 0 && (
                      <Disclosure
                        title={`${a.retries.length} automatic ${a.retries.length === 1 ? 'retry' : 'retries'}`}
                      >
                        {a.retries.map((r) => (
                          <div
                            key={r.step_id}
                            className="flex flex-wrap items-center gap-2"
                          >
                            <Time time={r.created_at} variant="subtext" />
                            {r.failure ? (
                              <AttemptFailure message={r.failure} />
                            ) : (
                              <Text variant="subtext">
                                {cycleStatus(r.status)}
                              </Text>
                            )}
                            {viewStep(r)}
                          </div>
                        ))}
                      </Disclosure>
                    )}
                  </div>
                }
              />
            )
          }}
        />
        <HistoryFooter history={history} />
      </div>
    </Panel>
  )
}
