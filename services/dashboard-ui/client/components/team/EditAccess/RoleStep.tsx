import { Fragment, useEffect } from 'react'
import { useForm, useStore } from '@tanstack/react-form'
import { z } from 'zod'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { Tooltip } from '@/components/common/Tooltip'
import { FormSelect } from '@/components/common/form/FormSelect'
import { RadioInput } from '@/components/common/form/RadioInput'
import { RoleDetails } from './AssignmentDetails'
import { cn } from '@/utils/classnames'
import { humanize } from '@/utils/string-utils'
import { Select } from '@/components/common/form/Select'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type { TAPIError, TApp, TInstall, TRoleDefinitionView } from '@/types'
import {
  draftChanges,
  roleRisks,
  scopeSummary,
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

const GRID_COLUMNS = [
  { key: 'reader', label: 'Reader', note: 'View only' },
  { key: 'editor', label: 'Editor', note: 'Make changes' },
  { key: 'admin', label: 'Admin', note: 'Full control' },
]

const GRID_ROWS = [
  { key: 'org', label: 'Org', note: 'Everything in the org' },
  { key: 'app', label: 'App', note: 'Apps and their installs' },
  { key: 'install', label: 'Install', note: 'Installs only' },
]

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
  // Changing the role never changes the scope: a different scope grants
  // different access, so an unsupported one blocks the draft until the
  // user picks one themselves.
  const scopeUnsupported =
    !!role && !scopeOptions.some((o) => o.value === values.scopeKind)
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
    : scopeUnsupported
      ? 'Choose where this role applies.'
      : duplicate
        ? 'This role is already assigned at this scope.'
        : unchanged
          ? 'Change the role or scope first.'
          : undefined
  const risks = roleRisks(role)
  const scopeSection =
    role && (scopeOptions.length > 1 || scopeUnsupported) ? (
      <section className="flex flex-col gap-4">
        <Text role="heading" aria-level={3} weight="strong">
          Where it applies
        </Text>
        <div className="grid grid-cols-1 items-start gap-4 sm:grid-cols-2">
          <Select
            id="role-scope-kind"
            value={values.scopeKind}
            options={
              scopeUnsupported
                ? [
                    ...scopeOptions,
                    {
                      value: values.scopeKind,
                      label: humanize(values.scopeKind),
                      disabled: true,
                    },
                  ]
                : scopeOptions
            }
            error={scopeUnsupported}
            errorMessage={
              scopeUnsupported
                ? `${role.title} applies to ${scopeOptions.map((o) => o.label.toLowerCase()).join(' or ')} only.`
                : undefined
            }
            onChange={(value) => setScopeKind(value as TInviteScopeKind)}
            labelProps={{ labelText: 'Level' }}
          />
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
        </div>
        {resourcesError && values.scopeKind !== 'org' ? (
          <Banner theme="error">
            <div className="flex flex-col items-start gap-2">
              <Text>Unable to load {values.scopeKind}s</Text>
              <Button onClick={onRetryResources}>Retry</Button>
            </div>
          </Banner>
        ) : null}
        {values.scopeKind === 'org' ? (
          <Text variant="subtext" theme="neutral">
            {role.assignment?.presentation?.grid?.row === 'install'
              ? 'All current and future installs in this org.'
              : 'All current and future apps and their installs in this org.'}
          </Text>
        ) : null}
        {values.scopeKind === 'app' &&
        role.assignment?.presentation?.grid?.row === 'install' ? (
          <Text variant="subtext" theme="neutral">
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
        <span className="flex items-center gap-4">
          <Icon variant="UserCheckIcon" size="24" />
          <span className="flex flex-col">
            <Text variant="h3" weight="strong">
              {editing ? 'Edit role' : 'Add role'}
            </Text>
            <Text variant="subtext" theme="neutral">
              For {accountEmail}
            </Text>
          </span>
        </span>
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
        <section className="flex flex-col gap-3">
          <Text role="heading" aria-level={3} weight="strong">
            Role
          </Text>
          <form.Field name="roleId">
            {(field) => {
              const option = (r: TRoleDefinitionView, label?: string) => {
                const reason = !r.assignment?.eligible
                  ? 'You don’t have permission to grant this role.'
                  : undefined
                const selected = field.state.value === r.id
                const radio = (
                  <RadioInput
                    key={r.id}
                    name={field.name}
                    aria-label={r.title}
                    value={r.id}
                    checked={selected}
                    disabled={!!reason}
                    onChange={() => field.handleChange(r.id)}
                    onBlur={field.handleBlur}
                    labelProps={{
                      labelText: label ?? r.title,
                      labelTextProps: {
                        variant: 'body',
                        className: label ? undefined : 'sm:hidden',
                      },
                      className: cn(
                        'h-full w-full border px-3 py-2.5',
                        label ? undefined : 'sm:justify-center',
                        reason && 'pointer-events-none opacity-50',
                        selected &&
                          '!border-primary-500 bg-primary-500/10 font-semibold dark:bg-primary-400/10'
                      ),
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
              const gridRows = GRID_ROWS.map((row) => ({
                ...row,
                roles: available.filter(
                  (r) => r.assignment?.presentation?.grid?.row === row.key
                ),
              })).filter((row) => row.roles.length)
              return (
                <div
                  role="radiogroup"
                  aria-label="Role"
                  className="flex flex-col gap-2"
                >
                  {gridRows.length ? (
                    <div className="grid grid-cols-3 gap-2 sm:grid-cols-[minmax(0,10rem)_repeat(3,minmax(0,1fr))]">
                      <span className="max-sm:hidden" />
                      {GRID_COLUMNS.map((column) => (
                        <div
                          key={column.key}
                          className="flex flex-col items-center max-sm:hidden"
                        >
                          <Text weight="strong">{column.label}</Text>
                          <Text variant="subtext" theme="neutral">
                            {column.note}
                          </Text>
                        </div>
                      ))}
                      {gridRows.map((row) => (
                        <Fragment key={row.key}>
                          <div className="col-span-3 flex flex-col justify-center max-sm:mt-2 sm:col-span-1">
                            <Text weight="strong">{row.label}</Text>
                            <Text variant="subtext" theme="neutral">
                              {row.note}
                            </Text>
                          </div>
                          {GRID_COLUMNS.map((column) => {
                            const r = row.roles.find(
                              (item) =>
                                item.assignment.presentation.grid.column ===
                                column.key
                            )
                            return r ? option(r) : <span key={column.key} />
                          })}
                        </Fragment>
                      ))}
                    </div>
                  ) : null}
                  {available
                    .filter((r) => !r.assignment?.presentation?.grid)
                    .map((r) => option(r, r.title))}
                </div>
              )
            }}
          </form.Field>
        </section>
        {scopeSection ? (
          <>
            <hr />
            {scopeSection}
          </>
        ) : null}
        {role ? (
          <RoleDetails
            key={role.id}
            role={role}
            risks={risks}
            scope={
              scopeUnsupported ? undefined : scopeSummary(next.scope).label
            }
          />
        ) : null}
      </form>
    </Modal>
  )
}
