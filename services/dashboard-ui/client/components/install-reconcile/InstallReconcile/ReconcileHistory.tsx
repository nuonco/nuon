import { EmptyState } from '@/components/common/EmptyState'
import { Link } from '@/components/common/Link'
import { RadioFilterDropdown } from '@/components/common/RadioFilterDropdown'
import { Text } from '@/components/common/Text'
import { Timeline } from '@/components/common/Timeline'
import { TimelineEvent } from '@/components/common/TimelineEvent'
import { humanize } from '@/utils/string-utils'
import type {
  TInstallDeploymentSummary,
  TInstallReconcileRun,
} from '@/types'
import { CycleEvent } from './CycleEvent'
import { HistoryFooter, type IHistoryFooter } from './HistoryFooter'
import { DRIFT_TYPES } from './reconcile-utils'

export type TReconcileHistoryEvent =
  | TInstallReconcileRun
  | TInstallDeploymentSummary

export interface IReconcileHistory {
  events: TReconcileHistoryEvent[]
  filter?: string
  footer: IHistoryFooter
  hasMoreLoaded?: boolean
  isLoading?: boolean
  onFilterChange: (filter?: string) => void
  onResourceChange: (resourceId?: string) => void
  resourceId?: string
  resources: { value: string; label: string }[]
  workflowHref: (deploymentId: string) => string
}

export const ReconcileHistory = ({
  events,
  filter,
  footer,
  hasMoreLoaded,
  isLoading,
  onFilterChange,
  onResourceChange,
  resourceId,
  resources,
  workflowHref,
}: IReconcileHistory) => (
  <div className="flex flex-col gap-4">
    {(!!events.length || filter || resourceId) && (
      <div className="flex flex-wrap items-center gap-2">
        <Text variant="subtext" theme="neutral" className="mr-auto">
          {events.length} {events.length === 1 ? 'event' : 'events'}
          {hasMoreLoaded ? ' loaded' : ''}
        </Text>
        {resources.length > 0 && (
          <RadioFilterDropdown
            id="reconcile-resource"
            label="Resource"
            selected={resourceId}
            onChange={onResourceChange}
            options={resources}
          />
        )}
        <RadioFilterDropdown
          id="reconcile-changes"
          label="Change type"
          selected={filter}
          onChange={onFilterChange}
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
    {isLoading || events.length ? (
      <Timeline
        isLoading={isLoading}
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
                <Link href={workflowHref(event.id)}>View workflow</Link>
              }
            />
          ) : (
            <CycleEvent run={event} />
          )
        }
      />
    ) : (
      !footer.isError && (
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
    {!isLoading && <HistoryFooter {...footer} label="Load older events" />}
  </div>
)
