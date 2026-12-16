import { useForm, useStore } from '@tanstack/react-form'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { FormInput } from '@/components/common/form/FormInput'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import {
  RoleScopeFields,
  roleScopeUnavailable,
  splitRoleScopeSources,
  type IRoleScopeSources,
} from '@/components/team/RoleScopeFields'
import type { TAPIError } from '@/types'
import {
  createServiceAccountSchema,
  type CreateServiceAccountValues,
} from './schema'

export const CreateServiceAccountModal = ({
  orgId,
  isPending,
  error,
  onSubmit,
  ...props
}: {
  orgId: string
  isPending: boolean
  error: TAPIError | null
  onSubmit: (params: CreateServiceAccountValues) => void
} & IRoleScopeSources &
  Omit<IModal, 'onSubmit'>) => {
  const [sources, modalProps] = splitRoleScopeSources(props)
  const form = useForm({
    defaultValues: {
      name: '',
      roleId: '',
      scopeKind: 'org',
      scopeId: orgId,
    } as CreateServiceAccountValues,
    validators: {
      onMount: createServiceAccountSchema,
      onChange: createServiceAccountSchema,
    },
    onSubmit: ({ value }) => onSubmit(value),
  })

  const canSubmit = useStore(form.store, (s) => s.canSubmit)
  const scopeKind = useStore(form.store, (s) => s.values.scopeKind)

  return (
    <Modal
      heading={
        <Text flex className="gap-4" variant="h3" weight="strong">
          <Icon variant="RobotIcon" size="24" />
          Create service account
        </Text>
      }
      primaryActionTrigger={{
        children: isPending ? (
          <span className="flex items-center gap-2">
            <Icon variant="Loading" /> Creating service account
          </span>
        ) : (
          'Create service account'
        ),
        disabled:
          !canSubmit || isPending || roleScopeUnavailable(scopeKind, sources),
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
        <FormErrorBanner
          error={error}
          fallback="Unable to create service account"
        />

        <Text>
          Service accounts are non-human identities for automating access to the
          Nuon API. You can issue tokens for it after it is created.
        </Text>

        <form.Field name="name">
          {(field) => (
            <FormInput
              field={field}
              id="service-account-name"
              placeholder="e.g. ci-deploy"
              type="text"
              disabled={isPending}
              labelProps={{ labelText: 'Name' }}
            />
          )}
        </form.Field>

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
      </form>
    </Modal>
  )
}
