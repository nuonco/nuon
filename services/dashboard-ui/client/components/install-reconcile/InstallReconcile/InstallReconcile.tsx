import type { ReactNode } from 'react'
import { useState } from 'react'
import { Badge } from '@/components/common/Badge'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Card } from '@/components/common/Card'
import { CheckboxInput } from '@/components/common/form/CheckboxInput'
import { ID } from '@/components/common/ID'
import { LabeledValue } from '@/components/common/LabeledValue'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { RunRef } from '@/components/install-alignment/LiveBuild'
import type {
  TAPIError,
  TInstallReconcile,
  TInstallReconcileResource,
} from '@/types'
import {
  DRIFT_CAUSES,
  isActionResource,
  isImageResource,
  reconcileScope,
  reconcileStages,
  resourceState,
  stageLabel,
} from './reconcile-utils'

export interface IInstallReconcile {
  branchRunHref?: string
  cancelAction?: ReactNode
  data?: TInstallReconcile
  deploymentHref?: string
  error?: TAPIError | null
  loading?: boolean
  onOpenStep?: (resource: TInstallReconcileResource) => void
  onReconcile?: (stage: number) => void
  onRetry?: () => void
  onViewChanges?: (resource: TInstallReconcileResource) => void
  onViewInputs?: () => void
  repo?: string
}

const isDrifted = (resource: TInstallReconcileResource) =>
  resource.category === 'changes-not-applied' ||
  resource.category === 'state-drift-detected'

const ResourceRow = ({
  onOpenStep,
  onViewChanges,
  resource,
  runActive,
}: {
  onOpenStep?: IInstallReconcile['onOpenStep']
  onViewChanges?: IInstallReconcile['onViewChanges']
  resource: TInstallReconcileResource
  runActive: boolean
}) => {
  const state = resourceState(resource, runActive)
  const stepAction =
    resource.phase_step_id &&
    (resource.phase === 'failed' || resource.phase === 'awaiting-approval')
      ? resource.phase === 'failed'
        ? 'View failure'
        : 'Review plan'
      : undefined

  return (
    <div
      className="flex flex-col gap-2 px-4 py-3 md:grid md:grid-cols-[minmax(0,2fr)_minmax(0,1.25fr)_minmax(0,1fr)_minmax(0,1fr)] md:items-center md:gap-4"
      data-testid="reconcile-resource"
      data-resource-id={resource.id}
    >
      <div className="flex flex-col gap-1 min-w-0">
        <Text weight="strong" className="truncate">
          {resource.name}
        </Text>
        {resource.drift_causes?.length ? (
          <div aria-label="Drift causes" className="flex flex-wrap gap-1.5">
            {DRIFT_CAUSES.filter(([cause]) =>
              resource.drift_causes?.includes(cause)
            ).map(([cause, label]) => (
              <Badge key={cause} size="sm" theme="warn">
                {label}
              </Badge>
            ))}
          </div>
        ) : null}
      </div>
      <Status status={state.status}>{state.text}</Status>
      <Text variant="subtext" theme="neutral">
        {resource.state_checked_at ? (
          <>
            Checked{' '}
            <Time
              as="span"
              variant="subtext"
              theme="neutral"
              format="relative"
              time={resource.state_checked_at}
            />
          </>
        ) : (
          'Not checked yet'
        )}
      </Text>
      <div className="flex items-center gap-2 md:justify-end">
        {stepAction && onOpenStep ? (
          <Button size="sm" onClick={() => onOpenStep(resource)}>
            {stepAction}
          </Button>
        ) : null}
        {isDrifted(resource) && onViewChanges ? (
          <Button
            size="sm"
            variant="ghost"
            onClick={() => onViewChanges(resource)}
          >
            View changes
          </Button>
        ) : null}
      </div>
    </div>
  )
}

