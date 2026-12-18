import type { ReactNode } from 'react'
import { useState } from 'react'
import { Button } from '@/components/common/Button'
import { EmptyState } from '@/components/common/EmptyState'
import { Expand } from '@/components/common/Expand'
import { Icon } from '@/components/common/Icon'
import { Link } from '@/components/common/Link'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Tooltip } from '@/components/common/Tooltip'
import { HistoryPanelButton } from '@/components/layout/HistoryPanelButton'
import { InstallStackVersions } from '@/components/stacks/InstallStackVersions'
import type { TInstallReconcileResource } from '@/types'
import { isStackSetupPending } from '@/utils/install-utils'
import {
  isOutOfConfigResource,
  latestStateCheckedAt,
  reconcileScope,
  reconcileStages,
  stageLabel,
} from './reconcile-utils'

import type { IInstallReconcile } from './InstallReconcile'
import { ResourceRow, RunsBehind } from './ResourceRow'
import { FreezeAction } from './FreezeAction'
import { useResourceFilters } from './ResourceFilters'

interface IResourceTable
  extends Pick<
    IInstallReconcile,
    | 'data'
    | 'stackHref'
    | 'onOpenStep'
    | 'onViewChanges'
    | 'onHistory'
    | 'onFreeze'
  > {
  resources: TInstallReconcileResource[]
  stages: ReturnType<typeof reconcileStages>
  activeReviewStage?: number
  selectStage?: (stage: number) => void
  review: ReactNode
}

