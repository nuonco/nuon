import { type UseInfiniteQueryResult } from '@tanstack/react-query'
import { Button } from '@/components/common/Button'
import { EmptyState } from '@/components/common/EmptyState'

export const HistoryFooter = ({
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
