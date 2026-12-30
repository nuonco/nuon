import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  useRef,
  type ReactNode,
} from 'react'
import { useSearchParams } from 'react-router'
import { useOrg } from '@/hooks/use-org'
import { usePanelVisibility } from '@/hooks/use-panel-visibility'
import { buildServerFilters } from '@/hooks/use-log-filters'
import { LogsPageSkeleton } from '@/components/log-stream/SSELogs'
import { getLogStreamLogs, logFiltersToQuery } from '@/lib'
import type { TLogStreamFilters } from '@/lib/ctl-api/log-streams/get-log-stream-logs'
import { resolveLogSortDirection } from '@/lib/log-preferences'
import {
  DashboardPreferencesContext,
  DEFAULT_LOG_SEVERITIES,
  DEFAULT_LOG_SORT,
  DEFAULT_LOG_SYSTEM_LOGS,
} from '@/providers/dashboard-preferences-provider'
import type { TOTELLog, TAPIError } from '@/types'

type ConnectionState =
  | 'disconnected'
  | 'connecting'
  | 'connected'
  | 'reconnecting'

export type LogStreamContextValue = {
  logs: TOTELLog[]
  logStreamId: string
  runnerJobId?: string
  lockSystemLogs?: boolean
  isLoading: boolean
  isCatchingUp: boolean
  error: TAPIError | null
  connectionState: ConnectionState
}

export const LogStreamContext = createContext<
  LogStreamContextValue | undefined
>(undefined)

