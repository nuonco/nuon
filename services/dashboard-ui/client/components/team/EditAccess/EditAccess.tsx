import { useEffect, useState } from 'react'
import { useForm, useStore } from '@tanstack/react-form'
import { z } from 'zod'
import { Badge } from '@/components/common/Badge'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Card } from '@/components/common/Card'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { FormSelect } from '@/components/common/form/FormSelect'
import { Select } from '@/components/common/form/Select'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type {
  TAPIError,
  TAccessBinding,
  TAccountAccess,
  TApp,
  TInstall,
  TRoleDefinitionView,
} from '@/types'
import {
  accessError,
  changeKind,
  draftChanges,
  draftProblem,
  draftRequest,
  fromBinding,
  initialDraft,
  isAccessValid,
  isBroadScope,
  MANAGE_REASONS,
  rebaseDraft,
  remainsEffective,
  roleRisks,
  scopeSummary,
  widensScope,
  type TAccessDraftRow,
  type TAccessError,
  type TAccessScope,
  type TDraftAssignment,
} from '@/utils/access-draft'
import {
  defaultInviteScopeId,
  inviteRoleOptions,
  inviteScopeOptions,
  type TInviteScopeKind,
} from '@/utils/invite-bindings'
import { scopeResourceOptions } from '../scope-resource-options'

const roleSchema = z.object({
  roleId: z.string().min(1, 'Select a role'),
  scopeKind: z.enum(['org', 'app', 'install']),
  scopeId: z.string().min(1, 'Select where this role applies'),
})

type TStep =
  | { name: 'list' }
  | { name: 'review' }
  | { name: 'role'; key?: string }

export interface IEditAccessModal extends Omit<IModal, 'onSubmit'> {
  accountEmail: string
  orgId: string
  access?: TAccountAccess
  accessLoading?: boolean
  accessError?: TAPIError | null
  onRetryAccess?: () => void
  roles: TRoleDefinitionView[]
  apps?: TApp[]
  installs?: TInstall[]
  resourcesLoading?: boolean
  resourcesError?: TAPIError | null
  onRetryResources?: () => void
  onScopeKindChange?: (kind: TInviteScopeKind) => void
  isPending: boolean
  error: TAccessError | null
  conflict?: boolean
  onSave: (rows: TAccessDraftRow[]) => void
}

const ScopeText = ({ scope }: { scope: TAccessScope }) => {
  const { label, id } = scopeSummary(scope)
  return (
    <Text variant="subtext" theme="neutral" className="break-words">
      {label}
      {id ? (
        <Text family="mono" variant="subtext" theme="neutral" className="ml-2">
          {id}
        </Text>
      ) : null}
    </Text>
  )
}

