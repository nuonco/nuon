import { useState } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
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
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import { useSurfaces } from '@/hooks/use-surfaces'
import { getReconcileResourceAttempts } from '@/lib/ctl-api/installs/install-reconcile'
import { HistoryFooter } from './HistoryFooter'
import { getStepKind, retryStepName } from '@/utils/workflow-utils'
import { humanize } from '@/utils/string-utils'
import type { TInstallReconcileResource, TInstallReconcileRun } from '@/types'
import { AttemptFailure } from './CycleWorkflows'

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
  const history = useInfiniteQuery({
    queryKey: [
      'reconcile-history',
      orgId,
      installId,
      'attempts',
      resource.id,
      failures,
    ],
    enabled: !!resource.id,
    initialPageParam: '',
    queryFn: ({ pageParam }) =>
      getReconcileResourceAttempts(
        orgId,
        installId,
        resource.id!,
        failures,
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
      a.group_retry_idx,
      getStepKind({ group_idx: a.group_idx, name: retryStepName(a.name) }),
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
            emptyTitle={failures ? 'No failed attempts' : 'No attempts yet'}
            emptyMessage={
              failures
                ? 'Show all attempts to see successful steps.'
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
                    {source ? (() => {
                      const subject = a.run.branch_run?.message
                        ?.split('\n')[0]
                        ?.trim()
                      return (
                        <Link
                          href={source}
                          variant="inline"
                          onClick={() =>
                            removePanel(panel.panelId, panel.panelKey)
                          }
                        >
                          <Text
                            as="span"
                            variant="subtext"
                            family={subject ? undefined : 'mono'}
                          >
                            {subject ||
                              a.run.branch_run?.sha?.slice(0, 8) ||
                              'Branch run'}
                          </Text>
                        </Link>
                      )
                    })() : null}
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
