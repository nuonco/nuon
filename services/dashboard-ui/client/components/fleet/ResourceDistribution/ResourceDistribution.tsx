import { Fragment, useState, type ReactNode } from 'react'
import { Badge } from '@/components/common/Badge'
import { Button } from '@/components/common/Button'
import { Card } from '@/components/common/Card'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { ToggleButton } from '@/components/common/ToggleButton'
import { cn } from '@/utils/classnames'
import { plural } from '../AppFleet/fleet-utils'
import {
  buckets,
  distributionColumns,
  resourceKey,
  type TColumn,
  type TDistribution,
  type TResource,
} from './distribution'

export interface IResourceDistribution {
  title: string
  distribution: TDistribution
  expanded?: TResource
  onExpand: (resource?: TResource) => void
  renderInstalls: (resource: TResource, bucketId: string) => ReactNode
  view: 'bars' | 'heatmap'
  onViewChange: (view: 'bars' | 'heatmap') => void
  controls?: ReactNode
}

const percent = (count: number, total: number) =>
  total ? (100 * count) / total : 0

const Swatch = ({ column }: { column: TColumn }) => (
  <span className="inline-flex items-center gap-1 min-w-0" title={column.label}>
    <span className={cn('size-2.5 rounded-sm shrink-0', column.color)} />
    <Text variant="subtext" className="truncate">
      {column.label}
    </Text>
  </span>
)

const DistributionBar = ({
  resource,
  columns,
  open,
  onToggle,
}: {
  resource: TResource
  columns: TColumn[]
  open: boolean
  onToggle: () => void
}) => {
  const top = resource.runs?.[0]
  const share = percent(top?.count ?? 0, resource.total)
  return (
    <button
      type="button"
      aria-expanded={open}
      onClick={onToggle}
      className="flex flex-col gap-2 border-t p-3 sm:px-4 w-full text-left cursor-pointer aria-expanded:bg-elevation-1 hover:bg-black/5 dark:hover:bg-white/5 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary-400"
    >
      <span className="flex items-center justify-between gap-2 flex-wrap w-full">
        <span className="flex items-center gap-1 min-w-0">
          <Icon variant={open ? 'CaretDownIcon' : 'CaretRightIcon'} size={14} />
          <Text weight="strong" className="truncate" title={resource.name}>
            {resource.name}
          </Text>
          {top && share <= 50 && resource.distinct_runs > 1 && (
            <Badge size="sm" theme="warn">
              No majority
            </Badge>
          )}
        </span>
        <Text variant="subtext" theme="neutral" className="break-all">
          {plural(resource.distinct_runs, 'run')}
          {top && ` · ${Number(share.toFixed(1))}% on ${top.run_id}`}
        </Text>
      </span>
      <span className="flex w-full rounded overflow-hidden h-5 bg-elevation-3">
        {buckets(resource, columns)
          .filter((bucket) => bucket.count > 0)
          .map(({ id, label, count, color }) => {
            const width = percent(count, resource.total)
            const description = `${label}: ${plural(count, 'install')}`
            return (
              <span
                key={id}
                title={description}
                className={cn(
                  'overflow-hidden text-center text-white text-xs leading-5',
                  color
                )}
                style={{ width: `${width}%` }}
              >
                <span className="sr-only">{description}</span>
                {width >= 9 && <span aria-hidden>{count}</span>}
              </span>
            )
          })}
      </span>
    </button>
  )
}

