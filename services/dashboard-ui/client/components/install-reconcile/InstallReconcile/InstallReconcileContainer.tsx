import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Text } from '@/components/common/Text'
import { DriftChangesPanel } from '@/components/install-alignment/DriftChangesPanel'
import { useOriginHref } from '@/components/install-alignment/LiveBuild'
import { ReconcileInputsPanel } from '@/components/install-reconcile/ReconcileInputsPanel'
import { Toast } from '@/components/surfaces/Toast'
import { CancelWorkflowButton } from '@/components/workflows/CancelWorkflow'
import {
  StepDetailPanel,
  getStepPanelDetails,
  getStepPanelSize,
} from '@/components/workflows/step-details/StepDetailPanel'
import { useInstall } from '@/hooks/use-install'
import { useInstallPage } from '@/hooks/use-install-path'
import { useInstallReconcile } from '@/hooks/use-install-reconcile'
import { useOrg } from '@/hooks/use-org'
import { useSetInstallReconcileMode } from '@/hooks/use-set-install-reconcile-mode'
import { useStartInstallReconcile } from '@/hooks/use-start-install-reconcile'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useToast } from '@/hooks/use-toast'
import { getWorkflow, getWorkflowStep } from '@/lib'
import type { TInstallReconcileResource } from '@/types'
import { EnterReconcileModeModal } from './EnterReconcileModeModal'
import { ExitReconcileModeModal } from './ExitReconcileModeModal'
import { InstallReconcile } from './InstallReconcile'

type TModalHostProps = {
  modalId?: string
  modalKey?: string
  isVisible?: boolean
}

const EnterModeModalHost = ({
  modalId,
  modalKey,
  isVisible,
}: TModalHostProps) => {
  const { data } = useInstallReconcile()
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
      error={setMode.error}
      isSubmitting={setMode.isPending}
      onConfirm={(mode, cancelActive) => {
        setMode.mutate(
          { mode, cancel_active_deployments: cancelActive },
          {
            onSuccess: (updated) => {
              addToast(
                <Toast
                  heading={
                    mode === 'continuous'
                      ? 'Continuous reconcile enabled'
                      : 'Manual reconcile enabled'
                  }
                  theme="success"
                >
                  <Text>
                    {updated.draining
                      ? 'Waiting for active deployments to stop after their current step group.'
                      : mode === 'continuous'
                        ? 'Changes to configuration, inputs, outputs, and state drift now reconcile automatically.'
                        : 'Competing deployments are paused until you exit Reconcile mode.'}
                  </Text>
                </Toast>
              )
              close()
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
                <Toast heading="Exited Reconcile mode" theme="info">
                  <Text>
                    Deployments and app branch rollouts will run normally again.
                  </Text>
                </Toast>
              )
              close()
            },
          }
        )
      }}
    />
  )
}

export const InstallReconcileContainer = () => {
  const { org } = useOrg()
  const { install } = useInstall()
  const { href } = useInstallPage()
  const { addModal, addPanel } = useSurfaces()
  const { addToast } = useToast()
  const queryClient = useQueryClient()
  const originHref = useOriginHref()
  const { data, error, isLoading, refetch } = useInstallReconcile()
  const start = useStartInstallReconcile()
  const setMode = useSetInstallReconcileMode()
  const run = data?.latest_run
  const pinnedRun = run?.active ? run.branch_run : data?.branch_run

  const { data: workflow } = useQuery({
    queryKey: ['workflow', org?.id, run?.workflow_id],
    queryFn: () =>
      getWorkflow({ orgId: org!.id, workflowId: run!.workflow_id! }),
    enabled: !!org?.id && !!run?.active && !!run?.workflow_id,
  })

  const openStep = async (resource: TInstallReconcileResource) => {
    if (!org?.id || !run?.workflow_id || !resource.phase_step_id) return
    const step = await queryClient.fetchQuery({
      queryKey: [
        'workflow-step',
        org.id,
        run.workflow_id,
        resource.phase_step_id,
      ],
      queryFn: () =>
        getWorkflowStep({
          orgId: org.id,
          workflowId: run.workflow_id!,
          workflowStepId: resource.phase_step_id!,
        }),
    })
    addPanel(
      <StepDetailPanel
        panelKey={step.id}
        initStep={step}
        installId={install?.id}
        size={getStepPanelSize(step)}
        shouldPoll
      >
        {getStepPanelDetails(step)}
      </StepDetailPanel>,
      step.id
    )
  }

  return (
    <InstallReconcile
      data={data}
      error={error}
      loading={isLoading}
      isStarting={start.isPending}
      isUpdatingMode={setMode.isPending}
      startError={start.error}
      onResetStartError={() => start.reset()}
      onRetry={() => void refetch()}
      branchRunHref={pinnedRun ? originHref({ run: pinnedRun }) : undefined}
      deploymentHref={
        run?.workflow_id ? href(`/workflows/${run.workflow_id}`) : undefined
      }
      cancelAction={
        workflow ? (
          <CancelWorkflowButton workflow={workflow} size="sm">
            Cancel reconcile
          </CancelWorkflowButton>
        ) : null
      }
      onEnterMode={() => {
        addModal(<EnterModeModalHost />, 'enter-reconcile-mode')
      }}
      onSwitchMode={(nextMode) => {
        setMode.mutate(
          { mode: nextMode },
          {
            onSuccess: () => {
              addToast(
                <Toast
                  heading={
                    nextMode === 'continuous'
                      ? 'Switched to Continuous reconcile'
                      : 'Switched to Manual reconcile'
                  }
                  theme="success"
                >
                  <Text>
                    {nextMode === 'continuous'
                      ? 'Drift from branch runs, inputs, outputs, and scans now reconciles automatically.'
                      : 'New drift waits for your review before reconciling.'}
                  </Text>
                </Toast>
              )
            },
            onError: (err) => {
              addToast(
                <Toast heading="Unable to switch reconcile mode" theme="error">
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
                <Toast heading="Force cancel requested" theme="info">
                  <Text>
                    Active deployments were signalled to cancel immediately.
                  </Text>
                </Toast>
              )
            },
            onError: (err) => {
              addToast(
                <Toast heading="Unable to force cancel runs" theme="error">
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
      onOpenStep={(resource) => void openStep(resource)}
    />
  )
}