export const EditAccessModal = ({
  accountEmail,
  orgId,
  access,
  accessLoading,
  accessError: loadError,
  onRetryAccess,
  roles,
  apps,
  installs,
  resourcesLoading,
  resourcesError,
  onRetryResources,
  onScopeKindChange,
  isPending,
  error,
  conflict,
  onSave,
  ...props
}: IEditAccessModal) => {
  const [rows, setRows] = useState<TAccessDraftRow[]>(() =>
    initialDraft(access)
  )
  const [step, setStep] = useState<TStep>({ name: 'list' })
  const [seenRevision, setSeenRevision] = useState(access?.revision)

  useEffect(() => {
    if (conflict) setStep({ name: 'list' })
  }, [conflict])

  useEffect(() => {
    if (access?.revision === seenRevision) return
    setStep({ name: 'list' })
    setRows((current) =>
      seenRevision ? rebaseDraft(current, access) : initialDraft(access)
    )
    setSeenRevision(access?.revision)
  }, [access, seenRevision])

  const canManage =
    !!access?.manage?.allowed &&
    !accessLoading &&
    !loadError &&
    access.revision === seenRevision
  const readOnlyReason =
    MANAGE_REASONS[access?.manage?.reason ?? ''] ??
    'You can’t change this account’s access.'
  const changes = draftChanges(rows)
  const effective = remainsEffective(rows, access)
  const roleOf = (id?: string, binding?: TAccessBinding) =>
    roles.find((role) => role.id === id) ??
    (binding?.role_id === id ? binding?.role : undefined)
  const roleTitle = (id?: string, binding?: TAccessBinding) =>
    roleOf(id, binding)?.title || 'Unknown role'
  const setRow = (key: string, next: TDraftAssignment | null) =>
    setRows((current) =>
      current.map((row) => (row.key === key ? { ...row, next } : row))
    )
  const undo = (key: string) =>
    setRows((current) =>
      current.flatMap((row) =>
        row.key !== key
          ? [row]
          : row.current
            ? [{ ...row, next: fromBinding(row.current) }]
            : []
      )
    )
  const errorRowKey =
    error?.binding_index != null
      ? draftRequest(rows, access?.catalog_revision ?? '').keys[
          error.binding_index
        ]
      : undefined

  const editingRow =
    step.name === 'role' && step.key
      ? rows.find((row) => row.key === step.key)
      : undefined

  const reviewDisabledReason = draftProblem(rows, access, roles)
  if (step.name === 'role' && canManage) {
    return (
      <RoleStep
        {...props}
        orgId={orgId}
        roles={roles}
        rows={rows}
        editing={editingRow}
        apps={apps}
        installs={installs}
        resourcesLoading={resourcesLoading}
        resourcesError={resourcesError}
        onRetryResources={onRetryResources}
        onScopeKindChange={onScopeKindChange}
        onCancel={() => setStep({ name: 'list' })}
        onDone={(next) => {
          if (editingRow) setRow(editingRow.key, next)
          else
            setRows((current) => [
              ...current,
              { key: `new-${Date.now()}`, next },
            ])
          setStep({ name: 'list' })
        }}
      />
    )
  }

  const heading = (text: string) => (
    <Text flex className="gap-4" variant="h3" weight="strong">
      <Icon variant="UserCheckIcon" size="24" />
      {text}
    </Text>
  )

  if (step.name === 'review' && canManage && !reviewDisabledReason) {
    const kept = rows.filter((row) => row.next && changeKind(row) === null)
    const broadRemaining = rows.filter(
      (row) => row.next && isBroadScope(row.next.scope)
    )
    return (
      <Modal
        {...props}
        size="lg"
        heading={heading('Review access changes')}
        footerActions={
          <Text variant="subtext" theme="neutral">
            Only these changes will be saved.
          </Text>
        }
        secondaryActionTrigger={{
          children: 'Back to editing',
          disabled: isPending,
          onClick: () => setStep({ name: 'list' }),
        }}
        primaryActionTrigger={{
          children: isPending ? (
            <span className="flex items-center gap-2">
              <Icon variant="Loading" /> Saving...
            </span>
          ) : (
            'Save changes'
          ),
          disabled: isPending || !changes.length,
          onClick: () => onSave(rows),
          variant: 'primary',
        }}
      >
        <FormErrorBanner
          error={accessError(error)}
          fallback="Unable to update access"
        />
        {changes.map((row) => {
          const kind = changeKind(row)!
          const before = row.current ? fromBinding(row.current) : undefined
          const after = row.next ?? undefined
          const roleChanged = before && after && before.roleId !== after.roleId
          const scopeChanged =
            before &&
            after &&
            (before.scope.kind !== after.scope.kind ||
              before.scope.id !== after.scope.id)
          const title =
            kind === 'added'
              ? 'Add role'
              : kind === 'removed'
                ? 'Remove role'
                : roleChanged && scopeChanged
                  ? 'Role and scope change'
                  : roleChanged
                    ? 'Role change'
                    : 'Scope change'
          const risks = after ? roleRisks(roleOf(after.roleId)) : []
          const widened =
            before && after && widensScope(before.scope, after.scope)
          return (
            <Card
              key={row.key}
              className="flex flex-col gap-4"
              data-testid="access-change"
            >
              <div className="flex items-center justify-between gap-4">
                <Text weight="strong">{title}</Text>
                <Button
                  disabled={isPending}
                  onClick={() => {
                    undo(row.key)
                    setStep({ name: 'list' })
                  }}
                >
                  Undo
                </Button>
              </div>
              {kind === 'changed' && before && after ? (
                <div className="grid grid-cols-1 md:grid-cols-[1fr_auto_1fr] items-center gap-4">
                  <div className="flex flex-col gap-1">
                    <Text variant="subtext" theme="neutral">
                      Current
                    </Text>
                    <Text variant="h3" weight="strong">
                      {roleTitle(before.roleId, row.current)}
                    </Text>
                    <ScopeText scope={before.scope} />
                  </div>
                  <Icon variant="ArrowRightIcon" size="20" />
                  <div className="flex flex-col gap-1">
                    <Text variant="subtext" theme="neutral">
                      After saving
                    </Text>
                    <Text variant="h3" weight="strong" theme="info">
                      {roleTitle(after.roleId)}
                    </Text>
                    <ScopeText scope={after.scope} />
                  </div>
                </div>
              ) : (
                <div className="flex flex-col gap-1">
                  <Text variant="h3" weight="strong">
                    {roleTitle((after ?? before)?.roleId, row.current)}
                  </Text>
                  <ScopeText scope={(after ?? before)!.scope} />
                </div>
              )}
              {after && (widened || risks.length) ? (
                <Banner theme="warn">
                  {widened
                    ? 'Wider scope: applies to current and future resources. '
                    : ''}
                  {risks.join(' ')}
                </Banner>
              ) : null}
              {kind === 'removed' ? (
                <Text variant="subtext" theme="neutral">
                  {row.current && !isAccessValid(row.current)
                    ? 'This assignment grants no access. Removing it won’t change access.'
                    : broadRemaining.length
                      ? `Roles add together. Access through ${broadRemaining
                          .map(
                            (r) =>
                              `${roleTitle(r.next?.roleId, r.current)} (${scopeSummary(r.next!.scope).label})`
                          )
                          .join(', ')} remains.`
                      : 'Roles add together. Other roles may still grant access to the same resources.'}
                </Text>
              ) : null}
            </Card>
          )
        })}
        {kept.length ? (
          <div className="flex flex-col gap-2">
            <Text weight="strong">Unchanged roles ({kept.length})</Text>
            {kept.map((row) => (
              <div key={row.key} className="flex flex-col">
                <Text>{roleTitle(row.next?.roleId, row.current)}</Text>
                <ScopeText scope={row.next!.scope} />
              </div>
            ))}
          </div>
        ) : null}
      </Modal>
    )
  }

  return (
    <Modal
      {...props}
      size="lg"
      heading={heading(canManage || !access ? 'Edit access' : 'View access')}
      footerActions={
        <Text variant="subtext" theme="neutral">
          {changes.length
            ? `${changes.length} change${changes.length === 1 ? '' : 's'} pending`
            : 'Roles add together.'}
        </Text>
      }
      primaryActionTrigger={
        canManage
          ? {
              children: 'Review changes',
              disabled: !!reviewDisabledReason,
              tooltipProps: reviewDisabledReason
                ? { tipContent: reviewDisabledReason }
                : undefined,
              onClick: () => setStep({ name: 'review' }),
              variant: 'primary',
            }
          : undefined
      }
    >
      <div className="flex items-center justify-between gap-4">
        <Text>
          Roles for <strong>{accountEmail}</strong>
        </Text>
        {access ? (
          <Button
            disabled={!canManage}
            tooltipProps={
              canManage ? undefined : { tipContent: readOnlyReason }
            }
            onClick={() => setStep({ name: 'role' })}
          >
            <Icon variant="PlusIcon" /> Add role
          </Button>
        ) : null}
      </div>
      {loadError ? (
        <Banner theme="error">
          <div className="flex flex-col items-start gap-2">
            <Text>Unable to load access</Text>
            <Text variant="subtext">{loadError.description}</Text>
            <Button disabled={accessLoading} onClick={onRetryAccess}>
              {accessLoading ? 'Retrying...' : 'Retry'}
            </Button>
          </div>
        </Banner>
      ) : null}
      {conflict && !loadError ? (
        <Banner theme="warn">
          {accessLoading
            ? 'Reloading access and roles…'
            : 'Access or role definitions changed. Nothing was saved. Check the latest assignments and review your draft again.'}
        </Banner>
      ) : null}
      {access && !access.manage?.allowed ? (
        <Banner theme="info">{readOnlyReason}</Banner>
      ) : null}
      {canManage && changes.length && effective && reviewDisabledReason ? (
        <Banner theme="warn">{reviewDisabledReason}</Banner>
      ) : null}
      {!effective ? (
        <Banner theme="warn">
          Keep at least one active role. To remove this member and revoke their
          credentials, use Remove user on the Team page.
        </Banner>
      ) : null}
      {accessLoading && !access ? (
        <Text loading>Loading access</Text>
      ) : (
        <ul className="flex flex-col divide-y">
          {rows.map((row) => {
            const kind = changeKind(row)
            const shown = row.next ?? fromBinding(row.current!)
            const inert =
              row.current && kind === null && !isAccessValid(row.current)
            return (
              <li
                key={row.key}
                className="flex flex-wrap items-center justify-between gap-4 py-4"
              >
                <div className="flex flex-col gap-1 min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <Text
                      weight="strong"
                      className={row.next ? undefined : 'line-through'}
                    >
                      {roleTitle(shown.roleId, row.current)}
                    </Text>
                    {kind ? (
                      <Badge
                        size="sm"
                        theme={kind === 'removed' ? 'error' : 'info'}
                      >
                        {kind === 'added'
                          ? 'Add'
                          : kind === 'removed'
                            ? 'Remove'
                            : 'Change'}
                      </Badge>
                    ) : null}
                  </div>
                  <ScopeText scope={shown.scope} />
                  {row.removedByOther ? (
                    <Banner theme="warn">
                      Another admin removed{' '}
                      {roleTitle(
                        row.removedByOther.role_id,
                        row.removedByOther
                      )}{' '}
                      (
                      {
                        scopeSummary(fromBinding(row.removedByOther).scope)
                          .label
                      }
                      ). Add the proposed role again or undo this change.
                    </Banner>
                  ) : null}
                  {inert ? (
                    <Text variant="subtext" theme="warn">
                      This assignment grants no access. Its role or scope no
                      longer exists.
                    </Text>
                  ) : null}
                  {errorRowKey === row.key ? (
                    <Text variant="subtext" theme="error">
                      {accessError(error)?.error}
                    </Text>
                  ) : null}
                </div>
                {canManage ? (
                  <div className="flex items-center gap-2">
                    {row.removedByOther ? (
                      <Button
                        onClick={() =>
                          setRows(
                            rows.map((r) =>
                              r === row
                                ? { ...r, removedByOther: undefined }
                                : r
                            )
                          )
                        }
                      >
                        Add again
                      </Button>
                    ) : row.next && !inert ? (
                      <Button
                        onClick={() => setStep({ name: 'role', key: row.key })}
                      >
                        Edit
                      </Button>
                    ) : null}
                    {row.next && row.current ? (
                      <Button onClick={() => setRow(row.key, null)}>
                        Remove
                      </Button>
                    ) : null}
                    {kind ? (
                      <Button onClick={() => undo(row.key)}>Undo</Button>
                    ) : null}
                  </div>
                ) : null}
              </li>
            )
          })}
          {(access?.protected_bindings ?? []).map((binding) => (
            <li key={binding.id} className="flex flex-col gap-1 py-4">
              <div className="flex flex-wrap items-center gap-2">
                <Text weight="strong">
                  {roleTitle(binding.role_id, binding)}
                </Text>
                <Badge size="sm" theme="default">
                  System · Not editable
                </Badge>
              </div>
              <ScopeText
                scope={{
                  kind: binding.scope_kind ?? '',
                  id: binding.scope_id ?? '',
                  label: binding.scope_label,
                }}
              />
            </li>
          ))}
          {access && !rows.length && !access.protected_bindings?.length ? (
            <Text theme="neutral" className="py-4">
              No role assignments
            </Text>
          ) : null}
        </ul>
      )}
    </Modal>
  )
}

