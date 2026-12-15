import { useQuery } from '@tanstack/react-query'
import { useNavigate } from 'react-router'
import { Button } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { DriftChangesPanel } from '@/components/install-alignment/DriftChangesPanel'
import { useOriginHref } from '@/components/install-alignment/LiveBuild'
import { ReconcileInputsPanel } from '@/components/install-reconcile/ReconcileInputsPanel'
import { Toast } from '@/components/surfaces/Toast'
import { CancelWorkflowButton } from '@/components/workflows/CancelWorkflow'
import { useInstall } from '@/hooks/use-install'
import { useInstallPage } from '@/hooks/use-install-path'
import { useInstallReconcile } from '@/hooks/use-install-reconcile'
import { useOrg } from '@/hooks/use-org'
import { useSetInstallReconcileMode } from '@/hooks/use-set-install-reconcile-mode'
import { useStartInstallReconcile } from '@/hooks/use-start-install-reconcile'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useToast } from '@/hooks/use-toast'
import { getWorkflow } from '@/lib'
import { usesReconcileHistory } from '@/lib/install-path'
import { useReconcileStep } from './use-reconcile-step'
import { EnterReconcileModeModal } from './EnterReconcileModeModal'
import { ExitReconcileModeModal } from './ExitReconcileModeModal'
import { InstallReconcile } from './InstallReconcile'
import { ResourceAttempts } from './ReconcileHistory'
import { CyclePanel } from './CycleEvent'
import { WorkflowProvider } from '@/providers/workflow-provider'
import { DeploymentLiveView } from '@/components/installs/DeploymentLiveView/DeploymentLiveView'
import { Link } from '@/components/common/Link'
import { Loading } from '@/components/common/Loading'

type TModalHostProps = {
  modalId?: string
  modalKey?: string
  isVisible?: boolean
}

export const DeploymentModeAction = () => {
  const { org, install, nested } = useInstallPage()
  const { addModal } = useSurfaces()
  if (!nested || !org?.features?.reconcile) return null
  if (usesReconcileHistory(org.features, install.reconcile_mode)) return null
  return (
    <Button
      variant="secondary"
      onClick={() => addModal(<EnterModeModalHost />, 'enter-reconcile-mode')}
    >
      Enable Reconcile mode
    </Button>
  )
}

const EnterModeModalHost = ({
  modalId,
  modalKey,
  isVisible,
}: TModalHostProps) => {
  const { data, error, isFetching } = useInstallReconcile()
  const { href } = useInstallPage()
  const navigate = useNavigate()
  const setMode = useSetInstallReconcileMode()
  const { addToast } = useToast()
  const { removeModal } = useSurfaces()

  const close = () => {
    if (modalId) removeModal(modalId, modalKey)
  }

  return (
    <EnterReconcileModeModal
      modalId={modalId}
      modalKey={modalKey}
      isVisible={isVisible}
      activeDeployments={data?.active_deployments}
      exemptRunbooks={data?.exempt_runbooks}
      error={error ?? setMode.error}
      isSubmitting={setMode.isPending || !data || !!error || isFetching}
      onConfirm={(mode, cancelActive) => {
        setMode.mutate(
          { mode, cancel_active_deployments: cancelActive },
          {
            onSuccess: (updated) => {
              addToast(
                <Toast
                  heading={
                    mode === 'continuous'
                      ? 'Continuous reconcile on'
                      : 'Manual reconcile on'
                  }
                  theme="success"
                >
                  <Text>
                    {updated.draining
                      ? 'Waiting for active deployments to stop after their current step group.'
                      : mode === 'continuous'
                        ? 'Changes to configuration, inputs, outputs, and state drift now reconcile automatically.'
                        : 'Deployments are paused until you exit reconcile mode.'}
                  </Text>
                </Toast>
              )
              close()
              void navigate(href('/reconcile'))
            },
          }
        )
      }}
    />
  )
}

const ExitModeModalHost = ({
  modalId,
  modalKey,
  isVisible,
}: TModalHostProps) => {
  const { href } = useInstallPage()
  const navigate = useNavigate()
  const setMode = useSetInstallReconcileMode()
  const { addToast } = useToast()
  const { removeModal } = useSurfaces()

  const close = () => {
    if (modalId) removeModal(modalId, modalKey)
  }

  return (
    <ExitReconcileModeModal
      modalId={modalId}
      modalKey={modalKey}
      isVisible={isVisible}
      error={setMode.error}
      isSubmitting={setMode.isPending}
      onConfirm={() => {
        setMode.mutate(
          { mode: 'off' },
          {
            onSuccess: () => {
              addToast(
                <Toast heading="Reconcile mode off" theme="success">
                  <Text>
                    Deployments and app branch rollouts run normally again.
                  </Text>
                </Toast>
              )
              close()
              void navigate(href('/deployments'))
            },
          }
        )
      }}
    />
  )
}

