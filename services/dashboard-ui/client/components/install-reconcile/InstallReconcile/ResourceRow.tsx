import { Badge } from '@/components/common/Badge'
import { Button } from '@/components/common/Button'
import { ContextTooltip } from '@/components/common/ContextTooltip'
import { Icon } from '@/components/common/Icon'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Tooltip } from '@/components/common/Tooltip'
import { useOriginHref } from '@/components/install-alignment/LiveBuild'
import { SuccessfulBranchRuns } from '@/components/installs/InstallBranchBanner/SuccessfulBranchRuns'
import { panelTriggerClass } from '@/components/surfaces/panel-trigger'
import { Panel } from '@/components/surfaces/Panel'
import { useSurfaces } from '@/hooks/use-surfaces'
import type { TInstallReconcileResource } from '@/types'
import { cn } from '@/utils/classnames'
import {
  driftTypesOf,
  isDriftedResource,
  resourcePhase,
} from './reconcile-utils'

import type { IInstallReconcile } from './InstallReconcile'
import { FreezeAction } from './FreezeAction'

export const RunsBehind = ({
  resource,
}: {
  resource: TInstallReconcileResource
}) => {
  const { addPanel } = useSurfaces()
  const originHref = useOriginHref()
  const count = resource.newer_branch_runs
  const runs = resource.pending_branch_runs
  if (!count || !runs?.length) return null
  const name =
    resource.kind === 'stack'
      ? 'Stack'
      : resource.kind === 'sandbox'
        ? 'Sandbox'
        : resource.name
  const label = `${count} ${count === 1 ? 'run' : 'runs'} behind`
  return (
    <Button
      size="sm"
      variant="ghost"
      className={panelTriggerClass}
      aria-label={`${name}: ${label}`}
      onClick={() =>
        addPanel(
          <Panel heading={`App branch runs for ${name}`} size="half">
            <SuccessfulBranchRuns
              resourceName={name}
              runs={runs}
              runsBehind={count}
              getRunHref={(run) => originHref({ run })}
            />
          </Panel>
        )
      }
    >
      <Icon variant="GitBranchIcon" size={14} /> {label}
    </Button>
  )
}

const DriftTiles = ({ resource }: { resource: TInstallReconcileResource }) => {
  const types = driftTypesOf(resource)
  if (!types.length) return null
  // Two tiles fit inline; collapse only beyond that so "+1" never hides one.
  const [first, second, ...rest] = types
  return (
    <div
      aria-label="Drift causes"
      className="flex items-center gap-1.5 flex-wrap"
    >
      <Tooltip
        className="inline-flex"
        tipContent={first.description}
        tipContentClassName="max-w-xs whitespace-normal"
      >
        <Badge size="xs" theme={first.theme}>
          {first.label}
        </Badge>
      </Tooltip>
      {second ? (
        <Tooltip
          className="inline-flex"
          tipContent={second.description}
          tipContentClassName="max-w-xs whitespace-normal"
        >
          <Badge size="xs" theme={second.theme}>
            {second.label}
          </Badge>
        </Tooltip>
      ) : null}
      {rest.length ? (
        <ContextTooltip
          title="Also drifted"
          items={rest.map(({ key, label, description }) => ({
            id: key,
            title: label,
            description,
          }))}
        >
          <Badge size="xs" theme="neutral">
            +{rest.length}
          </Badge>
        </ContextTooltip>
      ) : null}
    </div>
  )
}

const DriftCell = ({ resource }: { resource: TInstallReconcileResource }) => {
  if (resource.category === 'in-sync') {
    return <Status status="success">In sync</Status>
  }
  const types = driftTypesOf(resource)
  if (types.length) {
    return <DriftTiles resource={resource} />
  }
  if (resource.category === 'changes-not-applied') {
    return <Status status="drifted">Changes not applied</Status>
  }
  if (resource.category === 'state-drift-detected') {
    return <Status status="drifted">State drift detected</Status>
  }
  if (resource.category === 'disabled') {
    return <Status status="noop">Disabled</Status>
  }
  if (resource.category === 'torn-down') {
    return <Status status="noop">Torn down</Status>
  }
  if (!resource.expected_config_id && resource.kind !== 'sandbox') {
    return (
      <Text
        variant="label"
        theme="neutral"
        title={resource.reason || undefined}
      >
        Not in target run
      </Text>
    )
  }
  if (!resource.expected_build_id && resource.kind !== 'sandbox') {
    return (
      <Text
        variant="label"
        theme="neutral"
        title={resource.reason || undefined}
      >
        No build
      </Text>
    )
  }
  return (
    <Text variant="label" theme="neutral" title={resource.reason || undefined}>
      Not compared
    </Text>
  )
}