const RoleStep = ({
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

  useEffect(() => {
    onScopeKindChange?.(values.scopeKind)
  }, [values.scopeKind, onScopeKindChange])

  const role = roles.find((r) => r.id === values.roleId)
  const scopeOptions = inviteScopeOptions(role)
  const scopeOptionsFor = (id: string) =>
    inviteScopeOptions(roles.find((r) => r.id === id)).some(
      (o) => o.value === values.scopeKind
    )
  const resourceOptions = scopeResourceOptions(values.scopeKind, apps, installs)
  const setScopeKind = (kind: TInviteScopeKind) => {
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
  const unchanged =
    !!start &&
    start.roleId === next.roleId &&
    start.scope.kind === next.scope.kind &&
    start.scope.id === next.scope.id
  const duplicate = rows.some(
    (row) =>
      row !== editing &&
      row.next?.roleId === next.roleId &&
      row.next.scope.kind === next.scope.kind &&
      row.next.scope.id === next.scope.id
  )
  const scopedResourcesBlocked =
    values.scopeKind !== 'org' && (!!resourcesError || !!resourcesLoading)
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

  return (
    <Modal
      {...props}
      size="lg"
      heading={
        <Text flex className="gap-4" variant="h3" weight="strong">
          <Icon variant="UserCheckIcon" size="24" />
          {editing ? 'Edit role' : 'Add role'}
        </Text>
      }
      footerActions={
        <Text variant="subtext" theme="neutral">
          Changes stay in the draft until you save.
        </Text>
      }
      secondaryActionTrigger={{ children: 'Back', onClick: onCancel }}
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
        {editing?.current ? (
          <Text variant="subtext" theme="neutral">
            Editing {role?.title ?? 'role'}. Saving replaces this assignment
            with the new one.
          </Text>
        ) : null}
        <form.Field name="roleId">
          {(field) => (
            <FormSelect
              field={field}
              options={inviteRoleOptions(roles).map((option) =>
                scopeOptionsFor(option.value)
                  ? option
                  : {
                      ...option,
                      disabled: true,
                      detail: 'Choose a compatible scope first.',
                    }
              )}
              placeholder="Select a role"
              labelProps={{ labelText: 'Role' }}
              helperText={role?.description}
            />
          )}
        </form.Field>
        {role && scopeOptions.length > 1 ? (
          <Select
            value={values.scopeKind}
            options={scopeOptions}
            onChange={(value) => setScopeKind(value as TInviteScopeKind)}
            labelProps={{ labelText: 'Applies to' }}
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
        {role && values.scopeKind !== 'org' ? (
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
        {role && risks.length ? (
          <Banner theme="warn">{risks.join(' ')}</Banner>
        ) : null}
      </form>
    </Modal>
  )
}
