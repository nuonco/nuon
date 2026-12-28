import { useState } from 'react'
import {
  ReconcileHistory,
  type IReconcileHistory,
} from './ReconcileHistory'
import {
  cycleTriggerExamples,
  HISTORY_RESOURCES,
  historyEvents,
} from './reconcile-story-fixtures'

export default { title: 'Features / Installs / Reconcile / History' }

const Frame = ({ children }: { children: React.ReactNode }) => (
  <div className="p-6 max-w-3xl">{children}</div>
)

const idleFooter = {
  isError: false,
  hasNextPage: false,
  isFetchingNextPage: false,
  onLoadMore: () => {},
  onRetry: () => {},
}

const History = ({
  filter: filterProp,
  resourceId: resourceProp,
  onFilterChange,
  onResourceChange,
  ...props
}: Partial<IReconcileHistory>) => {
  const [filter, setFilter] = useState(filterProp)
  const [resourceId, setResourceId] = useState(resourceProp)
  return (
    <Frame>
      <ReconcileHistory
        events={historyEvents()}
        resources={HISTORY_RESOURCES}
        workflowHref={(id) => `#/deployments/${id}`}
        footer={idleFooter}
        {...props}
        filter={filterProp ?? filter}
        resourceId={resourceProp ?? resourceId}
        onFilterChange={onFilterChange ?? setFilter}
        onResourceChange={onResourceChange ?? setResourceId}
      />
    </Frame>
  )
}

export const Default = () => <History />

export const Empty = () => <History events={[]} />

export const EmptyFiltered = () => (
  <History events={[]} filter="state-drift" />
)

export const Loading = () => <History events={[]} isLoading />

export const LoadError = () => (
  <History
    events={[]}
    footer={{
      ...idleFooter,
      isError: true,
    }}
  />
)

export const CycleTriggers = () => (
  <History events={cycleTriggerExamples()} resources={[]} />
)

export const Paginated = () => (
  <History
    hasMoreLoaded
    footer={{
      ...idleFooter,
      hasNextPage: true,
    }}
  />
)