export const ResourceDistribution = ({
  title,
  distribution,
  expanded,
  onExpand,
  renderInstalls,
  view,
  onViewChange,
  controls,
}: IResourceDistribution) => {
  const [selected, setSelected] = useState<string>()
  const openKey = expanded && resourceKey(expanded)
  const resources = (distribution?.resources ?? []).map((resource) =>
    resourceKey(resource) === openKey ? expanded : resource
  )
  const { heat, bars } = distributionColumns(resources)
  const toggle = (resource: TResource) => {
    setSelected(undefined)
    onExpand(openKey === resourceKey(resource) ? undefined : resource)
  }
  const pick = (resource: TResource, id: string) => {
    const active = openKey === resourceKey(resource)
    if (!active) onExpand(resource)
    setSelected(id === 'other' || (active && selected === id) ? undefined : id)
  }
  const all = expanded
    ? buckets(expanded, heat).filter((bucket) => bucket.count > 0)
    : []
  const current = all.find((bucket) => bucket.id === selected)
  const details = expanded && (
    <div className="bg-elevation-1 px-3 sm:px-4 pb-3">
      {view === 'heatmap' && <Text weight="strong">{expanded.name}</Text>}
      {all.map((bucket) => (
        <Button
          key={bucket.id}
          variant="ghost"
          className="!w-full min-h-10 !px-1 gap-2 aria-pressed:!bg-elevation-0"
          aria-pressed={selected === bucket.id}
          onClick={() => pick(expanded, bucket.id)}
        >
          <span className="flex w-24">
            <Swatch column={bucket} />
          </span>
          <span className="flex-1 bg-elevation-3 rounded">
            <span
              className={cn('block h-2 min-w-px rounded', bucket.color)}
              style={{ width: `${percent(bucket.count, expanded.total)}%` }}
            />
          </span>
          <Text variant="subtext" theme="brand" className="w-20 text-right">
            {plural(bucket.count, 'install')}
          </Text>
          <Icon variant="CaretRightIcon" size={14} />
        </Button>
      ))}
      {current && (
        <div
          key={current.id}
          ref={(node) => node?.scrollIntoView({ block: 'nearest' })}
          className="rounded-md p-3 bg-elevation-0"
        >
          <div className="flex justify-between items-center">
            <Text weight="strong" className="break-all">
              {expanded.name} · {current.label} · {current.count} matching
            </Text>
            <Button
              variant="icon"
              aria-label="Close installs"
              onClick={() => setSelected(undefined)}
            >
              <Icon variant="XIcon" />
            </Button>
          </div>
          {renderInstalls(expanded, current.id)}
        </div>
      )}
    </div>
  )

  return (
    <div className="flex flex-col gap-3 min-w-0 tabular-nums">
      <Text as="h2" variant="h3" weight="strong">
        Which resources are spread across runs?
      </Text>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <ToggleButton<'bars' | 'heatmap'>
          label="Resource view"
          value={view}
          onChange={onViewChange}
          options={[
            { value: 'bars', label: 'Distribution' },
            { value: 'heatmap', label: 'Heatmap' },
          ]}
        />
        {controls}
      </div>
      <Text variant="subtext" theme="neutral">
        {view === 'bars'
          ? 'Open a resource to see exact counts for each run.'
          : 'Compare install counts by run. Open a resource to see all its runs.'}
      </Text>
      <Card className="!p-0 !gap-0 overflow-hidden">
        <div className="flex justify-between items-center p-4">
          <Text weight="strong">{title}</Text>
          <Text variant="subtext" theme="neutral">
            {plural(distribution?.total_installs ?? 0, 'install')}
          </Text>
        </div>
        {!resources.length || !distribution?.total_installs ? (
          <Text className="px-4 pb-4" theme="neutral">
            No resource data yet
          </Text>
        ) : view === 'bars' ? (
          <>
            <div className="flex flex-wrap gap-3 px-4 pb-3">
              {bars.map((column) => (
                <Swatch key={column.id} column={column} />
              ))}
            </div>
            {resources.map((resource) => {
              const open = resourceKey(resource) === openKey
              return (
                <Fragment key={resourceKey(resource)}>
                  <DistributionBar
                    resource={resource}
                    columns={bars}
                    open={open}
                    onToggle={() => toggle(resource)}
                  />
                  {open && details}
                </Fragment>
              )
            })}
          </>
        ) : (
          <>
            <div
              className="grid overflow-x-auto items-center text-center gap-1 px-3 pb-3"
              style={{
                gridTemplateColumns: `7rem ${heat.map(({ label }) => (label.length > 5 ? 'minmax(5rem, 1fr)' : 'minmax(3rem, 1fr)')).join(' ')}`,
              }}
            >
              <Text
                variant="subtext"
                theme="neutral"
                className="sticky left-0 bg-elevation-0"
              >
                Installs
              </Text>
              {heat.map((column) => (
                <Text
                  key={column.id}
                  variant="subtext"
                  className="truncate"
                  title={column.label}
                >
                  {column.label}
                </Text>
              ))}
              {resources.map((resource) => (
                <Fragment key={resourceKey(resource)}>
                  <Button
                    variant="ghost"
                    className="sticky left-0 z-10 !bg-elevation-0 !w-full !px-1 min-h-10"
                    aria-expanded={openKey === resourceKey(resource)}
                    onClick={() => toggle(resource)}
                  >
                    <span className="truncate" title={resource.name}>
                      {resource.name}
                    </span>
                    <Icon
                      variant={
                        openKey === resourceKey(resource)
                          ? 'CaretDownIcon'
                          : 'CaretRightIcon'
                      }
                      size={14}
                    />
                  </Button>
                  {buckets(resource, heat).map(({ id, label, count }) => {
                    const share = percent(count, resource.total)
                    return count ? (
                      <Button
                        key={id}
                        variant="ghost"
                        className={cn(
                          '!w-full !px-0 min-h-10 justify-center hover:underline aria-pressed:underline',
                          share >= 70 && 'text-white'
                        )}
                        style={{
                          backgroundColor: `color-mix(in srgb, var(--blue-700) ${10 + share * 0.9}%, var(--background))`,
                        }}
                        aria-label={`${resource.name} ${label}: ${plural(count, 'install')}`}
                        aria-pressed={
                          openKey === resourceKey(resource) && selected === id
                        }
                        onClick={() => pick(resource, id)}
                      >
                        {count}
                      </Button>
                    ) : (
                      <Text key={id} theme="neutral">
                        {resource.remaining_count &&
                        !['unknown', 'unlinked'].includes(id)
                          ? '…'
                          : '·'}
                      </Text>
                    )
                  })}
                </Fragment>
              ))}
            </div>
            {details}
          </>
        )}
      </Card>
      <Text variant="subtext" theme="neutral">
        Applied runs per resource. Select a run count to see the matching
        installs.
      </Text>
    </div>
  )
}
