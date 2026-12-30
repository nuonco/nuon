import type { TLogSort } from '@/providers/dashboard-preferences-provider'
import { DEFAULT_LOG_SORT } from '@/providers/dashboard-preferences-provider'

export const resolveLogSortDirection = (
  searchParams: URLSearchParams,
  preferred: TLogSort = DEFAULT_LOG_SORT
): TLogSort => {
  const sort = searchParams.get('sort')
  if (sort === 'asc' || sort === 'desc') return sort
  return preferred
}
