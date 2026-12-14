import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Text } from '@/components/common/Text'
import { DriftChangesPanel } from '@/components/install-alignment/DriftChangesPanel'
import { useOriginHref } from '@/components/install-alignment/LiveBuild'
import type { IModal } from '@/components/surfaces/Modal'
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
import { useStartInstallReconcile } from '@/hooks/use-start-install-reconcile'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useToast } from '@/hooks/use-toast'
import { getWorkflow, getWorkflowStep } from '@/lib'
import type { TInstallReconcileResource } from '@/types'
import { InstallReconcile } from './InstallReconcile'
import { ReconcileReview } from './ReconcileReview'
import { reconcileScope, reconcileStages } from './reconcile-utils'
import { ReconcileInputsPanel } from '@/components/install-reconcile/ReconcileInputsPanel'

const ReconcileReviewContainer = ({
  modalId,
  stage,
  ...props
}: Omit<IModal, 'onSubmit'> & { stage: number }) => {
  const { data } = useInstallReconcile()
  const start = useStartInstallReconcile()
  const { removeModal } = useSurfaces()
  const { addToast } = useToast()
  const resources = data?.resources ?? []
  const inStage = resources.filter((r) => (r.stage ?? 1) >= stage)
  const scope = reconcileScope(resources, stage)

  return (
    <ReconcileReview
      {...props}
      modalId={modalId}
      stage={stage}
      firstStage={stage <= (reconcileStages(resources)[0]?.stage ?? 1)}
      resources={scope}
      skipped={inStage.length - scope.length}
      isPending={start.isPending}
      error={start.error}
      onSubmit={({ approveAll }) =>
        data &&
        start.mutate(
          { stage, approveAll, target: data },
          {
            onSuccess: () => {
              addToast(
                <Toast heading="Reconcile started" theme="success">
                  <Text>
                    Drifted resources deploy one at a time, starting with stage{' '}
                    {stage}.
                  </Text>
                </Toast>
              )
              if (modalId) removeModal(modalId)
            },
          }
        )
      }
    />
  )
}

export const InstallReconcileContainer = () => {
  const { org } = useOrg()
  const { install } = useInstall()
  const { href } = useInstallPage()
  const { addModal, addPanel } = useSurfaces()
  const queryClient = useQueryClient()
  const originHref = useOriginHref()
  const { data, error, isLoading, refetch } = useInstallReconcile()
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
      onReconcile={(stage) =>
        addModal(<ReconcileReviewContainer stage={stage} />)
      }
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
