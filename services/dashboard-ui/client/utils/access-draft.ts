import type {
  TAPIError,
  TAccessAssignment,
  TAccessBinding,
  TAccountAccess,
  TResourceKind,
  TRoleAssignmentMetadata,
  TRoleDefinitionView,
} from '@/types'
import { isInvitableRole, inviteScopeOptions } from './invite-bindings'
import { formatWildcardScope } from './role-bindings'
import { humanize } from './string-utils'

export type TAccessScope = {
  kind: TResourceKind | ''
  id: string
  label?: string
}

export type TDraftAssignment = { roleId: string; scope: TAccessScope }

export type TAccessDraftRow = {
  key: string
  current?: TAccessBinding
  removedByOther?: TAccessBinding
  next: TDraftAssignment | null
}

export type TAccessChangeKind = 'added' | 'removed' | 'changed'

export const fromBinding = (binding: TAccessBinding): TDraftAssignment => ({
  roleId: binding?.role_id ?? '',
  scope: {
    kind: binding?.scope_kind ?? '',
    id: binding?.scope_id ?? '',
    label: binding?.scope_label,
  },
})

export const sameAssignment = (a: TDraftAssignment, b: TDraftAssignment) =>
  a.roleId === b.roleId &&
  a.scope.kind === b.scope.kind &&
  a.scope.id === b.scope.id

export const initialDraft = (access?: TAccountAccess): TAccessDraftRow[] =>
  (access?.bindings ?? []).map((binding) => ({
    key: binding?.id ?? '',
    current: binding,
    next: fromBinding(binding),
  }))

export function changeKind(row: TAccessDraftRow): TAccessChangeKind | null {
  if (!row.current) return row.next ? 'added' : null
  if (!row.next) return 'removed'
  return sameAssignment(fromBinding(row.current), row.next) ? null : 'changed'
}

export const draftChanges = (rows: TAccessDraftRow[]) =>
  rows.filter((row) => changeKind(row) !== null)

// The API retains an existing grant by role and scope, regardless of which
// draft row proposed it. Keep its ID and move any replacement to the other row.
export function reconcileDraft(rows: TAccessDraftRow[]) {
  const result = [...rows]
  for (const [index, row] of result.entries()) {
    if (!row.current) continue
    const original = fromBinding(row.current)
    const match = result.findIndex(
      (other) =>
        other !== row && other.next && sameAssignment(other.next, original)
    )
    if (match === -1) continue
    result[match] = {
      ...result[match],
      next: changeKind(row) ? row.next : null,
    }
    result[index] = { ...row, next: original }
  }
  return result.filter((row) => row.current || row.next)
}

export function draftRequest(rows: TAccessDraftRow[], catalogRevision: string) {
  const keys: string[] = []
  const bindings: TAccessAssignment[] = []
  for (const row of rows) {
    if (!row.next) continue
    keys.push(row.key)
    bindings.push(
      row.current && changeKind(row) === null
        ? { binding_id: row.current.id }
        : {
            role_id: row.next.roleId,
            scope: {
              kind: row.next.scope.kind || undefined,
              id: row.next.scope.id,
            },
          }
    )
  }
  return { body: { bindings, catalog_revision: catalogRevision }, keys }
}

export function rebaseDraft(
  rows: TAccessDraftRow[],
  latest?: TAccountAccess
): TAccessDraftRow[] {
  const byId = new Map(
    (latest?.bindings ?? []).map((binding) => [binding?.id ?? '', binding])
  )
  const seen = new Set<string>()
  const rebased: TAccessDraftRow[] = []
  for (const row of rows) {
    const kind = changeKind(row)
    const latestBinding = row.current
      ? byId.get(row.current.id ?? '')
      : undefined
    if (row.current && latestBinding) {
      seen.add(latestBinding.id ?? '')
      rebased.push({
        key: row.key,
        current: latestBinding,
        next:
          kind === null
            ? fromBinding(latestBinding)
            : row.next &&
                row.next.scope.kind === latestBinding.scope_kind &&
                row.next.scope.id === latestBinding.scope_id
              ? { ...row.next, scope: fromBinding(latestBinding).scope }
              : row.next,
      })
    } else if (row.next && kind !== null) {
      rebased.push({
        key: row.key,
        next: row.next,
        removedByOther: row.current ?? row.removedByOther,
      })
    }
  }
  for (const binding of latest?.bindings ?? []) {
    if (!seen.has(binding?.id ?? '')) {
      rebased.push({
        key: binding?.id ?? '',
        current: binding,
        next: fromBinding(binding),
      })
    }
  }
  return reconcileDraft(rebased)
}

