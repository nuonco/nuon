import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { Text } from '@/components/common/Text'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type { TAPIError } from '@/types'

export interface IExitReconcileModeModal
  extends Omit<IModal, 'heading' | 'children'> {
  error?: TAPIError | null
  isSubmitting?: boolean
  onConfirm: () => void
}

export const ExitReconcileModeModal = ({
  error,
  isSubmitting = false,
  onConfirm,
  ...props
}: IExitReconcileModeModal) => (
  <Modal
    {...props}
    heading="Exit reconcile mode?"
    primaryActionTrigger={{
      children: 'Exit reconcile mode',
      variant: 'primary',
      disabled: isSubmitting,
      onClick: onConfirm,
    }}
  >
    <div className="flex flex-col gap-3">
      <FormErrorBanner error={error} fallback="Exit reconcile mode failed" />
      <Text>
        Deployments, app branch rollouts, and runbooks with deploy steps run
        normally again.
      </Text>
    </div>
  </Modal>
)
