import { useEffect, useState } from 'react'
import { Badge } from '@/components/common/Badge'
import { Banner } from '@/components/common/Banner'
import { Button } from '@/components/common/Button'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import { useSurfaces } from '@/hooks/use-surfaces'
import { RoleStep } from './RoleStep'
import { AccessReview } from './AccessReview'
import { ScopeText, PermissionDetails } from './AssignmentDetails'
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
  invalidAccess,
  isAccessValid,
  MANAGE_REASONS,
  rebaseDraft,
  reconcileDraft,
  remainsEffective,
  scopeSummary,
  type TAccessDraftRow,
  type TAccessError,
  type TDraftAssignment,
} from '@/utils/access-draft'
import { type TInviteScopeKind } from '@/utils/invite-bindings'
type TStep =
  | { name: 'list' }
  | { name: 'review' }
  | { name: 'role'; key?: string }

export interface IEditAccessModal extends Omit<IModal, 'onSubmit'> {
  accountLabel: string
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
  submittedRows?: TAccessDraftRow[]
  conflict?: boolean
  onSave: (rows: TAccessDraftRow[]) => void
}

export const EditAccessModal = ({
  accountLabel,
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
  error: saveError,
  submittedRows,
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
  const setRow = (key: string | undefined, next: TDraftAssignment | null) => {
    const updated = key
      ? rows.map((row) => (row.key === key ? { ...row, next } : row))
      : [...rows, { key: `new-${Date.now()}`, next }]
    setRows(reconcileDraft(updated))
  }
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
  const error = submittedRows === rows ? saveError : null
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
  const { addModal, removeModal } = useSurfaces()
  const requestClose = () => {
    if (isPending) return
    const id = addModal(
      <Modal
        heading="Discard changes?"
        secondaryActionTrigger={{
          children: 'Keep editing',
          onClick: () => removeModal(id),
        }}
        primaryActionTrigger={{
          children: 'Discard changes',
          variant: 'danger',
          onClick: () => {
            removeModal(id)
            removeModal(props.modalId)
          },
        }}
      >
        Unsaved changes to {accountLabel}’s access will be lost.
      </Modal>
    )
  }
  if (step.name === 'role' && canManage) {
    return (
      <RoleStep
        {...props}
        accountLabel={accountLabel}
        onRequestClose={requestClose}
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
          setRow(editingRow?.key, next)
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
    return (
      <AccessReview
        {...props}
        accountLabel={accountLabel}
        rows={rows}
        roles={roles}
        isPending={isPending}
        error={error}
        onRequestClose={requestClose}
        onBack={() => setStep({ name: 'list' })}
        onUndo={(key) => {
          undo(key)
          setStep({ name: 'list' })
        }}
        onSave={() => onSave(rows)}
      />
    )
  }

  return (
    <Modal
      {...props}
      onRequestClose={changes.length ? requestClose : undefined}
      size="lg"
      heading={heading(canManage || !access ? 'Edit access' : 'View access')}
      footerActions={
        <Text variant="subtext" theme="neutral" className="max-sm:hidden">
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
        <Text className="min-w-0 break-words">
          Roles for <strong>{accountLabel}</strong>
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
      {canManage &&
      changes.length &&
      effective &&
      reviewDisabledReason &&
      !rows.some((row) => row.removedByOther) ? (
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
            const title = roleTitle(shown.roleId, row.current)
            const iconTip = (label: string) => ({
              tipContent: canManage ? label : readOnlyReason,
            })
            return (
              <li key={row.key} className="flex flex-col gap-1 py-4">
                <div className="flex items-start justify-between gap-4">
                  <div className="flex flex-col gap-1 min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <Text
                        weight="strong"
                        className={
                          row.next ? 'break-words' : 'break-words line-through'
                        }
                      >
                        {title}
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
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    {row.removedByOther ? (
                      <Button
                        disabled={!canManage}
                        tooltipProps={
                          !canManage
                            ? { tipContent: readOnlyReason }
                            : undefined
                        }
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
                        variant="icon"
                        aria-label={`Edit ${title}`}
                        disabled={!canManage}
                        tooltipProps={iconTip('Edit role')}
                        onClick={() => setStep({ name: 'role', key: row.key })}
                      >
                        <Icon variant="PencilSimpleIcon" />
                      </Button>
                    ) : null}
                    {row.next && row.current ? (
                      <Button
                        variant="icon"
                        aria-label={`Remove ${title}`}
                        disabled={!canManage}
                        tooltipProps={iconTip('Remove role')}
                        onClick={() => setRow(row.key, null)}
                      >
                        <Icon variant="TrashIcon" />
                      </Button>
                    ) : null}
                    {kind ? (
                      <Button onClick={() => undo(row.key)}>Undo</Button>
                    ) : null}
                  </div>
                </div>
                {row.next && !inert ? (
                  <PermissionDetails role={roleOf(shown.roleId)} compact />
                ) : null}
                {row.removedByOther ? (
                  <Banner theme="warn">
                    Another admin removed{' '}
                    {roleTitle(row.removedByOther.role_id, row.removedByOther)}{' '}
                    ({scopeSummary(fromBinding(row.removedByOther).scope).label}
                    ). Add the proposed role again or undo this change.
                  </Banner>
                ) : null}
                {inert ? (
                  <Text variant="subtext" theme="warn">
                    This assignment grants no access.{' '}
                    {invalidAccess(row.current).reason}
                  </Text>
                ) : null}
                {errorRowKey === row.key ? (
                  <Text variant="subtext" theme="error">
                    {accessError(error)?.error}
                  </Text>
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
