import { Button } from '@/components/common/Button'
import { Card } from '@/components/common/Card'
import { Expand } from '@/components/common/Expand'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { FormErrorBanner } from '@/components/common/form/FormErrorBanner'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import type { TRoleDefinitionView } from '@/types'
import {
  accessError,
  changeKind,
  draftChanges,
  fromBinding,
  isAccessValid,
  reviewPermissions,
  scopeChangeWarning,
  type TAccessDraftRow,
  type TAccessError,
  type TDraftAssignment,
} from '@/utils/access-draft'
import { RoleCautions, ScopeText } from './AssignmentDetails'

export function AccessReview({
  rows,
  roles,
  accountEmail,
  error,
  isPending,
  onUndo,
  onBack,
  onSave,
  ...props
}: IModal & {
  rows: TAccessDraftRow[]
  roles: TRoleDefinitionView[]
  accountEmail: string
  error: TAccessError | null
  isPending: boolean
  onUndo: (key: string) => void
  onBack: () => void
  onSave: () => void
}) {
  const changes = draftChanges(rows)
  const kept = rows.filter((row) => !changeKind(row))
  const counts = ['changed', 'added', 'removed']
    .map((kind) => {
      const count = changes.filter((row) => changeKind(row) === kind).length
      return count ? `${count} ${kind}` : null
    })
    .filter(Boolean)
    .join(' · ')
  const lookup = (id: string) => roles.find((role) => role.id === id)
  const title = (item: TDraftAssignment, row: TAccessDraftRow) =>
    lookup(item.roleId)?.title ||
    (row.current?.role_id === item.roleId && row.current.role?.title) ||
    item.roleId ||
    'Unknown role'
  return (
    <Modal
      {...props}
      size="lg"
      heading="Review access changes"
      footerActions={
        <Text variant="subtext" theme="neutral" className="max-sm:hidden">
          {counts}
        </Text>
      }
      secondaryActionTrigger={{
        children: 'Back to editing',
        disabled: isPending,
        onClick: onBack,
      }}
      primaryActionTrigger={{
        children: isPending ? 'Saving...' : 'Save changes',
        disabled: isPending,
        onClick: onSave,
        variant: 'primary',
      }}
    >
      <Text>
        Changes for <strong>{accountEmail}</strong>
      </Text>
      <FormErrorBanner
        error={accessError(error)}
        fallback="Unable to update access"
      />
      {changes.map((row) => {
        const before = row.current && fromBinding(row.current),
          after = row.next
        const scopeChanged =
          before &&
          after &&
          (before.scope.kind !== after.scope.kind ||
            before.scope.id !== after.scope.id)
        const scopeOnly = scopeChanged && before.roleId === after.roleId
        const heading = !before
          ? 'Add role'
          : !after
            ? 'Remove role'
            : scopeOnly
              ? 'Scope change'
              : scopeChanged
                ? 'Role and scope change'
                : 'Role change'
        const { risks, changes: permissions } = reviewPermissions(
          before && !scopeChanged && isAccessValid(row.current)
            ? lookup(before.roleId)
            : undefined,
          after ? lookup(after.roleId) : undefined
        )
        const scopeWarning =
          before && after && scopeChangeWarning(before.scope, after.scope)
        const side = (item: TDraftAssignment, label?: string) => (
          <div className="flex min-w-0 flex-col gap-1">
            {label ? (
              <Text variant="subtext" theme="neutral">
                {label}
              </Text>
            ) : null}
            {scopeOnly ? <ScopeText scope={item.scope} prominent /> : null}
            <Text
              variant={scopeOnly ? 'body' : 'h3'}
              weight={scopeOnly ? 'normal' : 'strong'}
              className="break-words"
            >
              {title(item, row)}
            </Text>
            {!scopeOnly ? (
              <ScopeText scope={item.scope} prominent={!!scopeChanged} />
            ) : null}
          </div>
        )
        return (
          <Card key={row.key} className="flex flex-col gap-3">
            <div className="flex items-center justify-between border-b pb-2">
              <Text weight="strong">{heading}</Text>
              <Button disabled={isPending} onClick={() => onUndo(row.key)}>
                Undo
              </Button>
            </div>
            {before && after ? (
              <div className="grid grid-cols-1 sm:grid-cols-[1fr_auto_1fr] sm:items-start gap-4">
                {side(before, 'Current')}
                <Icon
                  variant="ArrowRightIcon"
                  className="rotate-90 sm:rotate-0 sm:self-center"
                  size={20}
                />
                {side(after, 'After saving')}
              </div>
            ) : (
              side(after ?? before!)
            )}
            {permissions ? (
              <Expand
                id={`permissions-${row.key}`}
                isIconBeforeHeading
                heading={`View permission changes (${permissions.added.length} added, ${permissions.removed.length} removed)`}
              >
                <div className="flex flex-col gap-3 max-h-80 overflow-auto">
                  <Text variant="subtext" theme="neutral">
                    This compares the two roles. Other assignments may grant the
                    same permissions.
                  </Text>
                  {(['added', 'removed'] as const).map((kind) =>
                    permissions[kind].length ? (
                      <section key={kind}>
                        <Text weight="strong">
                          {kind === 'added' ? 'Added' : 'Removed'}
                        </Text>
                        <ul className="divide-y">
                          {permissions[kind].map((op) => (
                            <li
                              key={op.id}
                              className="flex flex-wrap items-baseline justify-between gap-x-4 py-1"
                            >
                              <Text>{op.title}</Text>
                              <Text
                                family="mono"
                                variant="subtext"
                                theme="neutral"
                                className="break-all"
                              >
                                {op.id}
                              </Text>
                            </li>
                          ))}
                        </ul>
                      </section>
                    ) : null
                  )}
                </div>
              </Expand>
            ) : null}
            <RoleCautions risks={risks} scopeWarning={scopeWarning} expanded />
            {!after ? (
              <Text variant="subtext" theme="neutral">
                {!isAccessValid(row.current)
                  ? 'This assignment grants no access. Removing it won’t revoke credentials.'
                  : before?.scope.kind === 'install'
                    ? 'Other roles on the org, app, or install may still grant deployment access.'
                    : 'Other roles may still grant access to the same resources.'}
              </Text>
            ) : null}
          </Card>
        )
      })}
      {kept.length ? (
        <Expand
          id="unchanged-roles"
          isIconBeforeHeading
          heading={`Unchanged roles (${kept.length})`}
        >
          <ul className="divide-y">
            {kept.map((row) => (
              <li key={row.key} className="flex flex-col py-2">
                <Text>{title(row.next!, row)}</Text>
                <ScopeText scope={row.next!.scope} />
              </li>
            ))}
          </ul>
        </Expand>
      ) : null}
    </Modal>
  )
}
