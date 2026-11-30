import { useEffect, useRef, memo, type ReactNode, type Ref } from 'react'
import { Button } from '@/components/common/Button'
import { EmptyState } from '@/components/common/EmptyState'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import type { TOTELLog } from '@/types'
import type { TLogFiltersProps } from '@/hooks/use-log-filters'
import { cn } from '@/utils/classnames'
import { LogSeverity } from '../LogSeverity'
import { LogLineSkeleton } from '../LogLine'
import { Skeleton } from '@/components/common/Skeleton'
import { LogFilters } from '../log-filters/LogFilters'
import { WaitingForLogs } from '../WaitingForLogs'
import { getSeverityTextClasses } from '@/utils/log-stream-utils'

export const LogsSkeleton = () => {
  return Array.from({ length: 20 }).map((_, idx) => (
    <LogLineSkeleton key={`log-line-${idx}`} />
  ))
}

export const LogsPageSkeleton = () => {
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col flex-auto">
        <div className="border-b">
          <div className="flex items-center justify-between gap-4 py-4 w-full">
            <Skeleton height="36px" width="240px" />
            <div className="flex items-center gap-2">
              <Skeleton height="36px" width="100px" />
              <Skeleton height="36px" width="100px" />
            </div>
          </div>
          <div className="grid grid-cols-[3rem_15rem_8rem_1fr] gap-6 py-2">
            <Skeleton height="14px" width="3rem" />
            <Skeleton height="14px" width="4rem" />
            <Skeleton height="14px" width="3rem" />
            <Skeleton height="14px" width="4rem" />
          </div>
        </div>
        <div className="flex flex-col divide-y">
          <LogsSkeleton />
        </div>
      </div>
    </div>
  )
}

export interface ILogScrollBody {
  id?: string
  className?: string
  ref?: Ref<HTMLElement>
  onScroll?: () => void
  overlay?: ReactNode
}

interface ISSELogs {
  filterClassName?: string
  filteredLogs: TOTELLog[] | undefined
  filters: TLogFiltersProps
  activeLog: TOTELLog | undefined
  handleActiveLog: (logId: string) => void
  isLoading: boolean
  isConnected: boolean
  deepLinkLogId?: string | null
  scrollBody?: ILogScrollBody
}

export const SSELogs = ({
  filterClassName = 'top-0',
  filteredLogs,
  filters,
  activeLog,
  handleActiveLog,
  isLoading,
  isConnected,
  deepLinkLogId,
  scrollBody,
}: ISSELogs) => {
  const deepLinkHandledRef = useRef(false)

  useEffect(() => {
    if (deepLinkHandledRef.current || !filteredLogs?.length) return
    if (!deepLinkLogId) return

    const idx = filteredLogs.findIndex(l => l.id === deepLinkLogId)
    if (idx === -1) return

    deepLinkHandledRef.current = true
    handleActiveLog(deepLinkLogId)
    const el = document.getElementById(`log-${deepLinkLogId}`)
    el?.scrollIntoView({ behavior: 'smooth', block: 'center' })
  }, [filteredLogs, deepLinkLogId, handleActiveLog])

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col flex-auto">
        <div
          className={cn('@container sticky bg-background border-b z-10', filterClassName)}
        >
          <div className="flex items-center gap-4">
            <LogFilters filters={filters} />
          </div>
        </div>

        <LogBody
          scrollBody={scrollBody}
          filteredLogs={filteredLogs}
          filters={filters}
          activeLog={activeLog}
          handleActiveLog={handleActiveLog}
          isLoading={isLoading}
          isConnected={isConnected}
        />
      </div>
    </div>
  )
}

const LogBody = ({
  scrollBody,
  filteredLogs,
  filters,
  activeLog,
  handleActiveLog,
  isLoading,
  isConnected,
}: {
  scrollBody?: ILogScrollBody
  filteredLogs: TOTELLog[] | undefined
  filters: TLogFiltersProps
  activeLog: TOTELLog | undefined
  handleActiveLog: (logId: string) => void
  isLoading: boolean
  isConnected: boolean
}) =>
  filters.viewMode === 'raw' ? (
    <RawLogs
      scrollBody={scrollBody}
      filteredLogs={filteredLogs}
      filters={filters}
      isLoading={isLoading}
      isConnected={isConnected}
    />
  ) : (
    <StructuredLogs
      scrollBody={scrollBody}
      filteredLogs={filteredLogs}
      filters={filters}
      activeLog={activeLog}
      handleActiveLog={handleActiveLog}
      isLoading={isLoading}
      isConnected={isConnected}
    />
  )

const StructuredLogs = ({
  scrollBody,
  filteredLogs,
  filters,
  activeLog,
  handleActiveLog,
  isLoading,
  isConnected,
}: {
  scrollBody?: ILogScrollBody
  filteredLogs: TOTELLog[] | undefined
  filters: TLogFiltersProps
  activeLog: TOTELLog | undefined
  handleActiveLog: (logId: string) => void
  isLoading: boolean
  isConnected: boolean
}) => {
  const lines = (
    <>
      <LogsEmptyStates
        filteredLogs={filteredLogs}
        filters={filters}
        isLoading={isLoading}
        isConnected={isConnected}
      />
      <div className="flex flex-col divide-y">
        {!filteredLogs?.length && isLoading ? <LogsSkeleton /> : null}
        {filteredLogs?.map((logLine) => (
          <LogLine
            key={logLine?.id}
            log={logLine}
            activeLogId={activeLog?.id}
            onActivate={handleActiveLog}
          />
        ))}
      </div>
    </>
  )
  const header = (
    <div className="grid grid-cols-[3rem_15rem_8rem_auto] gap-6 py-2 border-b bg-background">
      <Text variant="subtext" weight="strong" theme="neutral">
        Severity
      </Text>
      <Text variant="subtext" weight="strong" theme="neutral">
        Datetime
      </Text>
      <Text variant="subtext" weight="strong" theme="neutral">
        Service
      </Text>
      <Text variant="subtext" weight="strong" theme="neutral">
        Content
      </Text>
    </div>
  )

  if (scrollBody)
    return (
      <>
        {header}
        <div className="relative">
          <div
            id={scrollBody.id}
            ref={scrollBody.ref as Ref<HTMLDivElement>}
            onScroll={scrollBody.onScroll}
            className={cn('overflow-auto', scrollBody.className)}
          >
            <div className="min-w-full w-max">{lines}</div>
          </div>
          {scrollBody.overlay}
        </div>
      </>
    )

  return (
    <div className="overflow-x-auto">
      <div className="min-w-full w-max">
        {header}
        {lines}
      </div>
    </div>
  )
}