export function LogStreamProvider({
  children,
  logStreamId,
  runnerJobId,
  renderWhilePending = false,
  lockSystemLogs = false,
}: {
  children: ReactNode
  logStreamId?: string
  runnerJobId?: string
  renderWhilePending?: boolean
  lockSystemLogs?: boolean
}) {
  const { org } = useOrg()
  const isPanelTop = usePanelVisibility()
  const [searchParams] = useSearchParams()
  const preferences = useContext(DashboardPreferencesContext)
  const preferredSeverities =
    preferences?.logSeverities ?? DEFAULT_LOG_SEVERITIES
  const preferredSystemLogs =
    preferences?.logSystemLogs ?? DEFAULT_LOG_SYSTEM_LOGS
  const isNewestFirst =
    resolveLogSortDirection(
      searchParams,
      preferences?.logSort ?? DEFAULT_LOG_SORT
    ) === 'desc'

  // Effective filter set from the URL, applied server-side by the ctl-api
  // read/tail endpoints. Compared via its serialized form so unrelated URL
  // changes don't reconnect the stream.
  const serverFiltersRef = useRef<TLogStreamFilters>({})
  const sseQuery = useMemo(() => {
    const filters = buildServerFilters(searchParams, {
      lockSystemLogs,
      preferredSeverities,
      preferredSystemLogs,
    })
    if (runnerJobId) filters.runner_job_id = runnerJobId
    serverFiltersRef.current = filters
    // q stays client-side for the live stream — sending it here would
    // reconnect the SSE and re-drain the tail on every keystroke. The
    // seed read and download keep it as one-shot server-side filters.
    const sseFilters = { ...filters }
    delete sseFilters.q
    return logFiltersToQuery(sseFilters)
  }, [
    searchParams,
    runnerJobId,
    lockSystemLogs,
    preferredSeverities,
    preferredSystemLogs,
  ])

  const [logs, setLogs] = useState<TOTELLog[]>([])
  const [connectionState, setConnectionState] =
    useState<ConnectionState>('disconnected')
  const [error, setError] = useState<TAPIError | null>(null)
  const [isCatchingUp, setIsCatchingUp] = useState(false)

  const seenIdsRef = useRef(new Set<string>())
  const eventSourceRef = useRef<EventSource | null>(null)
  const reconnectTimeoutRef = useRef<NodeJS.Timeout | null>(null)
  const isCompleteRef = useRef(false)
  const reconnectAttemptRef = useRef(0)
  const connStateRef = useRef<ConnectionState>('disconnected')
  const seedRequestedRef = useRef(false)
  const finalSyncRequestedRef = useRef(false)
  const isNewestFirstRef = useRef(isNewestFirst)
  const logStreamIdRef = useRef(logStreamId)

  useEffect(() => {
    isNewestFirstRef.current = isNewestFirst
  }, [isNewestFirst])

  const appendLogs = useCallback((incoming: TOTELLog[]) => {
    const unique = incoming.filter((log) => {
      if (seenIdsRef.current.has(log.id)) return false
      seenIdsRef.current.add(log.id)
      return true
    })
    if (unique.length > 0) {
      setLogs((prev) => [...prev, ...unique])
    }
  }, [])

  // The stream itself must stay ASC: the tail cursor only moves forward, so an
  // `order=desc` stream would page backwards into history and never surface new
  // lines on a running job. Instead fetch the newest page once, so newest-first
  // has a correct top immediately and the ASC stream backfills below it.
  const seedNewestPage = useCallback(
    (streamId: string, orgId: string) => {
      if (seedRequestedRef.current || !isNewestFirstRef.current) return
      seedRequestedRef.current = true

      getLogStreamLogs({
        logStreamId: streamId,
        orgId,
        order: 'desc',
        filters: serverFiltersRef.current,
      })
        .then((newest) => {
          if (streamId !== logStreamIdRef.current) return
          if (!Array.isArray(newest)) return
          appendLogs(newest)
        })
        .catch(() => {})
    },
    [appendLogs]
  )

  const fetchFreshestLogs = useCallback(
    (streamId: string, orgId: string) => {
      if (finalSyncRequestedRef.current) return
      finalSyncRequestedRef.current = true

      getLogStreamLogs({
        logStreamId: streamId,
        orgId,
        order: 'desc',
        filters: serverFiltersRef.current,
      })
        .then((newest) => {
          if (streamId !== logStreamIdRef.current) return
          if (!Array.isArray(newest)) return
          appendLogs(newest)
        })
        .catch(() => {})
    },
    [appendLogs]
  )

  const setConnState = (state: ConnectionState) => {
    if (connStateRef.current === state) return
    connStateRef.current = state
    setConnectionState(state)
  }

  const disconnect = useCallback(() => {
    if (eventSourceRef.current) {
      eventSourceRef.current.close()
      eventSourceRef.current = null
    }
    if (reconnectTimeoutRef.current) {
      clearTimeout(reconnectTimeoutRef.current)
      reconnectTimeoutRef.current = null
    }
    setConnState('disconnected')
  }, [])

  const connectSSE = useCallback(() => {
    if (!logStreamId || !org?.id) return
    if (eventSourceRef.current) return

    setConnState('connecting')
    setError(null)

    const url = `/api/orgs/${org.id}/log-streams/${logStreamId}/logs/sse${sseQuery ? `?${sseQuery}` : ''}`
    const eventSource = new EventSource(url)
    eventSourceRef.current = eventSource

    eventSource.onmessage = (event) => {
      try {
        const newLogs: TOTELLog[] = JSON.parse(event.data)
        appendLogs(newLogs)
        setConnState('connected')
        reconnectAttemptRef.current = 0
      } catch {
        setError({
          error: 'Failed to parse log data',
          description:
            'The log data received from the server could not be parsed as valid JSON',
          user_error: false,
        })
      }
    }

    eventSource.addEventListener('status', (event: MessageEvent) => {
      if (event.data === 'catching-up') {
        setIsCatchingUp(true)
        seedNewestPage(logStreamId, org.id)
      } else if (event.data === 'live') {
        setIsCatchingUp(false)
      } else if (event.data === 'complete') {
        isCompleteRef.current = true
        setIsCatchingUp(false)
        eventSource.close()
        eventSourceRef.current = null
        setConnState('disconnected')
        fetchFreshestLogs(logStreamId, org.id)
      }
    })

    eventSource.addEventListener('error', (event: MessageEvent) => {
      try {
        const errorData = JSON.parse(event.data)
        setError({
          error: errorData.error || 'Server error occurred',
          description:
            errorData.description ||
            'An error was received from the log streaming server',
          user_error: errorData.user_error || false,
          meta: errorData.meta,
        })
      } catch {
        setError({
          error: 'Server error occurred',
          description:
            'Failed to parse error message from the log streaming server',
          user_error: false,
        })
      }
    })

    eventSource.onerror = () => {
      eventSource.close()
      eventSourceRef.current = null

      if (isCompleteRef.current) return

      setConnState('reconnecting')
      const backoffDelay = Math.min(
        1000 * Math.pow(2, reconnectAttemptRef.current),
        30000
      )
      reconnectAttemptRef.current += 1

      reconnectTimeoutRef.current = setTimeout(() => {
        connectSSE()
      }, backoffDelay)
    }

    eventSource.onopen = () => {
      setConnState('connected')
      setError(null)
      reconnectAttemptRef.current = 0
    }
  }, [
    logStreamId,
    org?.id,
    sseQuery,
    appendLogs,
    seedNewestPage,
    fetchFreshestLogs,
  ])

  useEffect(() => {
    if (!logStreamId || !org?.id) return

    isCompleteRef.current = false
    reconnectAttemptRef.current = 0
    seedRequestedRef.current = false
    finalSyncRequestedRef.current = false
    logStreamIdRef.current = logStreamId
    seenIdsRef.current = new Set()
    setLogs([])
    setError(null)
    setIsCatchingUp(false)

    connectSSE()
    return () => {
      disconnect()
    }
  }, [logStreamId, org?.id, runnerJobId, sseQuery])

  useEffect(() => {
    if (!logStreamId || !org?.id) return
    if (isPanelTop) {
      if (!isCompleteRef.current) connectSSE()
    } else {
      disconnect()
    }
  }, [isPanelTop, logStreamId, org?.id, connectSSE, disconnect])

  // Switching to newest-first while a long catch-up is still draining needs the
  // same seed; the `catching-up` event has already come and gone by then.
  useEffect(() => {
    if (!logStreamId || !org?.id || !isNewestFirst || !isCatchingUp) return
    seedNewestPage(logStreamId, org.id)
  }, [logStreamId, org?.id, isNewestFirst, isCatchingUp, seedNewestPage])

  if (!logStreamId) {
    if (!renderWhilePending) return <LogsPageSkeleton />
    return (
      <LogStreamContext.Provider
        value={{
          logs: [],
          logStreamId: '',
          runnerJobId,
          lockSystemLogs,
          isLoading: false,
          isCatchingUp: false,
          error: null,
          connectionState: 'disconnected',
        }}
      >
        {children}
      </LogStreamContext.Provider>
    )
  }

  const isLoading =
    (logs.length === 0 && connectionState === 'connecting') ||
    connectionState === 'reconnecting'

  return (
    <LogStreamContext.Provider
      value={{
        logs,
        logStreamId,
        runnerJobId,
        lockSystemLogs,
        isLoading,
        isCatchingUp,
        error,
        connectionState,
      }}
    >
      {children}
    </LogStreamContext.Provider>
  )
}