export const InstallReconcileContainer = ({
  live = false,
}: {
  live?: boolean
}) => {
  const { org } = useOrg()
  const { install } = useInstall()
  const { href } = useInstallPage()
  const { addModal, addPanel } = useSurfaces()
  const { addToast } = useToast()
  const openStep = useReconcileStep()
  const originHref = useOriginHref()
  const { data, error, isLoading, refetch } = useInstallReconcile()
  const setMode = useSetInstallReconcileMode()
  const start = useStartInstallReconcile()
  const run = data?.latest_run
  const pinnedRun = run?.active ? run.branch_run : data?.branch_run

  const { data: workflow } = useQuery({
    queryKey: ['workflow', org?.id, run?.workflow_id],
    queryFn: () =>
      getWorkflow({ orgId: org!.id, workflowId: run!.workflow_id! }),
    enabled: !!org?.id && !!run?.active && !!run?.workflow_id,
  })

  return (
    <InstallReconcile
      key={
        live
          ? `live:${run?.workflow_id}`
          : `${run?.workflow_id}:${run?.active}:${data?.app_config_id}:${data?.inputs_id}`
      }
      live={live}
      onCycleChanges={() =>
        run?.id &&
        addPanel(
          <CyclePanel cycleId={run.id} summary={run} fromLive />,
          `cycle-${run.id}`
        )
      }
      renderWorkflow={(workflowId, active) => (
        <WorkflowProvider
          key={`${workflowId}:${active}`}
          workflowId={workflowId}
          shouldPoll={active}
          loadingElement={<Loading />}
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Link href={href(`/workflows/${workflowId}`)}>View workflow</Link>
            {active && run?.status === 'failed-pending-retry' && (
              <Text variant="subtext" theme="neutral">
                Retry uses the pinned changes. Restart uses the latest changes.
              </Text>
            )}
          </div>
          <DeploymentLiveView readOnly={!active} />
        </WorkflowProvider>
      )}
      liveHref={href('/reconcile/live')}
      historyHref={href('/reconcile/history')}
      desiredHref={originHref({ run: data?.branch_run })}
      onHistory={(resource) =>
        addPanel(
          <ResourceAttempts
            orgId={org.id}
            installId={install.id}
            resource={resource}
            sourceHref={(cycle) => originHref({ run: cycle.branch_run })}
            openAttempt={(workflow, step) =>
              void openStep(workflow, step, true)
            }
          />
        )
      }
      data={data}
      error={error}
      loading={isLoading}
      isUpdatingMode={setMode.isPending}
      isStarting={start.isPending}
      startError={start.error}
      onResetStartError={() => start.reset()}
      onRetry={() => void refetch()}
      branchRunHref={pinnedRun ? originHref({ run: pinnedRun }) : undefined}
      deploymentHref={
        run?.workflow_id ? href(`/workflows/${run.workflow_id}`) : undefined
      }
      cancelAction={
        workflow ? (
          <CancelWorkflowButton workflow={workflow}>
            Cancel reconcile
          </CancelWorkflowButton>
        ) : null
      }
      onSwitchMode={(nextMode) => {
        setMode.mutate(
          { mode: nextMode },
          {
            onSuccess: () => {
              addToast(
                <Toast
                  heading={
                    nextMode === 'continuous'
                      ? 'Switched to continuous mode'
                      : 'Switched to manual mode'
                  }
                  theme="success"
                >
                  <Text>
                    {nextMode === 'continuous'
                      ? 'Changes to configuration, inputs, upstream outputs, and cloud state now reconcile automatically.'
                      : 'New drift waits for you to start a reconcile.'}
                  </Text>
                </Toast>
              )
            },
            onError: (err) => {
              addToast(
                <Toast heading="Mode switch failed" theme="error">
                  <Text>{err.description || err.error}</Text>
                </Toast>
              )
            },
          }
        )
      }}
      onExitMode={() => {
        addModal(<ExitModeModalHost />, 'exit-reconcile-mode')
      }}
      onForceCancelDrain={() => {
        if (!data?.mode || data.mode === 'off') return
        setMode.mutate(
          {
            mode: data.mode,
            cancel_active_deployments: true,
            force_cancel: true,
          },
          {
            onSuccess: () => {
              addToast(
                <Toast heading="Canceling deployments" theme="info">
                  <Text>Active deployments were signaled to cancel now.</Text>
                </Toast>
              )
            },
            onError: (err) => {
              addToast(
                <Toast heading="Force cancel failed" theme="error">
                  <Text>{err.description || err.error}</Text>
                </Toast>
              )
            },
          }
        )
      }}
      onReconcile={(stage, { approveAll }, onSuccess) => {
        if (!data) return
        const restart = !!data.latest_run?.active
        start.mutate(
          { stage, approveAll, restart, target: data },
          {
            onSuccess: () => {
              addToast(
                restart ? (
                  <Toast heading="Restart requested" theme="info">
                    <Text>
                      The running reconcile stops after its current step group,
                      then a new run starts from stage {stage}.
                    </Text>
                  </Toast>
                ) : (
                  <Toast heading="Reconcile started" theme="success">
                    <Text>
                      Drifted resources deploy one at a time, starting with
                      stage {stage}.
                    </Text>
                  </Toast>
                )
              )
              onSuccess()
            },
          }
        )
      }}
      onViewChanges={(resource) =>
        resource.id &&
        addPanel(
          <DriftChangesPanel
            resourceId={resource.id}
            resourceName={resource.name}
          />
        )
      }
      onViewInputs={() =>
        addPanel(
          <ReconcileInputsPanel
            panelKey="reconcile-inputs"
            inputsId={run?.active ? run.inputs_id : data?.inputs_id}
            currentInputsId={data?.inputs_id}
            runActive={!!run?.active}
          />
        )
      }
      onOpenStep={(resource) => {
        if (run?.workflow_id && resource.phase_step_id)
          void openStep(run.workflow_id, resource.phase_step_id, !run.active)
      }}
    />
  )
}