export const ResourceRow = ({
  data,
  onFreeze,
  index,
  onHistory,
  onOpenStep,
  onViewChanges,
  resource,
  rowColumns,
  runActive,
  showRunColumn,
}: {
  index: number
  data?: IInstallReconcile['data']
  onFreeze?: IInstallReconcile['onFreeze']
  onHistory?: IInstallReconcile['onHistory']
  onOpenStep?: IInstallReconcile['onOpenStep']
  onViewChanges?: IInstallReconcile['onViewChanges']
  resource: TInstallReconcileResource
  rowColumns: string
  runActive: boolean
  showRunColumn: boolean
}) => {
  const phase = resourcePhase(resource, runActive)
  const drifted = isDriftedResource(resource)
  const stepAction =
    resource.phase_step_id &&
    (resource.phase === 'failed' || resource.phase === 'awaiting-approval')
      ? resource.phase === 'failed'
        ? 'View failure'
        : 'Review plan'
      : undefined

  return (
    <div
      className={`relative grid ${rowColumns} items-center gap-4 px-4 py-2`}
      data-testid="reconcile-resource"
      data-resource-id={resource.id}
    >
      {index ? (
        <span
          aria-hidden="true"
          className="pointer-events-none absolute left-7 right-0 top-0 border-t"
        />
      ) : null}
      <div className="flex items-center gap-2 min-w-0 pl-9">
        {drifted && onViewChanges ? (
          <Button
            variant="ghost"
            className={cn(panelTriggerClass, 'max-w-full')}
            onClick={() => onViewChanges(resource)}
          >
            <Text
              family="mono"
              weight="strong"
              nowrap
              className="truncate"
              title={resource.name}
            >
              {resource.name}
            </Text>
          </Button>
        ) : (
          <Text
            family="mono"
            weight="strong"
            nowrap
            className="truncate"
            title={resource.name}
          >
            {resource.name}
          </Text>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-1.5 min-w-0">
        <DriftCell resource={resource} />
        {resource.frozen_by?.map((id) => {
          const origin =
            id === data?.stack?.id
              ? 'stack'
              : data?.resources?.find((r) => r.id === id)?.name
          const hold = data?.freezes?.find((h) => h.resource_id === id)
          return (
            <Tooltip
              key={id}
              tipContentClassName="max-w-xs whitespace-normal break-words"
              tipContent={`Frozen by ${hold?.created_by_id}. ${hold?.reason || 'No reason given.'} ${hold?.reminder ? `Reminder: ${hold.reminder}.` : ''} Unfreeze from ${origin}.`}
            >
              <Badge size="xs" theme="info">
                {runActive ? 'Frozen next cycle' : 'Frozen'}
                {id !== resource.id ? ` by ${origin}` : ''}
              </Badge>
            </Tooltip>
          )
        })}
        {resource.newer_branch_runs ? <RunsBehind resource={resource} /> : null}
        {resource.keeps_drifting ? (
          <Tooltip
            className="inline-flex"
            tipContent={`${resource.keeps_drifting_reason || 'Repeatedly drifted in the last hour.'} Continuous reconcile skips ${resource.name} until the cause is fixed. You can still reconcile its stage manually.`}
            tipContentClassName="max-w-xs whitespace-normal"
          >
            <Badge size="xs" theme="warn">
              Keeps drifting
            </Badge>
          </Tooltip>
        ) : null}
      </div>
      {showRunColumn ? (
        <div className="min-w-0">
          {phase ? (
            <Status status={phase.status}>{phase.text}</Status>
          ) : (
            <Text variant="subtext" theme="neutral">
              —
            </Text>
          )}
        </div>
      ) : null}
      <div className="flex flex-wrap items-center justify-end gap-2">
        {onFreeze && data && (
          <FreezeAction data={data} resource={resource} onFreeze={onFreeze} />
        )}
        {stepAction && onOpenStep ? (
          <Button size="sm" onClick={() => onOpenStep(resource)}>
            {stepAction}
          </Button>
        ) : null}
        {drifted && onViewChanges ? (
          <Button
            size="sm"
            aria-label={`View changes for ${resource.name}`}
            onClick={() => onViewChanges(resource)}
          >
            View changes
          </Button>
        ) : null}
        {onHistory ? (
          <Button
            size="sm"
            aria-label={`View attempts for ${resource.name}`}
            onClick={() => onHistory(resource)}
          >
            {resource.failure_count
              ? `View failures (${resource.failure_count})`
              : 'View attempts'}
          </Button>
        ) : null}
      </div>
    </div>
  )
}
