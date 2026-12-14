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
    heading="Exit Reconcile mode?"
    primaryActionTrigger={{
      children: 'Exit Reconcile mode',
      variant: 'primary',
      disabled: isSubmitting,
      onClick: onConfirm,
    }}
  >
    <div className="flex flex-col gap-3">
      <FormErrorBanner
        error={error}
        fallback="Unable to exit Reconcile mode."
      />
      <Text>
        Deployments, app branch rollouts, and runbooks with deploy steps will
        run normally again. You can enter Reconcile mode again at any time.
      </Text>
    </div>
  </Modal>
)
