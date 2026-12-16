import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { EmptyState } from '@/components/common/EmptyState'
import { Expand } from '@/components/common/Expand'
import { Link } from '@/components/common/Link'
import { Dropdown } from '@/components/common/Dropdown'
import { Menu } from '@/components/common/Menu'
import { Status } from '@/components/common/Status'
import { Text } from '@/components/common/Text'
import { Time } from '@/components/common/Time'
import { RunRef } from '@/components/install-alignment/LiveBuild'
import type { IInstallReconcile } from './InstallReconcile'
import {
  changeTitle,
  cycleStatus,
  cycleTrigger,
  workflowName,
} from './history-changes'

export const ReconcileLive = ({
  data,
  error,
  onRetry,
  deploymentHref,
  branchRunHref,
  desiredHref,
  onOpenStep,
  renderWorkflow,
  onViewInputs,
  onCycleChanges,
  cancelAction,
  stages,
  selectStage,
  review,
}: IInstallReconcile & {
  stages: number[]
  selectStage: (stage: number) => void
  review: React.ReactNode
}) => {
  const run = data?.latest_run
  if (error && !data)
    return (
      <EmptyState
        variant="diagram"
        emptyTitle="Live reconcile failed to load"
        emptyMessage={
          error.description || error.error || 'Try again in a moment.'
        }
        action={onRetry ? <Button onClick={onRetry}>Try again</Button> : null}
      />
    )
  if (!run?.active)
    return (
      <div className="flex flex-col gap-6">
        {run?.handoff_failed && (
          <Banner theme="error">
            Next reconcile failed to start. Review the latest changes on
            Overview.
          </Banner>
        )}
        <EmptyState
          variant="diagram"
          emptyTitle={
            run?.restart_stage
              ? `Restarting from stage ${run.restart_stage}`
              : data?.draining
                ? 'Waiting for deployments to stop'
                : 'No active reconcile'
          }
          emptyMessage={
            run?.restart_stage || data?.draining || data?.mode === 'continuous'
              ? 'The next reconcile appears here when it starts.'
              : 'Start a reconcile from Overview, or turn on continuous mode.'
          }
        />
        {run && (
          <div className="flex flex-wrap items-center gap-3">
            <Text>Last reconcile</Text>
            <Status status={run.status} />
            {(run.finished_at || run.created_at) && (
              <Time
                time={run.finished_at || run.created_at}
                format="relative"
              />
            )}
            {deploymentHref && <Link href={deploymentHref}>View workflow</Link>}
          </div>
        )}
      </div>
    )
  const blocker = data?.resources?.find(
    (r) => r.phase === 'failed' || r.phase === 'awaiting-approval'
  )
  const inputsChanged = run.inputs_id !== data?.inputs_id
  const configChanged = run.app_config_id !== data?.app_config_id
  const workflows = run.workflows?.length
    ? run.workflows.toSorted((a, b) => (b.sequence ?? 0) - (a.sequence ?? 0))
    : run.workflow_id
      ? [{ workflow_id: run.workflow_id, status: run.status, sequence: 1 }]
      : []
  return (
    <div className="flex min-w-0 flex-col gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-col gap-2">
          <div className="flex flex-wrap items-center gap-3">
            <Text weight="strong">{changeTitle(run)}</Text>
            <Status status={run.status}>{cycleStatus(run.status)}</Status>
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <Text variant="subtext" theme="neutral">
              {cycleTrigger(run)} · From stage {run.stage ?? 1}
            </Text>
            {run.created_at && (
              <Time time={run.created_at} format="relative" variant="subtext" />
            )}
            {run.branch_run && (
              <RunRef origin={{ run: run.branch_run }} href={branchRunHref} />
            )}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {run.inputs_id && onViewInputs && (
            <Button onClick={onViewInputs}>
              {inputsChanged ? 'View input changes' : 'View inputs'}
            </Button>
          )}
          {run.id && onCycleChanges && (
            <Button onClick={onCycleChanges}>View changes</Button>
          )}
          {!run.restart_stage && !data?.draining && stages.length > 0 && (
            <Dropdown
              id="restart-stage"
              buttonText="Restart from stage"
              alignment="right"
            >
              <Menu className="max-h-80 min-w-40 overflow-y-auto">
                {stages.map((stage) => (
                  <Button
                    isMenuButton
                    key={stage}
                    onClick={() => selectStage(stage)}
                  >
                    Stage {stage}
                  </Button>
                ))}
              </Menu>
            </Dropdown>
          )}
          {!run.restart_stage && cancelAction}
        </div>
      </div>
      {error && (
        <Banner theme="warn">
          Refresh failed. Showing the last loaded cycle.
        </Banner>
      )}
      {run.restart_stage ? (
        <Banner theme="info">
          Restart requested. After the current step group, a new reconcile
          starts from stage {run.restart_stage} with the latest changes.
        </Banner>
      ) : (
        review
      )}
      {data?.pending_changes && (
        <div className="flex flex-col gap-1">
          <Text weight="strong">
            Changes saved since this reconcile started
          </Text>
          {configChanged && data?.branch_run && (
            <RunRef origin={{ run: data.branch_run }} href={desiredHref} />
          )}
          <Text variant="subtext" theme="neutral">
            {run.restart_stage
              ? 'The restart uses these changes.'
              : data.mode !== 'continuous'
                ? 'Start a new reconcile to apply them.'
                : run.follow_up || (run.stage ?? 1) > 1
                  ? 'Continuous mode checks for remaining changes when this reconcile finishes.'
                  : 'No automatic follow-up has been requested yet.'}
          </Text>
        </div>
      )}
      {!workflows.length && (
        <Text theme="neutral">Waiting for the workflow to start.</Text>
      )}
      {workflows.map(
        (w) =>
          w.workflow_id && (
            <Expand
              key={w.workflow_id}
              id={`live-${w.workflow_id}`}
              isOpen={w.workflow_id === run.workflow_id}
              isIconBeforeHeading
              heading={
                <span className="flex flex-wrap items-center gap-3">
                  <Text weight="strong">{workflowName(run)}</Text>
                  {workflows.length > 1 && (
                    <Text variant="subtext">Attempt {w.sequence}</Text>
                  )}
                  <Status status={w.status}>{cycleStatus(w.status)}</Status>
                </span>
              }
            >
              <div className="flex min-w-0 flex-col gap-4 p-2">
                {renderWorkflow?.(
                  w.workflow_id,
                  w.workflow_id === run.workflow_id &&
                    !run.restart_stage &&
                    !data?.draining,
                  !!review
                )}
              </div>
            </Expand>
          )
      )}
      {!run.restart_stage &&
        blocker?.phase_step_id &&
        onOpenStep &&
        !run.workflow_id && (
          <Button onClick={() => onOpenStep(blocker)}>
            {blocker.phase === 'failed' ? 'View failure' : 'Review plan'}
          </Button>
        )}
    </div>
  )
}
