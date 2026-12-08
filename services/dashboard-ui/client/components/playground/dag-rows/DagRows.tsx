import type { ReactNode } from 'react'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { cn } from '@/utils/classnames'
import { layoutDag } from './dag-layout'

export type TDagState =
  | 'done'
  | 'running'
  | 'failed'
  | 'pending'
  | 'waiting'
  | 'skipped'

export interface IDagRowNode {
  id: string
  parents: string[]
  state: TDagState
  label: ReactNode
  edgeLabel?: string
  stack?: string
  branch?: boolean
  expandable?: boolean
  expanded?: boolean
  cells?: Record<string, ReactNode>
  bar?: { start: number; end?: number }
}

export interface IDagColumn {
  id: string
  header: string
  width: string
  align?: 'left' | 'right'
}

export interface IDagTimeline {
  total: number
  now?: number
  width?: string
}

export interface IDagRows {
  columns?: IDagColumn[]
  nodes: IDagRowNode[]
  onSelect?: (id: string) => void
  rowHeight?: number
  selectedId?: string
  timeline?: IDagTimeline
}

const LANE_WIDTH = 18
const DOT = 4.5
const RADIUS = 7

const STATE_TEXT: Record<TDagState, string> = {
  done: 'text-green-600 dark:text-green-500',
  running: 'text-blue-600 dark:text-blue-500',
  failed: 'text-red-600 dark:text-red-500',
  waiting: 'text-orange-600 dark:text-orange-500',
  pending: 'text-cool-grey-500 dark:text-cool-grey-500',
  skipped: 'text-cool-grey-400 dark:text-cool-grey-600',
}

const STATE_BAR: Record<TDagState, string> = {
  done: 'bg-green-500/80 dark:bg-green-500/70',
  running: 'bg-blue-500/80 dark:bg-blue-500/70',
  failed: 'bg-red-500/80 dark:bg-red-500/70',
  waiting: 'bg-orange-500/70 dark:bg-orange-500/60',
  pending: 'bg-cool-grey-300 dark:bg-cool-grey-700',
  skipped: 'bg-cool-grey-300 dark:bg-cool-grey-700',
}

export const formatSpan = (seconds: number) => {
  const total = Math.max(0, Math.round(seconds))
  if (total < 60) return `${total}s`
  const minutes = Math.floor(total / 60)
  const rest = total % 60
  if (minutes < 60) return rest ? `${minutes}m ${rest}s` : `${minutes}m`
  const hours = Math.floor(minutes / 60)
  return `${hours}h ${minutes % 60}m`
}

const laneX = (lane: number) => lane * LANE_WIDTH + LANE_WIDTH / 2

const edgePath = (
  fromX: number,
  toX: number,
  fromY: number,
  toY: number
): string => {
  if (fromX === toX) return `M ${fromX} ${fromY} V ${toY}`
  const dir = toX > fromX ? 1 : -1
  return [
    `M ${fromX} ${fromY}`,
    `V ${toY - RADIUS}`,
    `Q ${fromX} ${toY} ${fromX + dir * RADIUS} ${toY}`,
    `H ${toX}`,
  ].join(' ')
}

const NodeMarker = ({
  cx,
  cy,
  state,
}: {
  cx: number
  cy: number
  state: TDagState
}) => (
  <g className={STATE_TEXT[state]}>
    {state === 'done' || state === 'failed' ? (
      <circle cx={cx} cy={cy} r={DOT} fill="currentColor" />
    ) : null}
    {state === 'running' ? (
      <>
        <circle
          cx={cx}
          cy={cy}
          r={DOT + 2}
          fill="currentColor"
          opacity={0.25}
          className="animate-pulse"
        />
        <circle cx={cx} cy={cy} r={DOT} fill="currentColor" />
      </>
    ) : null}
    {state === 'pending' || state === 'waiting' ? (
      <circle
        cx={cx}
        cy={cy}
        r={DOT - 0.5}
        fill="none"
        stroke="currentColor"
        strokeWidth={1.5}
      />
    ) : null}
    {state === 'skipped' ? (
      <>
        <circle
          cx={cx}
          cy={cy}
          r={DOT}
          fill="none"
          stroke="currentColor"
          strokeWidth={1.5}
        />
        <line
          x1={cx - 3}
          y1={cy + 3}
          x2={cx + 3}
          y2={cy - 3}
          stroke="currentColor"
          strokeWidth={1.5}
        />
      </>
    ) : null}
  </g>
)

