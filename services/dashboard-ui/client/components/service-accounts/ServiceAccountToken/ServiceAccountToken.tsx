import { useState } from 'react'
import { Banner } from '@/components/common/Banner'
import { ClickToCopyButton } from '@/components/common/ClickToCopy'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { CheckboxInput } from '@/components/common/form/CheckboxInput'
import { Input } from '@/components/common/form/Input'
import { Select } from '@/components/common/form/Select'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type { TAPIError } from '@/types'

export const DURATION_OPTIONS = [
  { value: '24h', label: '1 day' },
  { value: '168h', label: '1 week' },
  { value: '720h', label: '30 days' },
  { value: '2160h', label: '90 days' },
  { value: '8760h', label: '1 year' },
]

export const CreateServiceAccountTokenModal = ({
  accountIdentity,
  defaultName = '',
  defaultDuration = '8760h',
  isPending,
  error,
  createdToken,
  onSubmit,
  onDone,
  ...props
}: {
  accountIdentity: string
  defaultName?: string
  defaultDuration?: string
  isPending: boolean
  error: TAPIError | null
  createdToken: string | null
  onSubmit: (params: {
    name: string
    duration: string
    invalidate: boolean
  }) => void
  onDone: () => void
} & Omit<IModal, 'onSubmit'>) => {
  const [name, setName] = useState(defaultName)
  const [duration, setDuration] = useState(defaultDuration)
  const [invalidate, setInvalidate] = useState(false)

  if (createdToken) {
    return (
      <Modal
        heading={
          <Text flex className="gap-4" variant="h3" weight="strong">
            <Icon variant="KeyIcon" size="24" />
            Token created
          </Text>
        }
        primaryActionTrigger={{
          children: 'Done',
          onClick: () => onDone(),
          variant: 'primary',
        }}
        {...props}
      >
        <div className="flex flex-col gap-4">
          <Banner theme="warn">
            Save this token somewhere safe. You won't be able to view it again.
          </Banner>
          {/* ph-no-capture keeps the secret out of analytics autocapture and session replay. */}
          <div className="ph-no-capture flex items-center gap-2">
            <Text variant="body" family="mono" className="break-all">
              {createdToken}
            </Text>
            <ClickToCopyButton textToCopy={createdToken} />
          </div>
        </div>
      </Modal>
    )
  }

  return (
    <Modal
      heading={
        <Text flex className="gap-4" variant="h3" weight="strong">
          <Icon variant="KeyIcon" size="24" />
          Issue token
        </Text>
      }
      primaryActionTrigger={{
        children: isPending ? (
          <span className="flex items-center gap-2">
            <Icon variant="Loading" /> Issuing token
          </span>
        ) : (
          'Issue token'
        ),
        disabled: isPending,
        onClick: () => onSubmit({ name: name.trim(), duration, invalidate }),
        variant: 'primary',
      }}
      {...props}
    >
      <div className="flex flex-col gap-6">
        {error ? (
          <Banner theme="error">
            {error?.error || 'Unable to issue token'}
          </Banner>
        ) : null}

        <Text>
          Issue a token for <strong>{accountIdentity}</strong>. It acts with
          this account&apos;s current access, and keeps following it when that
          access changes.
        </Text>

        <Input
          id="service-account-token-name"
          type="text"
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="e.g. github-actions"
          labelProps={{ labelText: 'Name' }}
          helperText="Optional. Tells this token apart from the account's other tokens."
        />

        <Select
          value={duration}
          onChange={(value) => setDuration(value)}
          options={DURATION_OPTIONS}
          labelProps={{ labelText: 'Expires after' }}
        />

        <CheckboxInput
          checked={invalidate}
          onChange={(e) => setInvalidate(e.target.checked)}
          labelProps={{
            labelText: 'Invalidate existing tokens for this service account',
          }}
        />
        <Text variant="subtext" theme="neutral">
          {invalidate
            ? 'Every other token for this account stops working as soon as this one is issued.'
            : 'Existing tokens keep working, so you can switch systems over before you delete them.'}
        </Text>
      </div>
    </Modal>
  )
}
