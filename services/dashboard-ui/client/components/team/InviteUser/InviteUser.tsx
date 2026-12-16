import { useForm, useStore } from '@tanstack/react-form'
import { Banner } from '@/components/common/Banner'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { FormInput } from '@/components/common/form/FormInput'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type { TAPIError, TOrgInvite } from '@/types'
import { inviteError } from '@/utils/invite-bindings'
import {
  RoleScopeFields,
  roleScopeUnavailable,
  splitRoleScopeSources,
  type IRoleScopeSources,
} from '../RoleScopeFields'
import { inviteUserSchema, type InviteUserValues } from './schema'

export const InviteUserModal = ({
  orgId,
  isPending,
  isResendPending,
  error,
  invites,
  onSubmit,
  onResend,
  ...props
}: {
  orgId: string
  isPending: boolean
  isResendPending?: boolean
  error: TAPIError | null
  invites?: TOrgInvite[]
  onSubmit: (values: InviteUserValues) => void
  onResend?: (inviteId: string) => void
} & IRoleScopeSources &
  Omit<IModal, 'onSubmit'>) => {
  const [sources, modalProps] = splitRoleScopeSources(props)
  const form = useForm({
    defaultValues: {
      email: '',
      roleId: '',
      scopeKind: 'org',
      scopeId: orgId,
    } as InviteUserValues,
    validators: { onMount: inviteUserSchema, onChange: inviteUserSchema },
    onSubmit: ({ value }) => onSubmit(value),
  })

  const canSubmit = useStore(form.store, (s) => s.canSubmit)
  const email = useStore(form.store, (s) => s.values.email)
  const scopeKind = useStore(form.store, (s) => s.values.scopeKind)

  const normalizedEmail = email.trim().toLowerCase()
  const matchedInvite = normalizedEmail
    ? invites?.find(
        (i) =>
          i?.status !== 'accepted' &&
          i?.email?.trim().toLowerCase() === normalizedEmail
      )
    : undefined

  const primaryActionTrigger = matchedInvite
    ? {
        children: isResendPending ? (
          <span className="flex items-center gap-2">
            <Icon variant="Loading" /> Resending invite
          </span>
        ) : (
          <span className="flex items-center gap-2">
            <Icon variant="EnvelopeIcon" />
            Resend invite
          </span>
        ),
        disabled: isResendPending,
        onClick: () => matchedInvite.id && onResend?.(matchedInvite.id),
        variant: 'primary' as const,
      }
    : {
        children: isPending ? (
          <span className="flex items-center gap-2">
            <Icon variant="Loading" /> Inviting user
          </span>
        ) : (
          <span className="flex items-center gap-2">
            <Icon variant="UserPlusIcon" />
            Invite user
          </span>
        ),
        disabled:
          !canSubmit || isPending || roleScopeUnavailable(scopeKind, sources),
        onClick: () => form.handleSubmit(),
        variant: 'primary' as const,
      }

  return (
    <Modal
      heading={
        <Text flex className="gap-4" variant="h3" weight="strong">
          <Icon variant="UserPlusIcon" size="24" />
          Invite team member
        </Text>
      }
      primaryActionTrigger={primaryActionTrigger}
      {...modalProps}
    >
      <form
        autoComplete="off"
        noValidate
        onSubmit={(e) => e.preventDefault()}
        className="flex flex-col gap-6"
      >
        <FormErrorBanner error={inviteError(error)} fallback="Invite failed" />
        {matchedInvite ? (
          <Banner theme="info">
            {email} already has a pending invite. Resend it to send another
            email, or revoke it and invite again to change their access.
          </Banner>
        ) : null}

        <form.Field name="email">
          {(field) => (
            <FormInput
              field={field}
              id="invite-email"
              placeholder="user@example.com"
              type="email"
              disabled={isPending}
              labelProps={{ labelText: 'Email address' }}
            />
          )}
        </form.Field>

        {matchedInvite ? null : (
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
        )}
      </form>
    </Modal>
  )
}
