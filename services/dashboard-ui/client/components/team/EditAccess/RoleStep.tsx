import { useEffect } from 'react'
import { useForm, useStore } from '@tanstack/react-form'
import { z } from 'zod'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { Tooltip } from '@/components/common/Tooltip'
import { FormSelect } from '@/components/common/form/FormSelect'
import { RadioInput } from '@/components/common/form/RadioInput'
import { PermissionDetails } from './AssignmentDetails'
import { humanize } from '@/utils/string-utils'
import { Select } from '@/components/common/form/Select'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type { TAPIError, TApp, TInstall, TRoleDefinitionView } from '@/types'
import {
  draftChanges,
  roleRisks,
  sameAssignment,
  type TAccessDraftRow,
  type TDraftAssignment,
} from '@/utils/access-draft'
import {
  defaultInviteScopeId,
  isInvitableRole,
  inviteScopeOptions,
  type TInviteScopeKind,
} from '@/utils/invite-bindings'
import { scopeResourceOptions } from '../scope-resource-options'

const roleSchema = z.object({
  roleId: z.string().min(1, 'Select a role'),
  scopeKind: z.enum(['org', 'app', 'install']),
  scopeId: z.string().min(1, 'Select where this role applies'),
})

export const RoleStep = ({
  accountEmail,
  orgId,
  roles,
  rows,
  editing,
  apps,
  installs,
  resourcesLoading,
  resourcesError,
  onRetryResources,
  onScopeKindChange,
  onCancel,
  onDone,
  ...props
}: Omit<IModal, 'onSubmit'> & {
  accountEmail: string
  orgId: string
  roles: TRoleDefinitionView[]
  rows: TAccessDraftRow[]
  editing?: TAccessDraftRow
  apps?: TApp[]
  installs?: TInstall[]
  resourcesLoading?: boolean
  resourcesError?: TAPIError | null
  onRetryResources?: () => void
  onScopeKindChange?: (kind: TInviteScopeKind) => void
  onCancel: () => void
  onDone: (next: TDraftAssignment) => void
}) => {
  const start = editing?.next
  const form = useForm({
    defaultValues: {
      roleId: start?.roleId ?? '',
      scopeKind: (start?.scope.kind ?? 'org') as TInviteScopeKind,
      scopeId: start?.scope.id ?? orgId,
    },
    validators: { onMount: roleSchema, onChange: roleSchema },
  })
  const values = useStore(form.store, (s) => s.values)
  const canSubmit = useStore(form.store, (s) => s.canSubmit)
  const isDefault = useStore(form.store, (s) => s.isDefaultValue)

  useEffect(() => {
    onScopeKindChange?.(values.scopeKind)
  }, [values.scopeKind, onScopeKindChange])

  const role = roles.find((r) => r.id === values.roleId)
  const scopeOptions = inviteScopeOptions(role)
  const available = roles.filter(isInvitableRole)
  const resourceOptions = scopeResourceOptions(values.scopeKind, apps, installs)
  const setScopeKind = (kind: TInviteScopeKind) => {
    if (kind === values.scopeKind) return
    form.setFieldValue('scopeKind', kind)
    form.setFieldValue('scopeId', defaultInviteScopeId(kind, orgId))
  }
  const next: TDraftAssignment = {
    roleId: values.roleId,
    scope: {
      kind: values.scopeKind,
      id: values.scopeId,
      label: resourceOptions.find((o) => o.value === values.scopeId)?.label,
    },
  }
  const unchanged = start && sameAssignment(start, next)
  const duplicate = rows.some(
    (row) => row !== editing && row.next && sameAssignment(row.next, next)
  )
  const scopedResourcesBlocked =
    values.scopeKind !== 'org' &&
    (!!resourcesError ||
      !!resourcesLoading ||
      !resourceOptions.some((o) => o.value === values.scopeId))
  const disabledReason = !role?.assignment?.eligible
    ? 'Select a role you can grant.'
    : !scopeOptions.some((o) => o.value === values.scopeKind)
      ? 'Choose a compatible scope.'
      : duplicate
        ? 'This role is already assigned at this scope.'
        : unchanged
          ? 'Change the role or scope first.'
          : undefined
  const risks = roleRisks(role)
  const scopeRestricted = available.some(
    (r) =>
      r.assignment?.eligible &&
      !inviteScopeOptions(r).some((o) => o.value === values.scopeKind)
  )
  const scopeSection = role ? (
    <section className="flex flex-col gap-4">
      <div className="flex flex-col gap-1">
        <Text weight="strong">Where it applies</Text>
        <Text variant="subtext" theme="neutral">
          The role grants access only within this scope.
        </Text>
      </div>
      {scopeOptions.length > 1 ? (
        <Select
          id="role-scope-kind"
          value={values.scopeKind}
          options={scopeOptions}
          onChange={(value) => setScopeKind(value as TInviteScopeKind)}
          labelProps={{ labelText: 'Applies to' }}
          helperText={
            scopeRestricted
              ? 'Choose a broader scope to make more roles available.'
              : undefined
          }
        />
      ) : null}
      {resourcesError && values.scopeKind !== 'org' ? (
        <Banner theme="error">
          <div className="flex flex-col items-start gap-2">
            <Text>Unable to load {values.scopeKind}s</Text>
            <Button onClick={onRetryResources}>Retry</Button>
          </div>
        </Banner>
      ) : null}
      {values.scopeKind !== 'org' ? (
        <form.Field name="scopeId">
          {(field) => (
            <FormSelect
              field={field}
              options={resourceOptions}
              disabled={!!resourcesLoading || !!resourcesError}
              searchable
              placeholder={
                resourcesLoading
                  ? `Loading ${values.scopeKind}s...`
                  : `Select an ${values.scopeKind}`
              }
              labelProps={{
                labelText: values.scopeKind === 'app' ? 'App' : 'Install',
              }}
            />
          )}
        </form.Field>
      ) : null}
      {role && values.scopeKind === 'org' ? (
        <Text theme="neutral">
          {role.assignment?.presentation?.grid?.row === 'install'
            ? 'All current and future installs in this org.'
            : role.assignment?.presentation?.grid?.row === 'app'
              ? 'All current and future apps and their installs in this org.'
              : 'Applies across this org.'}
        </Text>
      ) : null}
      {role &&
      values.scopeKind === 'app' &&
      role.assignment?.presentation?.grid?.row === 'install' ? (
        <Text theme="neutral">
          Applies to current and future installs of the selected apps, without
          granting app configuration access.
        </Text>
      ) : null}
    </section>
  ) : null

  return (
    <Modal
      {...props}
      onRequestClose={
        !isDefault || draftChanges(rows).length
          ? props.onRequestClose
          : undefined
      }
      size="lg"
      heading={
        <Text flex className="gap-4" variant="h3" weight="strong">
          <Icon variant="UserCheckIcon" size="24" />
          {editing ? 'Edit role' : 'Add role'}
        </Text>
      }
      footerActions={
        <Text variant="subtext" theme="neutral" className="max-sm:hidden">
          You’ll review the draft before saving.
        </Text>
      }
      secondaryActionTrigger={{
        children: editing ? 'Cancel edit' : 'Cancel adding role',
        onClick: onCancel,
      }}
      primaryActionTrigger={{
        children: editing ? 'Update draft' : 'Add to draft',
        disabled: !canSubmit || !!disabledReason || scopedResourcesBlocked,
        tooltipProps: disabledReason
          ? { tipContent: disabledReason }
          : undefined,
        onClick: () => onDone(next),
        variant: 'primary',
      }}
    >
      <form
        className="flex flex-col gap-6"
        noValidate
        onSubmit={(event) => event.preventDefault()}
      >
        <Text>
          Role for <strong>{accountEmail}</strong>
        </Text>
        {editing && scopeSection ? (
          <>
            {scopeSection}
            <hr />
          </>
        ) : null}
        <section className="flex flex-col gap-4">
          <div className="flex flex-col gap-1">
            <Text weight="strong">Role</Text>
            <Text variant="subtext" theme="neutral">
              Rows set what the role covers. Columns go from read-only to full
              control.
            </Text>
          </div>
          <form.Field name="roleId">
            {(field) => {
              const option = (r: TRoleDefinitionView, label: string) => {
                const supported = inviteScopeOptions(r)
                const reason = !r.assignment?.eligible
                  ? 'You don’t have permission to grant this role.'
                  : !supported.some((o) => o.value === values.scopeKind)
                    ? `To select this role, choose ${supported.map((o) => o.label).join(' or ')} under “Applies to”.`
                    : undefined
                const radio = (
                  <RadioInput
                    key={r.id}
                    name={field.name}
                    aria-label={r.title}
                    value={r.id}
                    checked={field.state.value === r.id}
                    disabled={!!reason}
                    onChange={() => field.handleChange(r.id)}
                    onBlur={field.handleBlur}
                    labelProps={{
                      labelText: label,
                      className: reason
                        ? 'opacity-50 border w-full pointer-events-none'
                        : field.state.value === r.id
                          ? 'border bg-elevation-1 font-semibold'
                          : 'border',
                    }}
                  />
                )
                return reason ? (
                  <Tooltip
                    key={r.id}
                    className="w-full cursor-not-allowed rounded-md"
                    tabIndex={0}
                    aria-label={`${r.title}: ${reason}`}
                    tipContent={reason}
                    tipContentClassName="max-w-64 whitespace-normal"
                  >
                    {radio}
                  </Tooltip>
                ) : (
                  radio
                )
              }
              return (
                <div
                  role="radiogroup"
                  aria-label="Role"
                  className="flex flex-col gap-2"
                >
                  {['org', 'app', 'install'].map((row) => {
                    const group = available.filter(
                      (r) => r.assignment?.presentation?.grid?.row === row
                    )
                    return group.length ? (
                      <div
                        key={row}
                        className="grid grid-cols-3 sm:grid-cols-4 gap-2 items-center"
                      >
                        <Text
                          className="col-span-3 sm:col-span-1"
                          weight="strong"
                        >
                          {humanize(row)}
                        </Text>
                        {['reader', 'editor', 'admin'].map((column) => {
                          const r = group.find(
                            (item) =>
                              item.assignment.presentation.grid.column ===
                              column
                          )
                          return r ? (
                            option(r, humanize(column))
                          ) : (
                            <span key={column} />
                          )
                        })}
                      </div>
                    ) : null
                  })}
                  {available
                    .filter((r) => !r.assignment?.presentation?.grid)
                    .map((r) => option(r, r.title))}
                </div>
              )
            }}
          </form.Field>
          {role ? (
            <div className="flex flex-col gap-1">
              <Text weight="strong">{role.title}</Text>
              <Text>{role.description}</Text>
              <PermissionDetails role={role} />
            </div>
          ) : null}
          {role && risks.length ? (
            <Banner theme="warn">{risks.join(' ')}</Banner>
          ) : null}
        </section>
        {!editing && scopeSection ? (
          <>
            <hr />
            {scopeSection}
          </>
        ) : null}
      </form>
    </Modal>
  )
}
