import { useForm, useStore } from '@tanstack/react-form'
import { z } from 'zod'
import { Banner } from '@/components/common/Banner'
import { ClickToCopyButton } from '@/components/common/ClickToCopy'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { FormCheckbox } from '@/components/common/form/FormCheckbox'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { FormInput } from '@/components/common/form/FormInput'
import { FormSelect } from '@/components/common/form/FormSelect'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type { TAPIError } from '@/types'

export const DURATION_OPTIONS = [
  { value: '24h', label: '1 day' },
  { value: '168h', label: '1 week' },
  { value: '720h', label: '30 days' },
  { value: '2160h', label: '90 days' },
  { value: '8760h', label: '1 year' },
]

const tokenSchema = z.object({
  name: z.string(),
  duration: z.string().min(1, 'Select an expiry'),
  invalidate: z.boolean(),
})

export type TIssueTokenValues = z.infer<typeof tokenSchema>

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
  onSubmit: (params: TIssueTokenValues) => void
  onDone: () => void
} & Omit<IModal, 'onSubmit'>) => {
  const form = useForm({
    defaultValues: {
      name: defaultName,
      duration: defaultDuration,
      invalidate: false,
    },
    validators: { onMount: tokenSchema, onChange: tokenSchema },
    onSubmit: ({ value }) => onSubmit({ ...value, name: value.name.trim() }),
  })
  const canSubmit = useStore(form.store, (state) => state.canSubmit)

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
        disabled: isPending || !canSubmit,
        onClick: () => form.handleSubmit(),
        variant: 'primary',
      }}
      {...props}
    >
      <form
        autoComplete="off"
        noValidate
        onSubmit={(e) => e.preventDefault()}
        className="flex flex-col gap-6"
      >
        <FormErrorBanner error={error} fallback="Unable to issue token" />

        <Text>
          Issue a token for <strong>{accountIdentity}</strong>. It acts with
          this account&apos;s current access, and keeps following it when that
          access changes.
        </Text>

        <form.Field name="name">
          {(field) => (
            <FormInput
              field={field}
              disabled={isPending}
              id="service-account-token-name"
              type="text"
              placeholder="e.g. github-actions"
              labelProps={{ labelText: 'Name' }}
              helperText="Optional. Use a name that identifies the system using this token."
            />
          )}
        </form.Field>

        <form.Field name="duration">
          {(field) => (
            <FormSelect
              field={field}
              disabled={isPending}
              options={DURATION_OPTIONS}
              labelProps={{ labelText: 'Expires after' }}
            />
          )}
        </form.Field>

        <form.Field name="invalidate">
          {(field) => (
            <div className="flex flex-col gap-1">
              <FormCheckbox
                field={field}
                disabled={isPending}
                aria-describedby="invalidate-note"
                labelProps={{
                  labelText:
                    'Invalidate existing tokens for this service account',
                }}
              />
              <Text
                id="invalidate-note"
                variant="subtext"
                theme={field.state.value ? 'warn' : 'neutral'}
              >
                {field.state.value
                  ? 'Every other token for this account stops working as soon as this one is issued.'
                  : 'Existing tokens keep working, so you can switch systems over before you delete them.'}
              </Text>
            </div>
          )}
        </form.Field>
      </form>
    </Modal>
  )
}
