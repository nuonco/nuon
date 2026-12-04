import { useForm, useStore } from '@tanstack/react-form'
import { z } from 'zod'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { FormSelect } from '@/components/common/form/FormSelect'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type { TAPIError } from '@/types'

const schema = z.object({ roleType: z.string().min(1, 'Select an org preset') })

export const ChangeRoleModal = ({
  accountEmail,
  currentRole,
  currentRoleLabel,
  isPending,
  error,
  roleOptions: fetchedRoleOptions,
  onSubmit,
  ...props
}: {
  accountEmail: string
  currentRole: string
  currentRoleLabel?: string
  isPending: boolean
  error: TAPIError | null
  roleOptions: { value: string; label: string; description?: string }[]
  onSubmit: (params: { roleType: string }) => void
} & Omit<IModal, 'onSubmit'>) => {
  const form = useForm({
    defaultValues: { roleType: currentRole || '' },
    validators: { onMount: schema, onChange: schema },
    onSubmit: ({ value }) => onSubmit(value),
  })
  const roleType = useStore(form.store, (state) => state.values.roleType)
  const canSubmit = useStore(form.store, (state) => state.canSubmit)

  const roleOptions =
    !currentRole ||
    fetchedRoleOptions.some((option) => option.value === currentRole)
      ? fetchedRoleOptions
      : [
          ...fetchedRoleOptions,
          { value: currentRole, label: currentRoleLabel || currentRole },
        ]

  return (
    <Modal
      heading={
        <Text flex className="gap-4" variant="h3" weight="strong">
          <Icon variant="UserCheckIcon" size="24" />
          Change org preset
        </Text>
      }
      primaryActionTrigger={{
        children: isPending ? (
          <span className="flex items-center gap-2">
            <Icon variant="Loading" /> Saving...
          </span>
        ) : (
          'Save org preset'
        ),
        disabled: !canSubmit || isPending || roleType === currentRole,
        onClick: () => form.handleSubmit(),
        variant: 'primary',
      }}
      {...props}
    >
      <form
        className="flex flex-col gap-6"
        noValidate
        onSubmit={(event) => event.preventDefault()}
      >
        <FormErrorBanner error={error} fallback="Unable to change org preset" />

        <Text>
          Change the org preset for <strong>{accountEmail}</strong>. Other role
          assignments, including scoped and system assignments, are preserved.
        </Text>

        <form.Field name="roleType">
          {(field) => (
            <FormSelect
              field={field}
              options={roleOptions}
              disabled={isPending}
              labelProps={{ labelText: 'Org preset' }}
            />
          )}
        </form.Field>
      </form>
    </Modal>
  )
}
