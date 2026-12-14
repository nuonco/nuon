import { useForm, useStore } from '@tanstack/react-form'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { FormInput } from '@/components/common/form/FormInput'
import { FormSelect } from '@/components/common/form/FormSelect'
import { Select } from '@/components/common/form/Select'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type {
  TAPIError,
  TApp,
  TInstall,
  TOrgInvite,
  TRoleDefinitionView,
} from '@/types'
import {
  defaultInviteScopeId,
  defaultInviteScopeKind,
  inviteError,
  inviteRoleOptions,
  inviteScopeOptions,
  type TInviteScopeKind,
} from '@/utils/invite-bindings'
import { inviteUserSchema, type InviteUserValues } from './schema'

export const InviteUserModal = ({
  orgId,
  isPending,
  isResendPending,
  error,
  invites,
  roles,
  rolesLoading,
  rolesError,
  onRetryRoles,
  apps,
  installs,
  resourcesLoading,
  resourcesError,
  onRetryResources,
  onScopeKindChange,
  onSubmit,
  onResend,
  ...props
}: {
  orgId: string
  isPending: boolean
  isResendPending?: boolean
  error: TAPIError | null
  invites?: TOrgInvite[]
  roles: TRoleDefinitionView[]
  rolesLoading?: boolean
  rolesError?: TAPIError | null
  onRetryRoles?: () => void
  apps?: TApp[]
  installs?: TInstall[]
  resourcesLoading?: boolean
  resourcesError?: TAPIError | null
  onRetryResources?: () => void
  onScopeKindChange?: (kind: TInviteScopeKind) => void
  onSubmit: (values: InviteUserValues) => void
  onResend?: (inviteId: string) => void
} & Omit<IModal, 'onSubmit'>) => {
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
  const roleId = useStore(form.store, (s) => s.values.roleId)
  const scopeKind = useStore(form.store, (s) => s.values.scopeKind)

  const selectedRole = roles.find((role) => role.id === roleId)
  const scopeOptions = inviteScopeOptions(selectedRole)
  const loadError = rolesError || (scopeKind !== 'org' && resourcesError)
  const loading = rolesLoading || (scopeKind !== 'org' && resourcesLoading)

  const setScopeKind = (kind: TInviteScopeKind) => {
    form.setFieldValue('scopeKind', kind)
    form.setFieldValue('scopeId', defaultInviteScopeId(kind, orgId))
    onScopeKindChange?.(kind)
  }

  const normalizedEmail = email.trim().toLowerCase()
  const matchedInvite = normalizedEmail
    ? invites?.find(
        (i) =>
          i?.status !== 'accepted' &&
          i?.email?.trim().toLowerCase() === normalizedEmail
      )
    : undefined

  const resourceOptions =
    scopeKind === 'app'
      ? [
          { value: '*', label: 'All apps · current and future' },
          ...(apps ?? []).map((app) => ({
            value: app.id ?? '',
            label: app.name ?? app.id ?? '',
          })),
        ]
      : [
          { value: '*', label: 'All installs · current and future' },
          ...(installs ?? []).map((install) => ({
            value: install.id ?? '',
            label: `${install.app?.name || install.app_id} / ${install.name || install.id}`,
            content: (
              <Text family="mono">
                {install.app?.name || install.app_id} /{' '}
                {install.name || install.id}
              </Text>
            ),
            detail: (
              <Text family="mono" variant="subtext">
                {install.id}
              </Text>
            ),
            searchText: `${install.id} ${install.app_id}`,
          })),
        ]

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
        disabled: !canSubmit || isPending || loading || !!loadError,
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
      {...props}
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
          <>
            {loadError ? (
              <Banner theme="error">
                <div className="flex flex-col items-start gap-2">
                  <Text>
                    {rolesError
                      ? 'Unable to load roles'
                      : `Unable to load ${scopeKind}s`}
                  </Text>
                  <Text variant="subtext">
                    {loadError.description ||
                      'Try again before sending this invite.'}
                  </Text>
                  <Button
                    type="button"
                    disabled={rolesError ? rolesLoading : resourcesLoading}
                    onClick={rolesError ? onRetryRoles : onRetryResources}
                  >
                    {(rolesError ? rolesLoading : resourcesLoading)
                      ? 'Retrying...'
                      : 'Retry'}
                  </Button>
                </div>
              </Banner>
            ) : null}
            <form.Field
              name="roleId"
              listeners={{
                onChange: ({ value }) =>
                  setScopeKind(
                    defaultInviteScopeKind(
                      roles.find((role) => role.id === value)
                    )
                  ),
              }}
            >
              {(field) => (
                <FormSelect
                  field={field}
                  options={inviteRoleOptions(roles)}
                  disabled={isPending || rolesLoading || !!rolesError}
                  placeholder={
                    rolesLoading ? 'Loading roles...' : 'Select a role'
                  }
                  labelProps={{ labelText: 'Role' }}
                  helperText={selectedRole?.description}
                />
              )}
            </form.Field>

            {selectedRole && scopeOptions.length > 1 ? (
              <Select
                value={scopeKind}
                options={scopeOptions}
                disabled={isPending}
                onChange={(value) => setScopeKind(value as TInviteScopeKind)}
                labelProps={{ labelText: 'Applies to' }}
              />
            ) : null}

            {selectedRole && scopeKind !== 'org' ? (
              <form.Field name="scopeId">
                {(field) => (
                  <FormSelect
                    field={field}
                    options={resourceOptions}
                    disabled={isPending || resourcesLoading || !!resourcesError}
                    searchable
                    placeholder={
                      resourcesLoading
                        ? `Loading ${scopeKind}s...`
                        : `Select an ${scopeKind}`
                    }
                    labelProps={{
                      labelText: scopeKind === 'app' ? 'App' : 'Install',
                    }}
                  />
                )}
              </form.Field>
            ) : null}
          </>
        )}
      </form>
    </Modal>
  )
}
