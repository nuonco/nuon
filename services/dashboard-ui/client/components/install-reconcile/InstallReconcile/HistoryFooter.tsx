import { Button } from '@/components/common/Button'
import { EmptyState } from '@/components/common/EmptyState'

export interface IHistoryFooter {
  isError?: boolean
  hasNextPage?: boolean
  isFetchingNextPage?: boolean
  label?: string
  onLoadMore?: () => void
  onRetry?: () => void
}

export const HistoryFooter = ({
  isError,
  hasNextPage,
  isFetchingNextPage,
  label = 'Load older cycles',
  onLoadMore,
  onRetry,
}: IHistoryFooter) => {
  if (isError)
    return (
      <EmptyState
        variant="diagram"
        size="sm"
        emptyTitle="History failed to load"
        emptyMessage="This is usually temporary. Try again."
        action={onRetry ? <Button onClick={onRetry}>Try again</Button> : null}
      />
    )
  return hasNextPage ? (
    <Button
      className="self-center"
      disabled={isFetchingNextPage}
      onClick={onLoadMore}
    >
      {label}
    </Button>
  ) : null
}
