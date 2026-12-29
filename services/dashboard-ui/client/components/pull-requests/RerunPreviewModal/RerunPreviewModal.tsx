import { Text } from '@/components/common/Text'
import { Modal, type IModal } from '@/components/surfaces/Modal'

export interface IRerunPreviewModal extends IModal {
  prNumber: number
  isPending?: boolean
  onConfirm: () => void
}

export const RerunPreviewModal = ({
  prNumber,
  isPending = false,
  onConfirm,
  ...props
}: IRerunPreviewModal) => (
  <Modal
    heading="Re-run preview?"
    size="sm"
    primaryActionTrigger={{
      children: isPending ? 'Starting...' : 'Re-run preview',
      disabled: isPending,
      onClick: onConfirm,
      variant: 'primary',
    }}
    {...props}
  >
    <Text variant="body" theme="neutral">
      This starts another preview run for #{prNumber} with the current preview
      config.
    </Text>
  </Modal>
)