export const ResourceTable = ({
  data,
  onFreeze,
  stackHref,
  resources,
  stages,
  activeReviewStage,
  selectStage,
  review,
  onOpenStep,
  onViewChanges,
  onHistory,
}: IResourceTable) => {
  const stack = data?.stack
  const awaitingCustomer =
    stack?.category === 'changes-not-applied' &&
    stack.stack?.desired_version_status === 'awaiting-user-run'
  const {
    filters,
    visibleCount,
    isVisible,
    hasActiveSearchOrDropdown,
    isShownByTypeToggle,
    matchesSearchAndDropdowns,
  } = useResourceFilters(stack ? [stack, ...resources] : resources)
  const firstStage = stages[0]?.stage ?? 1
  const lastStage = stages.at(-1)?.stage ?? firstStage
  const runActive = !!data?.latest_run?.active
  const draining = !!data?.draining
  const [hoverStage, setHoverStage] = useState<number>()
  const outOfConfig = (data?.resources ?? []).filter(isOutOfConfigResource)
  const highlightStage = activeReviewStage ?? hoverStage
  const latestChecked = latestStateCheckedAt(resources)
  const showRunColumn =
    !!stack ||
    runActive ||
    resources.some(
      (resource) =>
        resource.phase === 'failed' || resource.phase === 'awaiting-approval'
    )

  const rowColumns = showRunColumn
    ? 'grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)_minmax(0,0.75fr)_clamp(16rem,30vw,23rem)]'
    : 'grid-cols-[minmax(0,1.4fr)_minmax(0,1.5fr)_19.5rem]'

  const renderedStages = stages.filter((stage) => {
    if (!hasActiveSearchOrDropdown) return true
    return stage.resources.some(isVisible)
  })

  return (
    <>
      {filters}
      {stages.length || stack ? (
        <div
          className={`grid gap-4 min-w-0 items-start ${
            activeReviewStage !== undefined
              ? 'xl:grid-cols-[minmax(0,1fr)_24rem]'
              : ''
          }`}
        >
          <div className="min-w-0 flex flex-col gap-3">
            <div
              aria-label="Resources by stage"
              className="overflow-x-auto rounded-lg border"
            >
              <div
                className={showRunColumn ? 'min-w-[760px]' : 'min-w-[660px]'}
              >
                <div
                  aria-hidden="true"
                  className={`grid ${rowColumns} gap-4 px-4 py-3 bg-cool-grey-100 dark:bg-dark-grey-700`}
                >
                  {[
                    'Resource',
                    'Drift',
                    ...(showRunColumn ? ['Status'] : []),
                    '',
                  ].map((label, i) => (
                    <Text key={i} variant="label" theme="neutral">
                      {label}
                    </Text>
                  ))}
                </div>

                {visibleCount === 0 && hasActiveSearchOrDropdown ? (
                  <div className="py-8">
                    <EmptyState
                      variant="table"
                      emptyTitle="No matching resources"
                      emptyMessage="Clear the search or filters to see resources."
                    />
                  </div>
                ) : null}

                {stack && isVisible(stack) ? (
                  <div
                    className={`grid ${rowColumns} items-center gap-4 border-t px-4 py-3`}
                  >
                    <div className="flex items-center gap-3">
                      <Icon variant="StackIcon" size={20} />
                      <div className="flex flex-col">
                        {stackHref ? (
                          <Link href={stackHref}>Stack</Link>
                        ) : (
                          <Text weight="strong">Stack</Text>
                        )}
                        <Text variant="subtext" theme="neutral">
                          Customer managed
                        </Text>
                      </div>
                    </div>
                    <Text variant="subtext" theme="neutral">
                      —
                    </Text>
                    <div className="flex flex-col items-start">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <StackStatus resource={stack} />
                        {stack.newer_branch_runs ? (
                          <RunsBehind resource={stack} />
                        ) : null}
                      </div>
                      {stack.applied_deploy_at &&
                      stack.stack?.applied_version_source !== 'inferred' ? (
                        <Text variant="subtext" theme="neutral">
                          Last applied{' '}
                          <Time
                            as="span"
                            variant="subtext"
                            format="relative"
                            time={stack.applied_deploy_at}
                          />
                        </Text>
                      ) : null}
                    </div>
                    <div className="flex flex-wrap items-center justify-end gap-2">
                      {onFreeze && data && (
                        <FreezeAction
                          data={data}
                          resource={stack}
                          onFreeze={onFreeze}
                        />
                      )}
                      {stack.category === 'changes-not-applied' &&
                      stack.applied_config_id &&
                      stack.expected_config_id &&
                      stack.applied_config_id !== stack.expected_config_id &&
                      onViewChanges ? (
                        <Button
                          size="sm"
                          aria-label="View changes for stack"
                          onClick={() => onViewChanges(stack)}
                        >
                          View changes
                        </Button>
                      ) : null}
                      <HistoryPanelButton
                        size="sm"
                        title="Stack history"
                        history={<InstallStackVersions />}
                      />
                    </div>
                  </div>
                ) : null}

                {renderedStages.map((stage) => {
                  const scope = reconcileScope(resources, stage.stage)
                  const visibleRows = stage.resources.filter(isVisible)
                  const hiddenByToggleCount = stage.resources.filter(
                    (r) =>
                      !isShownByTypeToggle(r) && matchesSearchAndDropdowns(r)
                  ).length
                  const isFirst = stage.stage === firstStage
                  const inScope =
                    highlightStage !== undefined &&
                    stage.stage >= highlightStage
                  const dimmed = highlightStage !== undefined && !inScope

                  return (
                    <section
                      key={stage.stage}
                      aria-label={stageLabel(stage)}
                      data-testid="reconcile-stage"
                      data-in-scope={inScope ? '' : undefined}
                      className={`border-t transition-opacity ${
                        dimmed ? 'opacity-55' : ''
                      } ${
                        inScope ? 'bg-primary-50/60 dark:bg-primary-900/20' : ''
                      }`}
                    >
                      <div className="flex flex-wrap items-center gap-3 px-4 pt-3 pb-1">
                        <span className="flex size-6 items-center justify-center rounded-full border text-xs font-strong shrink-0">
                          {stage.stage}
                        </span>
                        <Text weight="strong">{stageLabel(stage)}</Text>
                        <Text variant="subtext" theme="neutral">
                          {visibleRows.length}{' '}
                          {visibleRows.length === 1 ? 'resource' : 'resources'}
                        </Text>
                        {selectStage ? (
                          <span
                            onMouseEnter={() => {
                              if (scope.length) {
                                setHoverStage(stage.stage)
                              }
                            }}
                            onMouseLeave={() => setHoverStage(undefined)}
                            onFocus={() => {
                              if (scope.length) {
                                setHoverStage(stage.stage)
                              }
                            }}
                            onBlur={() => setHoverStage(undefined)}
                          >
                            <Button
                              size="sm"
                              variant={
                                isFirst &&
                                !runActive &&
                                activeReviewStage === undefined
                                  ? 'primary'
                                  : 'secondary'
                              }
                              isActive={activeReviewStage === stage.stage}
                              aria-label={
                                runActive
                                  ? `Restart from stage ${stage.stage}`
                                  : isFirst
                                    ? 'Reconcile all'
                                    : `Reconcile stage ${stage.stage}`
                              }
                              disabled={draining || !scope.length}
                              onClick={() => selectStage(stage.stage)}
                              tooltipProps={{
                                className: 'inline-flex',
                                position: 'bottom',
                                tipContent: draining
                                  ? 'Cannot reconcile — waiting for active deployments to stop'
                                  : !scope.length
                                    ? 'Cannot reconcile — nothing to reconcile from this stage onward'
                                    : stage.stage === lastStage
                                      ? `Reconciles stage ${stage.stage} · ${scope.length} ${scope.length === 1 ? 'resource' : 'resources'}`
                                      : `Reconciles stages ${stage.stage}–${lastStage} · ${scope.length} ${scope.length === 1 ? 'resource' : 'resources'}`,
                                ...(runActive && scope.length && !draining
                                  ? {
                                      tipContent: `Stops the running reconcile after its current step group, then restarts from stage ${stage.stage}`,
                                    }
                                  : {}),
                              }}
                            >
                              <Icon variant="ArrowsClockwiseIcon" />
                              {runActive
                                ? 'Restart from here'
                                : isFirst
                                  ? 'Reconcile all'
                                  : 'Reconcile'}
                            </Button>
                          </span>
                        ) : null}
                      </div>

                      <div className="relative pb-2">
                        <span
                          aria-hidden="true"
                          className="pointer-events-none absolute left-7 top-0 bottom-2 border-l"
                        />
                        {visibleRows.map((resource, index) => (
                          <ResourceRow
                            key={resource.id}
                            index={index}
                            resource={resource}
                            data={data}
                            onFreeze={onFreeze}
                            rowColumns={rowColumns}
                            runActive={runActive}
                            showRunColumn={showRunColumn}
                            onHistory={onHistory}
                            onOpenStep={onOpenStep}
                            onViewChanges={onViewChanges}
                          />
                        ))}
                        {hiddenByToggleCount > 0 ? (
                          <div className="relative px-4 py-2">
                            {visibleRows.length ? (
                              <span
                                aria-hidden="true"
                                className="pointer-events-none absolute left-7 right-0 top-0 border-t"
                              />
                            ) : null}
                            <div className="pl-9">
                              <Text variant="subtext" theme="neutral">
                                {hiddenByToggleCount}{' '}
                                {visibleRows.length ? 'more ' : ''}hidden by the
                                filters above.{' '}
                                {stage.resources.some(
                                  (r) => r.frozen_by?.length
                                )
                                  ? 'Filters don’t change scope.'
                                  : 'They still reconcile.'}
                              </Text>
                            </div>
                          </div>
                        ) : null}
                      </div>
                    </section>
                  )
                })}

                {outOfConfig.length ? (
                  <div
                    className="border-t px-4 py-3"
                    data-testid="reconcile-out-of-config"
                  >
                    <Expand
                      id="reconcile-out-of-config"
                      isIconBeforeHeading
                      headerClassName="!px-0 !py-0 !justify-start"
                      heading={
                        <Text variant="subtext" theme="neutral">
                          {outOfConfig.length === 1
                            ? "1 deployed resource isn't in the target run. Reconcile leaves it as it is."
                            : `${outOfConfig.length} deployed resources aren't in the target run. Reconcile leaves them as they are.`}
                        </Text>
                      }
                    >
                      <ul className="flex flex-col gap-1 pt-2 pl-6">
                        {outOfConfig.map((resource) => (
                          <li key={resource.id}>
                            <Text variant="subtext" family="mono">
                              {resource.name}
                            </Text>
                          </li>
                        ))}
                      </ul>
                    </Expand>
                  </div>
                ) : null}

                <div className="flex flex-wrap justify-between gap-2 border-t px-4 py-3">
                  <Text variant="subtext" theme="neutral">
                    {stack
                      ? `${reconcileScope(resources, firstStage).length} to reconcile · ${awaitingCustomer ? '1 customer action' : '0 customer actions'}`
                      : 'Reconciling a stage includes every later stage.'}
                  </Text>
                  {stages.length ? (
                    <Text variant="subtext" theme="neutral">
                      {latestChecked ? (
                        <>
                          State checked{' '}
                          <Time
                            as="span"
                            variant="subtext"
                            theme="neutral"
                            format="relative"
                            time={latestChecked}
                          />
                        </>
                      ) : (
                        'No recent state scan'
                      )}
                    </Text>
                  ) : null}
                </div>
              </div>
            </div>
          </div>

          {review ? (
            <div className="min-w-0 order-first xl:order-last scroll-mt-20">
              {review}
            </div>
          ) : null}
        </div>
      ) : (
        <Text variant="subtext" theme="neutral">
          This install has no resources to reconcile.
        </Text>
      )}
    </>
  )
}

