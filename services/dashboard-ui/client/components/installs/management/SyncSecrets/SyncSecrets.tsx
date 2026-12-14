import { useState, type ReactNode } from 'react'
import { Banner } from '@/components/common/Banner'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { Modal, type IModal } from '@/components/surfaces/Modal'

interface ISyncSecretsModal extends Omit<IModal, 'onSubmit'> {
  installName: string
  isPending: boolean
  error: any
  onSubmit: (params: { role: string }) => void
  roleSelector: (props: {
    value: string
    onChange: (value: string) => void
  }) => ReactNode
}

export const SyncSecretsModal = ({
  installName,
  isPending,
  error,
  onSubmit,
  roleSelector,
  ...props
}: ISyncSecretsModal) => {
  const [selectedRole, setSelectedRole] = useState('')

  return (
    <Modal
      heading={
        <Text
          flex
          className="gap-4"
          variant="h3"
          weight="strong"
        >
          <Icon variant="KeyIcon" size="24" />
          Sync secrets
        </Text>
      }
      primaryActionTrigger={{
        children: isPending ? (
          <span className="flex items-center gap-2">
            <Icon variant="Loading" /> Syncing secrets
          </span>
        ) : (
          'Sync secrets'
        ),
        onClick: () => onSubmit({ role: selectedRole }),
        disabled: isPending,
        variant: 'primary',
      }}
      {...props}
    >
      <div className="flex flex-col gap-3">
        {error ? (
          <Banner theme="error">
            {error?.error ||
              'Something went wrong. Try refreshing the page.'}
          </Banner>
        ) : null}
        <Text variant="base">
          This will synchronize all secrets from your app configuration to the
          {installName} install environment.
        </Text>
        {roleSelector({
          value: selectedRole,
          onChange: setSelectedRole,
        })}
      </div>
    </Modal>
  )
}