export const InstallReconcile = ({
  branchRunHref,
  cancelAction,
  data,
  deploymentHref,
  error,
  loading,
  onOpenStep,
  onReconcile,
  onRetry,
  onViewChanges,
  onViewInputs,
  repo,
}: IInstallReconcile) => {
  const [showActions, setShowActions] = useState(false)
  const [showImages, setShowImages] = useState(false)

  if (error && !data) {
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

  const run = data?.latest_run
  const runActive = !!run?.active
  const stages = reconcileStages(data?.resources)
  const firstStage = stages[0]?.stage
  const primaryStage = stages.find(
    ({ stage }) => reconcileScope(data?.resources, stage).length
  )?.stage
  const actionsCount = data?.resources.filter(isActionResource).length ?? 0
  const imagesCount = data?.resources.filter(isImageResource).length ?? 0
  const isVisible = (resource: TInstallReconcileResource) =>
    isActionResource(resource)
      ? showActions
      : isImageResource(resource)
        ? showImages
        : true

  return (
    <div className="flex flex-col gap-6" data-testid="install-reconcile">
      <Banner theme="info">
        Reconcile deploys drifted resources in stage order, one resource at a
        time. Each resource is checked right before it runs, so resources
        already in sync are skipped. Other deployments to this install wait
        until reconcile finishes.
      </Banner>

      <Card className="!gap-4">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex flex-wrap gap-x-8 gap-y-3">
            <LabeledValue
              label={runActive ? 'Reconciling to' : 'Desired build'}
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
            <LabeledValue label="Inputs">
              {(runActive ? run?.inputs_id : data?.inputs_id) ? (
                <span className="flex items-center gap-2">
                  <ID>{runActive ? run?.inputs_id : data?.inputs_id}</ID>
                  {onViewInputs ? (
                    <Button size="sm" variant="ghost" onClick={onViewInputs}>
                      View inputs
                    </Button>
                  ) : null}
                </span>
              ) : (
                <Text variant="subtext">None</Text>
              )}
            </LabeledValue>
            {run ? (
              <LabeledValue label="Last reconcile">
                <span className="flex items-center gap-2">
                  <Status status={runActive ? 'in-progress' : run.status} />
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
              {deploymentHref ? (
                <Link href={deploymentHref}>View deployment</Link>
              ) : null}
              {runActive ? cancelAction : null}
            </div>
          ) : null}
        </div>
        {runActive ? (
          <Text variant="subtext" theme="neutral">
            This run stays pinned to the build and inputs above. Changes saved
            after it started are picked up by the next reconcile.
          </Text>
        ) : null}
      </Card>

      {actionsCount || imagesCount ? (
        <div
          className="flex flex-wrap items-center gap-1"
          data-testid="reconcile-filters"
        >
          <Text variant="subtext" theme="neutral" className="mr-1">
            Show:
          </Text>
          {imagesCount ? (
            <CheckboxInput
              name="reconcile-show-images"
              labelProps={{
                labelText: `Images (${imagesCount})`,
                labelTextProps: { variant: 'subtext' },
              }}
              checked={showImages}
              onChange={(event) => setShowImages(event.target.checked)}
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
              onChange={(event) => setShowActions(event.target.checked)}
            />
          ) : null}
        </div>
      ) : null}

      {stages.length ? (
        stages.map((stage) => {
          const scope = reconcileScope(data?.resources, stage.stage)
          const drifted = stage.resources.filter((r) => r.needs_reconcile)
          const visibleRows = stage.resources.filter(isVisible)
          const isFirst = stage.stage === firstStage
          return (
            <section
              key={stage.stage}
              aria-label={stageLabel(stage)}
              data-testid="reconcile-stage"
            >
              <Card className="!p-0 !gap-0">
                <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 border-b">
                  <span className="flex items-center gap-2">
                    <Text weight="strong">{stageLabel(stage)}</Text>
                    <Badge
                      size="sm"
                      theme={drifted.length ? 'warn' : 'neutral'}
                    >
                      {drifted.length
                        ? `${drifted.length} to reconcile`
                        : 'Nothing to reconcile'}
                    </Badge>
                  </span>
                  {onReconcile ? (
                    <Button
                      size="sm"
                      variant={
                        stage.stage === primaryStage && !runActive
                          ? 'primary'
                          : undefined
                      }
                      disabled={runActive || !scope.length}
                      onClick={() => onReconcile(stage.stage)}
                      tooltipProps={
                        runActive || !scope.length
                          ? {
                              tipContent: runActive
                                ? 'A reconcile is already running.'
                                : 'Nothing to reconcile from this stage onward.',
                            }
                          : undefined
                      }
                    >
                      {isFirst ? 'Reconcile all' : 'Reconcile from here'}
                    </Button>
                  ) : null}
                </div>
                <div className="flex flex-col divide-y">
                  {visibleRows.map((resource) => (
                    <ResourceRow
                      key={resource.id}
                      resource={resource}
                      runActive={runActive}
                      onOpenStep={onOpenStep}
                      onViewChanges={onViewChanges}
                    />
                  ))}
                  {stage.resources.length > visibleRows.length ? (
                    <div className="px-4 py-3">
                      <Text variant="subtext" theme="neutral">
                        {stage.resources.length - visibleRows.length} more
                        hidden by the filters above. They still reconcile.
                      </Text>
                    </div>
                  ) : null}
                </div>
              </Card>
            </section>
          )
        })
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