export function scopeSummary(scope: TAccessScope) {
  if (!scope.kind) return { label: 'Scope unavailable' }
  if (scope.kind === 'org') return { label: 'Org-wide' }
  if (scope.id === '*') return { label: formatWildcardScope(scope.kind) }
  return {
    label: `${humanize(scope.kind)} · ${scope.label || 'Unknown'}`,
    id: scope.id,
  }
}

const isBroadScope = (scope: TAccessScope) =>
  scope.kind === 'org' || scope.id === '*'

export function scopeChangeWarning(from: TAccessScope, to: TAccessScope) {
  if (isBroadScope(from)) return
  if (isBroadScope(to)) return 'Wider scope.'
  if (from.kind === 'install' && to.kind === 'app')
    return 'This role will apply to all current and future installs of the selected app.'
}

const RISKS: [TRoleAssignmentMetadata['operations'][number], string][] = [
  ['org.delete', 'Can delete the org.'],
  ['org.member.role.update', 'Can change who has access.'],
  ['token.create', 'Can issue API credentials.'],
  ['app.config.write', 'Can change app configuration.'],
  ['install.execute', 'Can deploy and tear down infrastructure.'],
  ['install.administer', 'Can delete or forget install records.'],
  ['trigger.credentials.manage', 'Can manage trigger credentials.'],
]

export function roleRisks(role?: TRoleDefinitionView) {
  const metadata = role?.assignment
  const warnings = new Set<string>()
  for (const op of metadata?.permission_details?.operations ?? []) {
    for (const caution of op.cautions ?? []) {
      if (caution.description) warnings.add(caution.description)
    }
  }
  for (const [op, text] of RISKS) {
    if (
      metadata?.operations?.includes(op) &&
      !metadata.permission_details?.operations?.find((item) => item.id === op)
        ?.cautions?.length
    )
      warnings.add(text)
  }
  return [...warnings]
}

export const isAccessValid = (binding?: TAccessBinding) =>
  binding?.status === 'valid'

export function remainsEffective(
  rows: TAccessDraftRow[],
  access?: TAccountAccess
) {
  const before = [
    ...(access?.bindings ?? []),
    ...(access?.protected_bindings ?? []),
  ].some(isAccessValid)
  if (!before) return true
  return (
    (access?.protected_bindings ?? []).some(isAccessValid) ||
    rows.some(
      (row) =>
        row.next &&
        (changeKind(row) !== null || !row.current || isAccessValid(row.current))
    )
  )
}

export function draftProblem(
  rows: TAccessDraftRow[],
  access: TAccountAccess,
  roles: TRoleDefinitionView[]
) {
  if (!access?.manage?.allowed) return 'You can’t change this account’s access.'
  const changes = draftChanges(rows)
  if (!changes.length) return 'Add, edit or remove a role first.'
  if (!remainsEffective(rows, access)) return 'Keep at least one active role.'
  for (const row of changes) {
    if (row.removedByOther)
      return 'Resolve the removed assignment before reviewing.'
    const next = row.next
    if (!next) continue
    const role = roles.find((r) => r.id === next.roleId)
    if (
      !isInvitableRole(role) ||
      !role?.assignment?.eligible ||
      !inviteScopeOptions(role).some((o) => o.value === next.scope.kind)
    )
      return 'A proposed role or scope is no longer available. Edit or undo the change.'
    if (
      rows.some(
        (other) =>
          other !== row && other.next && sameAssignment(other.next, next)
      )
    )
      return 'This role is already assigned at that scope. Edit or undo the duplicate.'
  }
}

export const MANAGE_REASONS: Record<string, string> = {
  missing_management_permission: 'You need permission to change member access.',
  self_edit_forbidden:
    'You can\u2019t change your own access. Ask another admin.',
  resource_managed_account: 'Nuon manages this account\u2019s access.',
  service_account_org_mismatch: 'This service account belongs to another org.',
}

export type TAccessError = TAPIError & {
  code?: string
  binding_index?: number
  required_permission?: string
}

const ERROR_HEADINGS: Record<string, string> = {
  role_exceeds_caller_authority: 'You can\u2019t grant this role',
  role_not_assignable: 'This role can\u2019t be assigned here',
  invalid_assignment: 'This role can\u2019t be assigned at that scope',
  scope_not_found: 'That app or install isn\u2019t in this org',
  final_org_admin_required: 'Keep at least one org admin',
  effective_access_required: 'Keep at least one active role',
}

export const isAccessConflict = (error?: TAccessError | null) =>
  error?.code === 'access_changed' || error?.code === 'role_catalog_changed'

export function accessError(error: TAccessError | null): TAPIError | null {
  if (!error) return null
  const heading = error.code ? ERROR_HEADINGS[error.code] : undefined
  return heading ? { ...error, error: heading } : error
}
