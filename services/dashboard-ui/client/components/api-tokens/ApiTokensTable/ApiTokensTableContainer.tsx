import { useSearchParams } from 'react-router'
import { useQuery } from '@tanstack/react-query'
import { useOrg } from '@/hooks/use-org'
import { listTokens } from '@/lib'
import type { TAPIError } from '@/types'
import { ApiTokensTable, API_TOKENS_TABLE_LIMIT } from './ApiTokensTable'

export const ApiTokensTableContainer = ({
  accountId,
  pollInterval = 20000,
  shouldPoll = true,
}: {
  // Lists one service account's tokens.
  accountId?: string
  pollInterval?: number
  shouldPoll?: boolean
} = {}) => {
  const [searchParams] = useSearchParams()
  const { org } = useOrg()
  const offset = Number(searchParams.get('offset') ?? 0)
  const q = accountId ? '' : (searchParams.get('q') ?? '')

  const query = useQuery({
    queryKey: ['tokens', org.id, { accountId, q, offset }],
    queryFn: () =>
      listTokens({
        orgId: org.id,
        accountId,
        q,
        offset,
        limit: API_TOKENS_TABLE_LIMIT + 1,
      }),
    // Keep the previous page while the next loads, but never another account's
    // tokens: their rows carry a delete action.
    placeholderData: (previous, previousQuery) =>
      (previousQuery?.queryKey[2] as { accountId?: string })?.accountId ===
      accountId
        ? previous
        : undefined,
    refetchInterval: shouldPoll ? pollInterval : false,
  })

  const result = query.data
  const tokens = (result ?? []).slice(0, API_TOKENS_TABLE_LIMIT)
  const hasNext = (result?.length ?? 0) > API_TOKENS_TABLE_LIMIT

  return (
    <ApiTokensTable
      data={tokens}
      isLoading={query.isLoading}
      orgId={org.id}
      error={query.error as TAPIError | null}
      isRetrying={query.isFetching}
      onRetry={() => void query.refetch()}
      forAccount={!!accountId}
      pagination={{ hasNext, offset, limit: API_TOKENS_TABLE_LIMIT }}
    />
  )
}
