import type { ReactNode } from 'react'
import { useState } from 'react'
import { Badge } from '@/components/common/Badge'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { ContextTooltip } from '@/components/common/ContextTooltip'
import { EmptyState } from '@/components/common/EmptyState'
import { Expand } from '@/components/common/Expand'
import { CheckboxInput } from '@/components/common/form/CheckboxInput'
import { Icon } from '@/components/common/Icon'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'
import { RadioFilterDropdown } from '@/components/common/RadioFilterDropdown'
import { SearchInput } from '@/components/common/SearchInput'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { Tooltip } from '@/components/common/Tooltip'
import { RunRef } from '@/components/install-alignment/LiveBuild'
import { SectionHeader } from '@/components/layout/SectionHeader'
import type {
  TAPIError,
  TInstallReconcile,
  TInstallReconcileMode,
  TInstallReconcileResource,
} from '@/types'
import { ReconcileLive } from './ReconcileLive'
import { cycleStatus } from './history-changes'
import { ReconcileReview, type TReconcileReviewValues } from './ReconcileReview'
import {
  DRIFT_TYPES,
  driftTypesOf,
  isActionResource,
  isDriftedResource,
  isImageResource,
  isOutOfConfigResource,
  latestStateCheckedAt,
  reconcileScope,
  reconcileStages,
  resourcePhase,
  stageLabel,
  type TDriftTypeKey,
} from './reconcile-utils'

export interface IInstallReconcile {
  live?: boolean
  renderWorkflow?: (workflowId: string, active: boolean) => ReactNode
  onCycleChanges?: () => void
  liveHref?: string
  historyHref?: string
  desiredHref?: string
  onHistory?: (resource: TInstallReconcileResource) => void
  branchRunHref?: string
  cancelAction?: ReactNode
  data?: TInstallReconcile
  deploymentHref?: string
  error?: TAPIError | null
  initialReviewStage?: number
  isStarting?: boolean
  isUpdatingMode?: boolean
  loading?: boolean
  onExitMode?: () => void
  onForceCancelDrain?: () => void
  onOpenStep?: (resource: TInstallReconcileResource) => void
  onReconcile?: (
    stage: number,
    values: TReconcileReviewValues,
    onSuccess: () => void
  ) => void
  onResetStartError?: () => void
  onRetry?: () => void
  onSwitchMode?: (mode: 'manual' | 'continuous') => void
  onViewChanges?: (resource: TInstallReconcileResource) => void
  onViewInputs?: () => void
  repo?: string
  startError?: TAPIError | null
}

type TResourceTypeFilter = 'sandbox' | 'component' | 'image' | 'action'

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
        Not in current config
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

const ResourceRow = ({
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
            size="sm"
            className="-ml-2 max-w-full"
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
      <div className="flex items-center justify-end gap-1">
        {stepAction && onOpenStep ? (
          <Button size="sm" onClick={() => onOpenStep(resource)}>
            {stepAction}
          </Button>
        ) : null}
        {drifted && onViewChanges ? (
          <Button
            size="sm"
            variant="ghost"
            aria-label={`View changes for ${resource.name}`}
            onClick={() => onViewChanges(resource)}
          >
            <Icon variant="EyeIcon" />
            View changes
          </Button>
        ) : null}
        {onHistory ? (
          <Button
            size="sm"
            variant="ghost"
            aria-label={`Attempts for ${resource.name}`}
            onClick={() => onHistory(resource)}
          >
            {resource.failure_count
              ? `${resource.failure_count} ${resource.failure_count === 1 ? 'failure' : 'failures'}`
              : 'Attempts'}
          </Button>
        ) : null}
      </div>
    </div>
  )
}