const RawLogs = ({
  scrollBody,
  filteredLogs,
  filters,
  isLoading,
  isConnected,
}: {
  scrollBody?: ILogScrollBody
  filteredLogs: TOTELLog[] | undefined
  filters: TLogFiltersProps
  isLoading: boolean
  isConnected: boolean
}) => (
  <div className={cn(!scrollBody && 'overflow-x-auto')}>
    <LogsEmptyStates
      filteredLogs={filteredLogs}
      filters={filters}
      isLoading={isLoading}
      isConnected={isConnected}
      waitingFallback={<WaitingForLogs />}
    />

    {!filteredLogs?.length && isLoading ? <LogsSkeleton /> : null}

    {filteredLogs?.length ? (
      <div className="relative">
        <pre
          id={scrollBody?.id}
          ref={scrollBody?.ref as Ref<HTMLPreElement>}
          onScroll={scrollBody?.onScroll}
          className={cn(
            'mt-3 rounded-md border p-4',
            scrollBody ? 'overflow-auto' : 'overflow-x-auto',
            scrollBody?.className,
            'bg-code',
            'font-mono text-xs leading-relaxed whitespace-pre-wrap break-all'
          )}
        >
          {filteredLogs.map((logLine) => (
            <div
              key={logLine?.id}
              className={getSeverityTextClasses(logLine.severity_number)}
            >
              {logLine.body}
            </div>
          ))}
        </pre>
        {scrollBody?.overlay}
      </div>
    ) : null}
  </div>
)

const LogsEmptyStates = ({
  filteredLogs,
  filters,
  isLoading,
  isConnected,
  waitingFallback,
}: {
  filteredLogs: TOTELLog[] | undefined
  filters: TLogFiltersProps
  isLoading: boolean
  isConnected: boolean
  waitingFallback?: ReactNode
}) => (
  <>
    {!filteredLogs?.length && filters.filterStats.totalCount > 0 ? (
      <EmptyState
        variant="search"
        emptyTitle="Filters are hiding logs"
        emptyMessage={`${filters.filterStats.totalCount} log(s) are hidden by the current filters.`}
        action={
          <Button size="sm" onClick={filters.handleResetAll}>
            Reset filters
          </Button>
        }
      />
    ) : null}

    {!filteredLogs?.length && !filters.filterStats.totalCount && !isLoading && isConnected ? (
      (waitingFallback ?? (
        <EmptyState
          variant="table"
          emptyTitle="Waiting for logs"
          emptyMessage="Logs will appear here once they start coming in."
        />
      ))
    ) : null}

    {!filteredLogs?.length && !filters.filterStats.totalCount && !isLoading && !isConnected ? (
      <EmptyState
        variant="table"
        emptyTitle="No logs available"
        emptyMessage=""
      />
    ) : null}
  </>
)

interface ILogLine {
  log: TOTELLog
  activeLogId?: string
  onActivate: (logId: string) => void
}

const LogLineComponent = ({ log, activeLogId, onActivate }: ILogLine) => {
  const isActive = activeLogId === log.id

  return (
    <div id={`log-${log.id}`} className="border-b">
      <Button
        className={cn(
          '!grid grid-cols-[3rem_15rem_8rem_auto] gap-6 !py-1 !px-0 text-left w-full rounded-none h-fit',
          'hover:!bg-black/10 dark:hover:!bg-white/10 focus:!bg-black/10 dark:focus:!bg-white/10',
          {
            '!bg-cool-grey-100 dark:!bg-dark-grey-800':
              log.service_name === 'runner',
            '!bg-primary-600/40 dark:!bg-primary-600/30': isActive,
          }
        )}
        onClick={() => {
          onActivate(log.id)
        }}
        variant="ghost"
      >
        <LogSeverity
          severityNumber={log.severity_number}
          severityText={log.severity_text}
          variant="subtext"
        />
        <Time
          className=""
          time={log.timestamp}
          format="log-datetime"
          family="mono"
          variant="subtext"
        />

        <Text
          family="mono"
          variant="subtext"
          nowrap
          as="div"
          className="truncate"
          title={log.service_name}
        >
          {log.service_name?.split('.').pop()}
        </Text>
        <Text
          nowrap
          as="div"
          family="mono"
          variant="subtext"
        >
          {log.body}
        </Text>
      </Button>
    </div>
  )
}

export const LogLine = memo(LogLineComponent, (prev, next) => {
  return (
    prev.log.id === next.log.id &&
    prev.activeLogId === next.activeLogId &&
    prev.log.body === next.log.body &&
    prev.log.timestamp === next.log.timestamp
  )
})

LogLine.displayName = 'LogLine'
