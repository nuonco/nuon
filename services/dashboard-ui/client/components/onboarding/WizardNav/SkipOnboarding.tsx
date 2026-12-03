import { useNavigate } from 'react-router'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import { useSurfaces } from '@/hooks/use-surfaces'

const SkipOnboardingModal = ({ onConfirm, ...props }: { onConfirm: () => void } & IModal) => {
  const { removeModal } = useSurfaces()
  const close = () => removeModal(props.modalId ?? '', props.modalKey)

  return (
    <Modal
      heading="Skip onboarding?"
      size="sm"
      secondaryActionTrigger={{
        children: 'Skip to dashboard',
        variant: 'ghost',
        onClick: () => {
          close()
          onConfirm()
        },
      }}
      primaryActionTrigger={{ children: 'Continue onboarding', variant: 'primary', onClick: close }}
      {...props}
    >
      <div className="flex flex-col gap-2">
        <Text>The dashboard starts empty. Finish onboarding to explore it with a real app deployed.</Text>
        <Text variant="subtext" theme="neutral">
          You can reopen onboarding from the account menu.
        </Text>
      </div>
    </Modal>
  )
}

export const SkipOnboardingButton = ({
  skipHref,
  onSkip,
}: {
  skipHref?: string | null
  onSkip?: () => void
}) => {
  const { addModal } = useSurfaces()
  const navigate = useNavigate()
  const onConfirm = onSkip ?? (() => (skipHref ? navigate(skipHref) : undefined))

  return (
    <Button variant="ghost" size="sm" onClick={() => addModal(<SkipOnboardingModal onConfirm={onConfirm} />)}>
      <Icon variant="SkipForwardIcon" size={14} /> Skip
    </Button>
  )
}
