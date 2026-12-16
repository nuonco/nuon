import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Button, type IButtonAsButton } from '@/components/common/Button'
import { Text } from '@/components/common/Text'
import { Toast } from '@/components/surfaces/Toast'
import type { IModal } from '@/components/surfaces/Modal'
import { useOrg } from '@/hooks/use-org'
import { useRemovePanelByKey } from '@/hooks/use-remove-panel-by-key'
import { useSurfaces } from '@/hooks/use-surfaces'
import { useToast } from '@/hooks/use-toast'
import { retryWorkflowStep } from '@/lib'
import type { TAPIError, TWorkflowStep } from '@/types'
import { getWorkflowStepTitle } from '@/utils/workflow-utils'
import { RetryStepModal } from './RetryStep'

interface IRetryStep {
  step: TWorkflowStep
}

export const RetryStepModalContainer = ({
  step,
  ...props
}: IRetryStep & Omit<IModal, 'onSubmit'>) => {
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
      retryWorkflowStep({
        orgId: org.id,
        workflowId: step.install_workflow_id,
        stepId: step.id,
      }),
    onSuccess: () => {
      addToast(
        <Toast heading="Step retry initiated" theme="success">
          <Text>{getWorkflowStepTitle(step)} is being retried.</Text>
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
        <Toast heading="Step retry failed" theme="error">
          <Text>{err?.error || 'Unable to retry this step.'}</Text>
        </Toast>
      )
    },
  })

  return (
    <RetryStepModal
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

export const RetryStepButton = ({
  step,
  ...props
}: IRetryStep & IButtonAsButton) => {
  const { addModal } = useSurfaces()
  const modal = <RetryStepModalContainer step={step} />

  return (
    <Button onClick={() => addModal(modal)} {...props}>
      Retry step
    </Button>
  )
}
