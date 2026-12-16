import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Button, type IButtonAsButton } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { Toast } from '@/components/surfaces/Toast'
import type { IModal } from '@/components/surfaces/Modal'
import { useOrg } from '@/hooks/use-org'
import { useRemovePanelByKey } from '@/hooks/use-remove-panel-by-key'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useToast } from '@/hooks/use-toast'
import { skipWorkflowStep } from '@/lib'
import type { TAPIError, TWorkflowStep } from '@/types'
import { getWorkflowStepTitle } from '@/utils/workflow-utils'
import { SkipStepModal } from './SkipStep'

interface ISkipStep {
  step: TWorkflowStep
}

export const SkipStepModalContainer = ({
  step,
  ...props
}: ISkipStep & Omit<IModal, 'onSubmit'>) => {
  const { org } = useOrg()
  const { removeModal } = useSurfaces()
  const { addToast } = useToast()
  const removePanelByKey = useRemovePanelByKey()
  const queryClient = useQueryClient()

  const {
    mutate: execute,
    isPending,
    error,
  } = useMutation<unknown, TAPIError>({
    mutationFn: () =>
      skipWorkflowStep({
        orgId: org.id,
        workflowId: step.install_workflow_id,
        stepId: step.id,
      }),
    onSuccess: () => {
      addToast(
        <Toast heading="Step skipped" theme="success">
          <Text>
            {getWorkflowStepTitle(step)} was skipped. The workflow will continue
            with the remaining steps.
          </Text>
        </Toast>
      )
      queryClient.invalidateQueries({ queryKey: ['workflow-approvals'] })
      queryClient.invalidateQueries({ queryKey: ['active-workflows'] })
      queryClient.invalidateQueries({ queryKey: ['workflow-steps'] })
      queryClient.invalidateQueries({
        queryKey: ['workflow', org.id, step.install_workflow_id],
      })
      removePanelByKey(step.id)
      removeModal(props.modalId)
    },
    onError: (err) => {
      addToast(
        <Toast heading="Skip failed" theme="error">
          <Text>{err?.error || 'Unable to skip this step.'}</Text>
        </Toast>
      )
    },
  })

  return (
    <SkipStepModal
      reconcileStep={
        step.metadata?.reconcile_resource_id ? step.name : undefined
      }
      isPending={isPending}
      error={error}
      onSubmit={() => execute()}
      {...props}
    />
  )
}

export const SkipStepButton = ({
  step,
  children = 'Skip step',
  ...props
}: ISkipStep & IButtonAsButton) => {
  const { addModal } = useSurfaces()
  const modal = <SkipStepModalContainer step={step} />

  return (
    <Button onClick={() => addModal(modal)} {...props}>
      {children}
    </Button>
  )
}
