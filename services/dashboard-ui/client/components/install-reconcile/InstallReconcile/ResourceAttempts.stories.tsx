import { useState } from 'react'
import { PanelStory } from '@/components/__stories__/helpers'
import {
  ResourceAttempts,
  type IResourceAttempts,
} from './ResourceAttempts'
import {
  apiResource,
  attemptEvents,
  longFailureEvent,
} from './reconcile-story-fixtures'

export default { title: 'Features / Installs / Reconcile / Attempts' }

const idleFooter = {
  isError: false,
  hasNextPage: false,
  isFetchingNextPage: false,
  onLoadMore: () => {},
  onRetry: () => {},
}

const Attempts = ({
  statusFilter: statusProp,
  onStatusFilterChange,
  ...props
}: Partial<IResourceAttempts> = {}) => {
  const [statusFilter, setStatusFilter] = useState(
    statusProp ?? new Set<string>()
  )
  return (
    <ResourceAttempts
      resource={apiResource()}
      events={attemptEvents()}
      isSuccess
      openAttempt={() => {}}
      sourceHref={(run) =>
        run.branch_run ? `#/branch-runs/${run.branch_run.run_id}` : undefined
      }
      historyFooter={idleFooter}
      {...props}
      statusFilter={statusProp ?? statusFilter}
      onStatusFilterChange={onStatusFilterChange ?? setStatusFilter}
    />
  )
}

export const Default = () => (
  <PanelStory label="Open attempts">
    <Attempts />
  </PanelStory>
)

export const FailedFilter = () => (
  <PanelStory label="Open failed attempts">
    <Attempts statusFilter={new Set(['failed'])} />
  </PanelStory>
)

export const Empty = () => (
  <PanelStory label="Open empty attempts">
    <Attempts
      resource={apiResource({ failure_count: undefined })}
      events={[]}
      isSuccess
    />
  </PanelStory>
)

export const EmptyFiltered = () => (
  <PanelStory label="Open empty filtered attempts">
    <Attempts
      statusFilter={new Set(['succeeded'])}
      events={attemptEvents().filter((event) => event.failed)}
      isSuccess
    />
  </PanelStory>
)

export const Loading = () => (
  <PanelStory label="Open loading attempts">
    <Attempts events={[]} isLoading isSuccess={false} />
  </PanelStory>
)

export const LoadError = () => (
  <PanelStory label="Open attempts error">
    <Attempts
      events={[]}
      isSuccess={false}
      historyFooter={{ ...idleFooter, isError: true }}
    />
  </PanelStory>
)

export const LongFailure = () => (
  <PanelStory label="Open long failure">
    <Attempts
      resource={apiResource({ failure_count: 1 })}
      events={[longFailureEvent()]}
    />
  </PanelStory>
)

export const NeverApplied = () => (
  <PanelStory label="Open never-applied attempts">
    <Attempts
      resource={apiResource({
        applied_deploy_at: undefined,
        state_checked_at: undefined,
        failure_count: undefined,
      })}
      events={[]}
      isSuccess
    />
  </PanelStory>
)