const Arrowhead = ({
  x,
  y,
  direction,
}: {
  x: number
  y: number
  direction: 'down' | 'right' | 'left'
}) => {
  const points = {
    down: `${x - 3},${y - 3} ${x},${y} ${x + 3},${y - 3}`,
    right: `${x - 3},${y - 3} ${x},${y} ${x - 3},${y + 3}`,
    left: `${x + 3},${y - 3} ${x},${y} ${x + 3},${y + 3}`,
  }[direction]
  return (
    <polyline
      points={points}
      fill="none"
      stroke="currentColor"
      strokeWidth={1.25}
      strokeLinecap="round"
      strokeLinejoin="round"
    />
  )
}

const Rail = ({
  nodes,
  rowHeight,
  selectedId,
}: Pick<IDagRows, 'nodes' | 'selectedId'> & { rowHeight: number }) => {
  const layout = layoutDag(nodes)
  const stateOf = Object.fromEntries(nodes.map((n) => [n.id, n.state]))
  const width = layout.lanes * LANE_WIDTH
  const height = nodes.length * rowHeight
  const rowY = (row: number) => row * rowHeight + rowHeight / 2

  return (
    <svg
      aria-hidden
      width={width}
      height={height}
      className="pointer-events-none absolute left-3 top-0"
    >
      {layout.edges.map((edge) => {
        const toState = stateOf[edge.to]
        const fromX = laneX(edge.fromLane)
        const toX = laneX(edge.toLane)
        const fromY = rowY(edge.fromRow) + DOT
        const toY = rowY(edge.toRow)
        const dimmed = toState === 'skipped'
        const active = toState === 'running' || toState === 'waiting'
        const selected =
          selectedId !== undefined &&
          (edge.from === selectedId || edge.to === selectedId)
        const bend = fromX !== toX
        const arrowY = bend ? toY : toY - DOT - 2
        const arrowX = bend ? toX - Math.sign(toX - fromX) * (DOT + 2) : toX
        return (
          <g
            key={`${edge.from}-${edge.to}`}
            className={cn(
              selected
                ? 'text-primary-600 dark:text-primary-400'
                : dimmed
                  ? 'text-cool-grey-300 dark:text-cool-grey-700'
                  : active
                    ? 'text-blue-400 dark:text-blue-600'
                    : 'text-cool-grey-400 dark:text-cool-grey-600'
            )}
          >
            <path
              d={edgePath(fromX, toX, fromY, toY)}
              fill="none"
              stroke="currentColor"
              strokeWidth={selected ? 2 : 1.5}
              strokeDasharray={dimmed ? '3 3' : undefined}
            />
            <Arrowhead
              x={arrowX}
              y={arrowY}
              direction={bend ? (toX > fromX ? 'right' : 'left') : 'down'}
            />
          </g>
        )
      })}
      {nodes.map((node, row) => (
        <NodeMarker
          key={node.id}
          cx={laneX(layout.laneOf[node.id])}
          cy={rowY(row)}
          state={node.state}
        />
      ))}
    </svg>
  )
}

const TimelineHeader = ({ timeline }: { timeline: IDagTimeline }) => (
  <div className="relative flex justify-between">
    {[0, 0.5, 1].map((fraction) => (
      <Text key={fraction} variant="label" theme="neutral">
        {formatSpan(timeline.total * fraction)}
      </Text>
    ))}
  </div>
)

