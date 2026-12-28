import { cycleStatus } from './history-changes'
import { Button } from '@/components/common/Button'
import { CheckboxFilterDropdown } from '@/components/common/CheckboxFilterDropdown'
import { EmptyState } from '@/components/common/EmptyState'
import { Expand } from '@/components/common/Expand'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Timeline } from '@/components/common/Timeline'
import { TimelineEvent } from '@/components/common/TimelineEvent'
import { Panel, type IPanel } from '@/components/surfaces/Panel'
import { useSurfaces } from '@/hooks/use-surfaces'
import { HistoryFooter, type IHistoryFooter } from './HistoryFooter'
import { humanize } from '@/utils/string-utils'
import type { TInstallReconcileResource, TInstallReconcileRun } from '@/types'
import { AttemptFailure } from './CycleWorkflows'

export type TResourceAttempt = NonNullable<
  TInstallReconcileRun['attempts']
>[number] & {
  run: TInstallReconcileRun
}

export type TResourceAttemptEvent = TResourceAttempt & {
  retries: TResourceAttempt[]
}

export const ATTEMPT_STATUS_OPTIONS = [
  { value: 'failed', label: 'Failed' },
  { value: 'succeeded', label: 'Succeeded' },
] as const

export interface IResourceAttempts extends Omit<IPanel, 'resource'> {
  events: TResourceAttemptEvent[]
  historyFooter: IHistoryFooter
  isLoading?: boolean
  isSuccess?: boolean
  onStatusFilterChange: (selected: Set<string>) => void
  openAttempt: (workflow: string, step: string) => void
  resource: TInstallReconcileResource
  sourceHref: (run: TInstallReconcileRun) => string | undefined
  statusFilter: Set<string>
}

export const ResourceAttempts = ({
  events,
  historyFooter,
  isLoading,
  isSuccess,
  onStatusFilterChange,
  openAttempt,
  resource,
  sourceHref,
  statusFilter,
  ...panel
}: IResourceAttempts) => {
  const { removePanel } = useSurfaces()
  const filtered = events.filter((event) => {
    if (!statusFilter.size) return true
    if (event.failed && statusFilter.has('failed')) return true
    if (!event.failed && statusFilter.has('succeeded')) return true
    return false
  })
  const viewStep = (a: TResourceAttempt, compact = false) => (
    <Button
      size={compact ? 'sm' : undefined}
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
            {filtered.length}{' '}
            {filtered.length === 1 ? 'attempt' : 'attempts'}
            {statusFilter.size ? ' matching' : ''}
          </Text>
          <CheckboxFilterDropdown
            id={`attempts-status-${resource.id}`}
            label="Status"
            options={[...ATTEMPT_STATUS_OPTIONS]}
            selected={statusFilter}
            onChange={onStatusFilterChange}
          />
        </div>
        {isSuccess && !filtered.length ? (
          <EmptyState
            variant="table"
            size="sm"
            emptyTitle={
              statusFilter.size || events.length
                ? 'No matching attempts'
                : 'No attempts yet'
            }
            emptyMessage={
              statusFilter.size || events.length
                ? 'Clear the status filter to see all attempts.'
                : 'Attempts appear here once a reconcile reaches this resource.'
            }
          />
        ) : null}
        <Timeline
          events={filtered}
          isLoading={isLoading}
          pagination={{ offset: 0, limit: 10, hasNext: false }}
          getEventKey={(a) => a.step_id!}
          renderEvent={(a) => {
            const source = sourceHref(a.run)
            const subject = a.run.branch_run?.message?.split('\n')[0]?.trim()
            return (
              <TimelineEvent
                createdAt={a.created_at!}
                status={a.failed ? 'error' : (a.status ?? 'unknown')}
                title={humanize(a.name || 'Step')}
                actions={viewStep(a)}
                caption={`${a.failed ? 'Failed' : cycleStatus(a.status)} · Cycle: ${cycleStatus(a.run.status)}`}
                underline={
                  <div className="flex flex-col gap-1">
                    {a.failure ? <AttemptFailure message={a.failure} /> : null}
                    {source ? (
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
                    ) : null}
                    {a.retries.length > 0 ? (
                      <Expand
                        id={`attempt-retries-${a.step_id}`}
                        isIconBeforeHeading
                        headerClassName="!px-0 !py-1 !justify-start"
                        heading={
                          <Text variant="subtext" theme="neutral">
                            {a.retries.length} automatic{' '}
                            {a.retries.length === 1 ? 'retry' : 'retries'}
                          </Text>
                        }
                      >
                        <div className="flex flex-col gap-3 pb-2 pl-6 pt-2">
                          {a.retries.map((r) => (
                            <div
                              key={r.step_id}
                              className="flex flex-wrap items-start justify-between gap-3"
                            >
                              <div className="flex min-w-0 flex-1 flex-col gap-1">
                                <Time
                                  time={r.created_at}
                                  variant="subtext"
                                  format="relative"
                                />
                                {r.failure ? (
                                  <AttemptFailure message={r.failure} />
                                ) : (
                                  <Text variant="subtext" theme="neutral">
                                    {cycleStatus(r.status)}
                                  </Text>
                                )}
                              </div>
                              {viewStep(r, true)}
                            </div>
                          ))}
                        </div>
                      </Expand>
                    ) : null}
                  </div>
                }
              />
            )
          }}
        />
        <HistoryFooter {...historyFooter} />
      </div>
    </Panel>
  )
}
