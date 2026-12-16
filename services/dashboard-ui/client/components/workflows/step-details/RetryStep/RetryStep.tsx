import { Banner } from '@/components/common/Banner'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type { TAPIError } from '@/types'

interface IRetryStepModal extends Omit<IModal, 'onSubmit'> {
  reconcileStep?: string
  isPending: boolean
  error?: TAPIError | null
  onSubmit: () => void
}

export const RetryStepModal = ({
  reconcileStep,
  isPending,
  error,
  onSubmit,
  ...props
}: IRetryStepModal) => {
  return (
    <Modal
      heading={
        <Text flex className="gap-4" variant="h3" weight="stronger">
          Retry step
        </Text>
      }
      primaryActionTrigger={{
        children: isPending ? (
          <span className="flex items-center gap-2">
            <Icon variant="Loading" /> Retrying step
          </span>
        ) : (
          'Retry step'
        ),
        onClick: onSubmit,
        disabled: isPending,
        variant: 'primary',
      }}
      {...props}
    >
      <div className="flex flex-col gap-1">
        {error ? (
          <Banner theme="error">
            {error?.error || 'Something went wrong. Try refreshing the page.'}
          </Banner>
        ) : null}
        <Text variant="base">
          {reconcileStep
            ? `Retrying reruns “${reconcileStep}” with the configuration and inputs this reconcile started with. To use newer changes, restart the reconcile instead.`
            : 'Retrying will rerun this workflow step. If it succeeds, the workflow will continue from this point.'}
        </Text>
        {reconcileStep ? (
          <Banner theme="warn">
            <Text variant="subtext">
              <strong>Warning:</strong> A group retry can repeat lifecycle
              actions. If an apply partly succeeded, check live state first.
            </Text>
          </Banner>
        ) : null}
      </div>
    </Modal>
  )
}