const TimelineBar = ({
  node,
  timeline,
}: {
  node: IDagRowNode
  timeline: IDagTimeline
}) => {
  if (!node.bar) return null
  const end = node.bar.end ?? timeline.now ?? node.bar.start
  const left = (node.bar.start / timeline.total) * 100
  const width = Math.max(((end - node.bar.start) / timeline.total) * 100, 0.8)
  return (
    <div
      className={cn(
        'absolute top-1/2 h-2 -translate-y-1/2 rounded-full',
        STATE_BAR[node.state],
        node.state === 'running' && 'animate-pulse'
      )}
      style={{ left: `${left}%`, width: `${Math.min(width, 100 - left)}%` }}
    />
  )
}

export const DagRows = ({
  columns = [],
  nodes,
  onSelect,
  rowHeight = 40,
  selectedId,
  timeline,
}: IDagRows) => {
  const layout = layoutDag(nodes)
  const railWidth = layout.lanes * LANE_WIDTH + 12
  const template = [
    `${railWidth}px`,
    'minmax(200px,1.4fr)',
    ...columns.map((column) => column.width),
    ...(timeline ? [timeline.width ?? 'minmax(220px,2fr)'] : []),
  ].join(' ')

  return (
    <div className="w-full overflow-x-auto rounded-lg border bg-white dark:bg-dark-grey-900">
      <div className="min-w-[760px]">
        <div
          className="grid items-center gap-x-4 border-b px-3 py-2"
          style={{ gridTemplateColumns: template }}
        >
          <span />
          <Text variant="label" theme="neutral" weight="strong">
            Step
          </Text>
          {columns.map((column) => (
            <Text
              key={column.id}
              variant="label"
              theme="neutral"
              weight="strong"
              className={column.align === 'right' ? 'text-right' : undefined}
            >
              {column.header}
            </Text>
          ))}
          {timeline ? <TimelineHeader timeline={timeline} /> : null}
        </div>
        <div className="relative">
          <Rail nodes={nodes} rowHeight={rowHeight} selectedId={selectedId} />
          {nodes.map((node) => (
            <button
              key={node.id}
              type="button"
              onClick={() => onSelect?.(node.id)}
              className={cn(
                'grid w-full cursor-pointer items-center gap-x-4 px-3 text-left',
                'hover:bg-cool-grey-50 dark:hover:bg-white/5',
                'focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary-600',
                selectedId === node.id &&
                  'bg-cool-grey-100 dark:bg-white/10 hover:bg-cool-grey-100 dark:hover:bg-white/10'
              )}
              style={{ gridTemplateColumns: template, height: rowHeight }}
            >
              <span />
              <span className="flex min-w-0 items-center gap-2">
                {node.expandable !== undefined ? (
                  <span className="flex w-3 shrink-0 justify-center text-cool-grey-500">
                    {node.expandable ? (
                      <Icon
                        variant={
                          node.expanded ? 'CaretDownIcon' : 'CaretRightIcon'
                        }
                        size={12}
                        weight="bold"
                      />
                    ) : null}
                  </span>
                ) : null}
                {node.edgeLabel ? (
                  <Text variant="label" family="mono" theme="neutral">
                    {node.edgeLabel}
                  </Text>
                ) : null}
                <span
                  className={cn(
                    'min-w-0 truncate',
                    node.state === 'skipped' && 'opacity-60'
                  )}
                >
                  {node.label}
                </span>
              </span>
              {columns.map((column) => (
                <span
                  key={column.id}
                  className={cn(
                    'min-w-0 truncate',
                    column.align === 'right' && 'text-right',
                    node.state === 'skipped' && 'opacity-60'
                  )}
                >
                  {node.cells?.[column.id]}
                </span>
              ))}
              {timeline ? (
                <span className="relative h-full">
                  <TimelineBar node={node} timeline={timeline} />
                </span>
              ) : null}
            </button>
          ))}
        </div>
      </div>
    </div>
  )
}
