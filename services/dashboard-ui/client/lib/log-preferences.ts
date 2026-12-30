import type {
  TLogSort,
  TLogSeverity,
  TLogView,
} from '@/providers/dashboard-preferences-provider'
import {
  DEFAULT_LOG_SEVERITIES,
  DEFAULT_LOG_SORT,
  DEFAULT_LOG_SYSTEM_LOGS,
  DEFAULT_LOG_VIEW,
} from '@/providers/dashboard-preferences-provider'

export const resolveLogSortDirection = (
  searchParams: URLSearchParams,
  preferred: TLogSort = DEFAULT_LOG_SORT
): TLogSort => {
  const sort = searchParams.get('sort')
  if (sort === 'asc' || sort === 'desc') return sort
  return preferred
}

export const resolveLogViewMode = (
  searchParams: URLSearchParams,
  preferred: TLogView = DEFAULT_LOG_VIEW
): TLogView => {
  const view = searchParams.get('view')
  if (view === 'raw' || view === 'structured') return view
  return preferred
}

export const resolveLogSystemLogs = (
  searchParams: URLSearchParams,
  preferred: boolean = DEFAULT_LOG_SYSTEM_LOGS
): boolean => {
  const value = searchParams.get('system_logs')
  if (value === 'true') return true
  if (value === 'false') return false
  return preferred
}

export const resolveLogSeverities = (
  searchParams: URLSearchParams,
  preferred: readonly TLogSeverity[] = DEFAULT_LOG_SEVERITIES
): string[] => {
  const fromURL = searchParams.getAll('severity')
  if (fromURL.length === 0) return [...preferred]
  return fromURL
}