export const InstallReconcile = (props: IInstallReconcile) => {
  const {
    branchRunHref,
    cancelAction,
    data,
    deploymentHref,
    error,
    initialReviewStage,
    isStarting = false,
    isUpdatingMode = false,
    loading,
    onExitMode,
    onForceCancelDrain,
    onOpenStep,
    onReconcile,
    onResetStartError,
    onRetry,
    onSwitchMode,
    onViewChanges,
    onViewInputs,
    repo,
    startError,
    onHistory,
    liveHref,
    live,
  } = props
  const [search, setSearch] = useState('')
  const [typeFilter, setTypeFilter] = useState<TResourceTypeFilter>()
  const [driftFilter, setDriftFilter] = useState<TDriftTypeKey>()
  const [showActions, setShowActions] = useState(false)
  const [showImages, setShowImages] = useState(false)
  const [reviewStage, setReviewStage] = useState<number | undefined>(
    initialReviewStage
  )
  const [hoverStage, setHoverStage] = useState<number>()

  if (loading && !data) {
    return (
      <div className="flex items-center gap-2" role="status" aria-busy>
        <Loading />
        <Text variant="subtext" theme="neutral">
          Loading reconcile state
        </Text>
      </div>
    )
  }

  if (!live && error && !data) {
    return (
      <Banner theme="error" data-testid="reconcile-error">
        <div className="flex flex-wrap items-center justify-between gap-3 w-full">
          <Text variant="subtext">
            Unable to load reconcile state. {error.description || error.error}
          </Text>
          {onRetry ? <Button onClick={onRetry}>Try again</Button> : null}
        </div>
      </Banner>
    )
  }

  const mode: TInstallReconcileMode =
    data?.mode === 'manual' || data?.mode === 'continuous' ? data.mode : 'off'
  const modeEnabled = mode === 'manual' || mode === 'continuous'
  const continuous = mode === 'continuous'
  const draining = !!data?.draining
  const outOfConfig = (data?.resources ?? []).filter(isOutOfConfigResource)
  const resources = (data?.resources ?? []).filter(
    (resource) =>
      resource.category !== 'disabled' && !isOutOfConfigResource(resource)
  )
  const run = data?.latest_run
  const runActive = !!run?.active
  const activeReviewStage = draining ? undefined : reviewStage
  const highlightStage = activeReviewStage ?? hoverStage
  const stages = reconcileStages(resources)
  const firstStage = stages[0]?.stage ?? 1
  const lastStage = stages.at(-1)?.stage ?? firstStage
  const latestChecked = latestStateCheckedAt(resources)

  const actionsCount = resources.filter(isActionResource).length
  const imagesCount = resources.filter(isImageResource).length

  const isShownByTypeToggle = (resource: TInstallReconcileResource) =>
    isActionResource(resource)
      ? showActions
      : isImageResource(resource)
        ? showImages
        : true

  const matchesSearchAndDropdowns = (resource: TInstallReconcileResource) => {
    if (typeFilter === 'sandbox' && resource.kind !== 'sandbox') return false
    if (
      typeFilter === 'component' &&
      (resource.kind !== 'component' || isActionResource(resource))
    ) {
      return false
    }
    if (typeFilter === 'image' && !isImageResource(resource)) return false
    if (typeFilter === 'action' && !isActionResource(resource)) return false
    if (driftFilter && !resource.drift_causes?.includes(driftFilter)) {
      return false
    }
    if (
      search &&
      !(resource.name ?? '').toLowerCase().includes(search.toLowerCase())
    ) {
      return false
    }
    return true
  }

  const isVisible = (resource: TInstallReconcileResource) =>
    isShownByTypeToggle(resource) && matchesSearchAndDropdowns(resource)

  const visibleCount = resources.filter(isVisible).length
  const hasActiveSearchOrDropdown = Boolean(search || typeFilter || driftFilter)

  const showRunColumn =
    runActive ||
    resources.some(
      (resource) =>
        resource.phase === 'failed' || resource.phase === 'awaiting-approval'
    )

  const rowColumns = showRunColumn
    ? 'grid-cols-[minmax(0,1.4fr)_minmax(0,1.4fr)_minmax(0,1.2fr)_14rem]'
    : 'grid-cols-[minmax(0,1.5fr)_minmax(0,1.6fr)_9rem]'

  const typeOptions = [
    { value: 'sandbox', label: 'Sandbox' },
    { value: 'component', label: 'Component' },
    ...(showImages ? [{ value: 'image', label: 'Image' }] : []),
    ...(showActions ? [{ value: 'action', label: 'Action' }] : []),
  ]

  const selectStage = (stage: number) => {
    if (draining) return
    onResetStartError?.()
    setReviewStage(stage)
  }

  const closeReview = () => {
    onResetStartError?.()
    setReviewStage(undefined)
  }

  const reviewInStage =
    activeReviewStage !== undefined
      ? resources.filter((r) => (r.stage ?? 1) >= activeReviewStage)
      : []
  const reviewScope =
    activeReviewStage !== undefined
      ? reconcileScope(resources, activeReviewStage)
      : []

  const review =
    activeReviewStage !== undefined && onReconcile ? (
      <ReconcileReview
        key={activeReviewStage}
        stage={activeReviewStage}
        firstStage={activeReviewStage <= firstStage}
        lastStage={lastStage}
        resources={reviewScope}
        skipped={reviewInStage.length - reviewScope.length}
        isPending={isStarting}
        restart={runActive}
        error={startError}
        onClose={closeReview}
        onSubmit={(values) =>
          onReconcile(activeReviewStage, values, closeReview)
        }
      />
    ) : null
  if (live)
    return (
      <ReconcileLive
        {...props}
        stages={onReconcile ? stages.map((s) => s.stage) : []}
        selectStage={selectStage}
        review={review}
      />
    )

  const renderedStages = stages.filter((stage) => {
    if (!hasActiveSearchOrDropdown) return true
    return stage.resources.some(isVisible)
  })

  const modeLabel = !modeEnabled
    ? 'Reconcile mode off'
    : continuous
      ? 'Reconcile mode · Continuous'
      : 'Reconcile mode · Manual'

  const modeActions =
    modeEnabled && (onSwitchMode || onExitMode) ? (
      <div className="flex flex-wrap items-center gap-2">
        {onSwitchMode ? (
          <Button
            variant="secondary"
            disabled={draining || isUpdatingMode}
            onClick={() => onSwitchMode(continuous ? 'manual' : 'continuous')}
          >
            Switch to {continuous ? 'Manual' : 'Continuous'}
          </Button>
        ) : null}
        {onExitMode ? (
          <Button
            variant="secondary"
            disabled={runActive || isUpdatingMode}
            tooltipProps={
              runActive
                ? {
                    className: 'inline-flex',
                    tipContent:
                      'Cancel the active reconciliation before exiting Reconcile mode.',
                  }
                : undefined
            }
            onClick={onExitMode}
          >
            Exit Reconcile mode
          </Button>
        ) : null}
      </div>
    ) : undefined

  return (
    <div className="flex flex-col gap-5" data-testid="install-reconcile">
      <SectionHeader
        title="Reconcile mode"
        description="Review deployment scope and reconcile the install in dependency order."
        status={
          <Tooltip
            tipContent={
              continuous
                ? 'Changes reconcile automatically. Plans approve automatically when policies pass.'
                : 'Start each cycle manually. Deployments and runbooks with deploy steps pause in Reconcile mode.'
            }
          >
            <Badge theme={modeEnabled ? 'info' : 'neutral'}>{modeLabel}</Badge>
          </Tooltip>
        }
        actions={modeActions}
      />

      {modeEnabled && draining ? (
        <Banner theme="warn">
          <div
            role="status"
            className="flex flex-wrap items-center justify-between gap-3 w-full"
          >
            <div className="flex items-center gap-3">
              {draining ? <Loading /> : null}
              <Text variant="subtext">
                Waiting for active deployments and deploy runbooks to finish
                their current step group before stopping.
              </Text>
            </div>
            {draining && onForceCancelDrain ? (
              <Button
                size="sm"
                variant="danger"
                disabled={isUpdatingMode}
                onClick={onForceCancelDrain}
              >
                Force cancel runs
              </Button>
            ) : null}
          </div>
        </Banner>
      ) : null}

      {run?.restart_stage ? (
        <Banner theme="info">
          <div role="status" className="flex flex-wrap items-center gap-3">
            <Loading />
            <Text variant="subtext">
              Restart requested. The current run stops after its active step
              group, then a new run starts from stage {run.restart_stage}.
            </Text>
          </div>
        </Banner>
      ) : null}

      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex flex-wrap gap-x-8 gap-y-3">
          <LabeledValue
            label={runActive ? 'Reconciling to' : 'Desired configuration'}
          >
            {(runActive ? run?.branch_run : data?.branch_run) ? (
              <RunRef
                origin={{
                  run: runActive ? run?.branch_run : data?.branch_run,
                }}
                href={branchRunHref}
                repo={repo}
              />
            ) : (
              <Text variant="subtext">Latest app configuration</Text>
            )}
          </LabeledValue>
          <LabeledValue
            label={runActive ? 'Pinned install inputs' : 'Install inputs'}
          >
            {(runActive ? run?.inputs_id : data?.inputs_id) ? (
              onViewInputs ? (
                <Button size="sm" variant="secondary" onClick={onViewInputs}>
                  View inputs
                </Button>
              ) : (
                <Text variant="subtext">Configured</Text>
              )
            ) : (
              <Text variant="subtext">None</Text>
            )}
          </LabeledValue>
          {run ? (
            <LabeledValue
              label={runActive ? 'Current cycle' : 'Last reconcile'}
            >
              <span className="flex items-center gap-2">
                <Status status={run.status}>{cycleStatus(run.status)}</Status>
                {run.created_at ? (
                  <Time
                    variant="subtext"
                    format="relative"
                    time={run.created_at}
                  />
                ) : null}
              </span>
            </LabeledValue>
          ) : null}
        </div>
        {run ? (
          <div className="flex items-center gap-2">
            {runActive && liveHref ? (
              <Link href={liveHref}>View live reconcile</Link>
            ) : deploymentHref ? (
              <Link href={deploymentHref}>View deployment</Link>
            ) : null}
            {runActive ? cancelAction : null}
          </div>
        ) : null}
      </div>

      {resources.length ? (
        <div
          className="flex flex-wrap items-center gap-3"
          data-testid="reconcile-filters"
        >
          <SearchInput
            aria-label="Search resources"
            placeholder="Search resources..."
            value={search}
            onChange={setSearch}
          />
          <RadioFilterDropdown
            id="reconcile-resource-type"
            label="Type"
            selected={typeFilter}
            onChange={(value) =>
              setTypeFilter(value as TResourceTypeFilter | undefined)
            }
            options={typeOptions}
          />
          <RadioFilterDropdown
            id="reconcile-drift-type"
            label="Drift type"
            selected={driftFilter ?? 'all'}
            onChange={(value) =>
              setDriftFilter(
                !value || value === 'all' ? undefined : (value as TDriftTypeKey)
              )
            }
            options={[
              { value: 'all', label: 'All' },
              ...DRIFT_TYPES.map(({ key, label }) => ({
                value: key,
                label,
              })),
            ]}
          />
          {imagesCount ? (
            <CheckboxInput
              name="reconcile-show-images"
              labelProps={{
                labelText: `Images (${imagesCount})`,
                labelTextProps: { variant: 'subtext' },
              }}
              checked={showImages}
              onChange={(event) => {
                const checked = event.target.checked
                setShowImages(checked)
                if (!checked && typeFilter === 'image') {
                  setTypeFilter(undefined)
                }
              }}
            />
          ) : null}
          {actionsCount ? (
            <CheckboxInput
              name="reconcile-show-actions"
              labelProps={{
                labelText: `Actions (${actionsCount})`,
                labelTextProps: { variant: 'subtext' },
              }}
              checked={showActions}
              onChange={(event) => {
                const checked = event.target.checked
                setShowActions(checked)
                if (!checked && typeFilter === 'action') {
                  setTypeFilter(undefined)
                }
              }}
            />
          ) : null}
          <Text variant="subtext" theme="neutral">
            {visibleCount} of {resources.length} resources · Filters only change
            visibility
          </Text>
        </div>
      ) : null}

      {stages.length ? (
        <div
          className={`grid gap-4 min-w-0 items-start ${
            activeReviewStage !== undefined
              ? 'xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]'
              : ''
          }`}
        >
          <div className="min-w-0 flex flex-col gap-3">
            <div
              aria-label="Resources by stage"
              className="overflow-x-auto rounded-lg border"
            >
              <div
                className={showRunColumn ? 'min-w-[740px]' : 'min-w-[580px]'}
              >
                <div
                  aria-hidden="true"
                  className={`grid ${rowColumns} gap-4 px-4 py-2 bg-cool-grey-100 dark:bg-dark-grey-700`}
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
                        inScope
                          ? 'bg-primary-50/60 dark:bg-primary-900/20 shadow-[inset_2px_0_0_var(--color-primary-500)]'
                          : ''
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
                        {onReconcile ? (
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
                                isFirst && !runActive ? 'primary' : 'secondary'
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
                                  ? 'Waiting for active deployments to stop.'
                                  : !scope.length
                                    ? 'Nothing to reconcile from this stage onward.'
                                    : stage.stage === lastStage
                                      ? `Reconciles stage ${stage.stage} · ${scope.length} ${scope.length === 1 ? 'resource' : 'resources'}`
                                      : `Reconciles stages ${stage.stage}–${lastStage} · ${scope.length} ${scope.length === 1 ? 'resource' : 'resources'}`,
                                ...(runActive && scope.length && !draining
                                  ? {
                                      tipContent: `Stops the running reconcile after its current step group, then reconciles from stage ${stage.stage}.`,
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
                                filters above. They still reconcile.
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
                            ? "1 deployed resource isn't in this configuration. Reconcile leaves it as it is."
                            : `${outOfConfig.length} deployed resources aren't in this configuration. Reconcile leaves them as they are.`}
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
                    Reconciling a stage includes every later stage.
                  </Text>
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

      {error ? (
        <div role="alert">
          <Text variant="subtext" theme="error">
            Refreshing failed. Showing the last loaded state.{' '}
            {error.description || error.error}
          </Text>
        </div>
      ) : null}
    </div>
  )
}
