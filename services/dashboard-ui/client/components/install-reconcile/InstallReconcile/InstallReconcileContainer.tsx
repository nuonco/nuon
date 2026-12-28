import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Text } from '@/components/common/Text'
import { DriftChangesPanel } from '@/components/install-alignment/DriftChangesPanel'
import { useOriginHref } from '@/components/install-alignment/LiveBuild'
import { ReconcileInputsPanel } from '@/components/install-reconcile/ReconcileInputsPanel'
import { Toast } from '@/components/surfaces/Toast'
import { CancelWorkflowButton } from '@/components/workflows/CancelWorkflow'
import { useInstall } from '@/hooks/use-install'
import { useInstallPage } from '@/hooks/use-install-path'
import {
  useInstallReconcile,
  invalidateReconcile,
  INSTALL_RECONCILE_QUERY_KEY,
} from '@/hooks/use-install-reconcile'
import { useOrg } from '@/hooks/use-org'
import { useSetInstallReconcileMode } from '@/hooks/use-set-install-reconcile-mode'
import { useStartInstallReconcile } from '@/hooks/use-start-install-reconcile'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useToast } from '@/hooks/use-toast'
import { getWorkflow, setInstallReconcileFreeze } from '@/lib'
import { useReconcileStep } from './use-reconcile-step'
import { InstallReconcile } from './InstallReconcile'
import { ResourceAttemptsContainer } from './ResourceAttemptsContainer'
import { StackChangesPanelContainer } from './StackChangesPanelContainer'
import { ExitModeModalHost } from './DeploymentModeAction'
import { ReconcileLiveContainer } from './ReconcileLiveContainer'
import { ReconcileFreezes } from './ReconcileFreezes'
import type { TSetFreezeBody } from '@/types'

export const InstallReconcileContainer = ({
  live = false,
  freezes = false,
}: {
  live?: boolean
  freezes?: boolean
}) => {
  const { org } = useOrg()
  const { install } = useInstall()
  const { href } = useInstallPage()
  const { addModal, addPanel } = useSurfaces()
  const { addToast } = useToast()
  const openStep = useReconcileStep()
  const originHref = useOriginHref()
  const { data, error, isLoading, refetch } = useInstallReconcile({
    watchStack: !live && !freezes,
  })
  const setMode = useSetInstallReconcileMode()
  const client = useQueryClient()
  const start = useStartInstallReconcile()
  const run = data?.latest_run
  const pinnedRun = run?.active ? run.branch_run : data?.branch_run

  const { data: workflow } = useQuery({
    queryKey: ['workflow', org?.id, run?.workflow_id],
    queryFn: () =>
      getWorkflow({ orgId: org!.id, workflowId: run!.workflow_id! }),
    enabled: !freezes && !!org?.id && !!run?.active && !!run?.workflow_id,
  })

  const onFreeze = async (body: TSetFreezeBody) => {
    try {
      const updated = await setInstallReconcileFreeze(org.id, install.id, body)
      client.setQueryData(
        [INSTALL_RECONCILE_QUERY_KEY, org.id, install.id],
        updated
      )
      addToast(
        <Toast
          heading={body.scope === 'release' ? 'Freeze removed' : 'Freeze saved'}
          theme="success"
        >
          <Text>
            New cycles use the updated scope. Active work is unchanged.
          </Text>
        </Toast>
      )
    } finally {
      invalidateReconcile(client, org.id, install.id)
    }
  }
  if (freezes)
    return <ReconcileFreezes data={data} error={error} onFreeze={onFreeze} />
  const Page = live ? ReconcileLiveContainer : InstallReconcile
  return (
    <Page
      key={
        live
          ? `live:${run?.workflow_id}`
          : `${run?.workflow_id}:${run?.active}:${data?.app_config_id}:${data?.inputs_id}`
      }
      liveHref={href('/reconcile/live')}
      stackHref={href('/stacks')}
      onFreeze={onFreeze}
      onHistory={(resource) =>
        addPanel(
          <ResourceAttemptsContainer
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
        workflow && run?.id ? (
          <CancelWorkflowButton
            workflow={workflow}
            cycle={{ installId: install.id, id: run.id }}
          >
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
          resource.kind === 'stack' ? (
            <StackChangesPanelContainer
              stack={resource}
              desiredRun={data?.branch_run}
            />
          ) : (
            <DriftChangesPanel
              resourceId={resource.id}
              resourceName={resource.name}
            />
          )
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
