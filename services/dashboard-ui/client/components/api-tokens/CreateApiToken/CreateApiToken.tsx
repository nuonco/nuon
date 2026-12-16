import { useForm, useStore } from '@tanstack/react-form'
import { Banner } from '@/components/common/Banner'
import { ClickToCopyButton } from '@/components/common/ClickToCopy'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { FormInput } from '@/components/common/form/FormInput'
import { FormSelect } from '@/components/common/form/FormSelect'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import {
  RoleScopeFields,
  roleScopeBlocked,
  splitRoleScopeSources,
  type IRoleScopeSources,
} from '@/components/team/RoleScopeFields'
import type { TAPIError } from '@/types'
import { createApiTokenSchema, type CreateApiTokenValues } from './schema'

export const DURATION_OPTIONS = [
  { value: '24h', label: '1 day' },
  { value: '168h', label: '1 week' },
  { value: '720h', label: '30 days' },
  { value: '2160h', label: '90 days' },
  { value: '8760h', label: '1 year' },
]

export const CreateApiTokenModal = ({
  orgId,
  isPending,
  error,
  // Set once the service account exists. If its token then fails, the account
  // stays, so the error points to it instead of implying a retry starts over.
  createdAccount,
  createdToken,
  onSubmit,
  onDone,
  onOpenAccount,
  ...props
}: {
  orgId: string
  isPending: boolean
  error: TAPIError | null
  createdAccount?: { id: string; name: string } | null
  createdToken: string | null
  onSubmit: (params: CreateApiTokenValues) => void
  onDone: () => void
  onOpenAccount?: () => void
} & IRoleScopeSources &
  Omit<IModal, 'onSubmit'>) => {
  const [sources, modalProps] = splitRoleScopeSources(props)
  const form = useForm({
    defaultValues: {
      name: '',
      roleId: '',
      scopeKind: 'org',
      scopeId: orgId,
      duration: '720h',
    } as CreateApiTokenValues,
    validators: {
      onMount: createApiTokenSchema,
      onChange: createApiTokenSchema,
    },
    onSubmit: ({ value }) => onSubmit(value),
  })

  const canSubmit = useStore(form.store, (s) => s.canSubmit)
  const values = useStore(form.store, (s) => s.values)

  if (createdToken) {
    return (
      <Modal
        heading={
          <Text flex className="gap-4" variant="h3" weight="strong">
            <Icon variant="KeyIcon" size="24" />
            API token created
          </Text>
        }
        primaryActionTrigger={{
          children: 'Done',
          onClick: () => onDone(),
          variant: 'primary',
        }}
        {...modalProps}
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

  if (createdAccount && error) {
    return (
      <Modal
        heading={
          <Text
            flex
            className="gap-4"
            variant="h3"
            weight="strong"
            theme="error"
          >
            <Icon variant="WarningIcon" size="24" />
            Token creation failed
          </Text>
        }
        primaryActionTrigger={{
          children: 'Open service account',
          onClick: () => onOpenAccount?.(),
          variant: 'primary',
        }}
        secondaryActionTrigger={{
          children: 'Close',
          onClick: () => onDone(),
        }}
        {...modalProps}
      >
        <div className="flex flex-col gap-4">
          <FormErrorBanner error={error} fallback="Unable to create token" />
          <Text variant="body">
            {createdAccount.name} was created as a service account with the role
            you chose. Open it to issue a token.
          </Text>
        </div>
      </Modal>
    )
  }

  return (
    <Modal
      heading={
        <Text flex className="gap-4" variant="h3" weight="strong">
          <Icon variant="KeyIcon" size="24" />
          Create API token
        </Text>
      }
      primaryActionTrigger={{
        children: isPending ? (
          <span className="flex items-center gap-2">
            <Icon variant="Loading" /> Creating token
          </span>
        ) : (
          'Create token'
        ),
        disabled: !canSubmit || isPending || roleScopeBlocked(values, sources),
        onClick: () => form.handleSubmit(),
        variant: 'primary',
      }}
      {...modalProps}
    >
      <form
        autoComplete="off"
        noValidate
        onSubmit={(e) => e.preventDefault()}
        className="flex flex-col gap-6"
      >
        <FormErrorBanner error={error} fallback="Unable to create API token" />

        <form.Field name="name">
          {(field) => (
            <FormInput
              field={field}
              id="token-name"
              placeholder="e.g. ci-deploy"
              type="text"
              disabled={isPending}
              labelProps={{ labelText: 'Name' }}
            />
          )}
        </form.Field>

        <Text>
          Creates a service account with this name and role, then issues its
          first token.
        </Text>

        <form.Field name="roleId">
          {(roleField) => (
            <form.Field name="scopeKind">
              {(scopeKindField) => (
                <form.Field name="scopeId">
                  {(scopeIdField) => (
                    <RoleScopeFields
                      orgId={orgId}
                      roleField={roleField}
                      scopeKindField={scopeKindField}
                      scopeIdField={scopeIdField}
                      disabled={isPending}
                      {...sources}
                    />
                  )}
                </form.Field>
              )}
            </form.Field>
          )}
        </form.Field>

        <form.Field name="duration">
          {(field) => (
            <FormSelect
              field={field}
              options={DURATION_OPTIONS}
              disabled={isPending}
              labelProps={{ labelText: 'Expires after' }}
            />
          )}
        </form.Field>
      </form>
    </Modal>
  )
}