const StackStatus = ({ resource }: { resource: TInstallReconcileResource }) => {
  if (resource.category === 'in-sync') {
    return (
      <Tooltip
        tipContent="The applied stack template matches the target run. Nuon doesn’t monitor stack infrastructure for drift."
        tipContentClassName="max-w-xs whitespace-normal"
      >
        <Status status="success">
          {resource.stack?.applied_version_source === 'inferred'
            ? 'In sync (inferred)'
            : 'In sync'}
        </Status>
      </Tooltip>
    )
  }
  if (resource.category === 'unknown') {
    return (
      <Tooltip
        tipContent={resource.reason || 'Applied template unknown'}
        tipContentClassName="max-w-xs whitespace-normal"
      >
        <Status status="unknown">Unknown</Status>
      </Tooltip>
    )
  }
  switch (resource.stack?.desired_version_status) {
    case 'awaiting-user-run':
      return <Status status="awaiting-user-run">Awaiting customer</Status>
    case 'generating':
      return <Status status="in-progress">Generating</Status>
    case 'provisioning':
      return <Status status="in-progress">Applying</Status>
    case 'expired':
      return <Status status="expired">Expired</Status>
    case 'cancelled':
      return <Status status="cancelled">Canceled</Status>
    case 'error':
      return <Status status="error">Failed</Status>
    default:
      return (
        <Status status="pending">
          {isStackSetupPending(resource)
            ? 'Pending setup'
            : 'Template update needed'}
        </Status>
      )
  }
}
