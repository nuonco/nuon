import type { ReactNode } from 'react'
import { useState } from 'react'
import { Badge } from '@/components/common/Badge'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { RunRef } from '@/components/install-alignment/LiveBuild'
import { SectionHeader } from '@/components/layout/SectionHeader'
import { panelTriggerClass } from '@/components/surfaces/panel-trigger'
import type {
  TAPIError,
  TSetFreezeBody,
  TInstallReconcile,
  TInstallReconcileResource,
} from '@/types'
import { ReconcileLive } from './ReconcileLive'
import { ReconcileMode } from './ReconcileMode'
import { ResourceTable } from './ResourceTable'
import { cycleStatus } from './history-changes'
import { ReconcileReview, type TReconcileReviewValues } from './ReconcileReview'
import {
  isOutOfConfigResource,
  reconcileScope,
  reconcileStages,
} from './reconcile-utils'

export interface IInstallReconcile {
  live?: boolean
  renderWorkflow?: (
    workflowId: string,
    active: boolean,
    reviewing?: boolean
  ) => ReactNode
  onCycleChanges?: () => void
  liveHref?: string
  stackHref?: string
  onFreeze?: (body: TSetFreezeBody) => Promise<void>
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

export const InstallReconcile = (props: IInstallReconcile) => {
  const {
    branchRunHref,
    cancelAction,
    data,
    deploymentHref,
    error,
    initialReviewStage,
    isStarting = false,
    loading,
    onReconcile,
    onResetStartError,
    onRetry,
    onViewInputs,
    repo,
    startError,
    liveHref,
    live,
  } = props
  const [reviewStage, setReviewStage] = useState<number | undefined>(
    initialReviewStage
  )

  if (loading && !data) {
    if (live) {
      return (
        <div
          className="flex min-w-0 flex-col gap-6"
          role="status"
          aria-busy="true"
          aria-label="Loading live reconcile"
        >
          <div className="flex flex-col gap-2">
            <div className="flex flex-wrap items-center gap-3">
              <Text loading loadingWidth={24} />
              <Status loading />
            </div>
            <Text variant="subtext" loading loadingWidth={30} />
          </div>
          <Loading variant="large" />
        </div>
      )
    }

    return (
      <div
        className="flex flex-col gap-5"
        role="status"
        aria-busy="true"
        aria-label="Loading reconcile state"
        data-testid="install-reconcile"
      >
        <SectionHeader
          title="Reconcile mode"
          description="Review deployment scope and reconcile the install in dependency order."
          status={<Badge loading loadingWidth={10} />}
        />
        <div className="flex flex-wrap gap-x-8 gap-y-3">
          <LabeledValue label="Target run">
            <Text variant="subtext" loading loadingWidth={18} />
          </LabeledValue>
          <LabeledValue label="Install inputs">
            <Text variant="subtext" loading loadingWidth={12} />
          </LabeledValue>
          <LabeledValue label="Last reconcile">
            <Status loading />
          </LabeledValue>
        </div>
        <div className="overflow-x-auto rounded-lg border">
          <div className="min-w-[640px]">
            <div
              aria-hidden="true"
              className="grid grid-cols-[minmax(0,1.5fr)_minmax(0,1.6fr)_13rem] gap-4 px-4 py-3 bg-cool-grey-100 dark:bg-dark-grey-700"
            >
              <Text variant="label" theme="neutral">
                Resource
              </Text>
              <Text variant="label" theme="neutral">
                Drift
              </Text>
              <Text variant="label" theme="neutral" />
            </div>
            {[16, 22, 18, 14].map((width, index) => (
              <div
                key={index}
                className="grid grid-cols-[minmax(0,1.5fr)_minmax(0,1.6fr)_13rem] items-center gap-4 border-t px-4 py-3"
              >
                <Text loading loadingWidth={width} />
                <Status loading />
                <div className="flex justify-end">
                  <Text variant="subtext" loading loadingWidth={10} />
                </div>
              </div>
            ))}
          </div>
        </div>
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

  const draining = !!data?.draining
  const resources = (data?.resources ?? []).filter(
    (resource) =>
      resource.category !== 'disabled' && !isOutOfConfigResource(resource)
  )
  const run = data?.latest_run
  const runActive = !!run?.active
  const activeReviewStage = draining ? undefined : reviewStage
  const stages = reconcileStages(resources)
  const firstStage = stages[0]?.stage ?? 1
  const lastStage = stages.at(-1)?.stage ?? firstStage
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
        frozen={reviewInStage.filter((r) => r.frozen_by?.length)}
        skipped={
          reviewInStage.filter(
            (r) => !r.frozen_by?.length && !r.needs_reconcile
          ).length
        }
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

  return (
    <div className="flex flex-col gap-5" data-testid="install-reconcile">
      <ReconcileMode
        data={data}
        isUpdatingMode={props.isUpdatingMode}
        onSwitchMode={props.onSwitchMode}
        onExitMode={props.onExitMode}
        onForceCancelDrain={props.onForceCancelDrain}
      />
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex flex-wrap gap-x-8 gap-y-3">
          <LabeledValue
            label={runActive ? 'Reconciling to' : 'Target run'}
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
              <Text variant="subtext">No linked branch run</Text>
            )}
          </LabeledValue>
          <LabeledValue
            label={runActive ? 'Pinned install inputs' : 'Install inputs'}
          >
            {(runActive ? run?.inputs_id : data?.inputs_id) ? (
              onViewInputs ? (
                <Button
                  size="sm"
                  variant="ghost"
                  className={panelTriggerClass}
                  onClick={onViewInputs}
                >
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

      {data?.retry_blocked_by_freeze && (
        <Banner theme="warn">
          The failed cycle includes frozen resources. Start a new cycle to skip
          them.
        </Banner>
      )}
      <ResourceTable
        data={data}
        onFreeze={props.onFreeze}
        stackHref={props.stackHref}
        resources={resources}
        stages={stages}
        activeReviewStage={activeReviewStage}
        selectStage={onReconcile ? selectStage : undefined}
        review={review}
        onHistory={props.onHistory}
        onOpenStep={props.onOpenStep}
        onViewChanges={props.onViewChanges}
      />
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
