import type { TAccount, TRoleBinding } from '@/types/ctl-api.types'
import { humanize } from './string-utils'

export type TRoleAssignment = {
  key: string
  title: string
  scope: string
  scopeId?: string
  // One-line scope for lists, such as "App" or "All installs". Lists leave IDs to detail views.
  summary: string
  readOnly: boolean
  // Lower ranks list first, so compact lists lead with the broadest access.
  rank: number
}

// Org Admin, then other org-wide roles, then every app or install, then one resource.
export function assignmentRank(
  systemKey?: string,
  kind?: string,
  id?: string
): number {
  if (kind === 'org') return systemKey === 'org_admin' ? 0 : 1
  return id === '*' ? 2 : 3
}

export const isReadOnlyBinding = (binding: TRoleBinding) =>
  binding?.source === 'system' || !!binding?.role?.workload_only

export function formatWildcardScope(kind: string): string {
  if (kind === 'org') return 'Org-wide'
  if (kind === 'app' || kind === 'install') {
    return `All ${kind}s · current and future`
  }
  return `${humanize(kind)} · All of this kind`
}

export function compactScope(kind?: string, id?: string): string {
  if (!kind) return 'Scope unavailable'
  if (kind === 'org') return 'Org-wide'
  if (id === '*') {
    return kind === 'app' || kind === 'install'
      ? `All ${kind}s`
      : `All ${humanize(kind).toLowerCase()}`
  }
  return humanize(kind)
}

export function roleAssignments(
  account: Pick<TAccount, 'role_bindings' | 'roles'>,
  roleTitle: (roleType: string) => string = humanize
): TRoleAssignment[] {
  // Prefer native assignments, including an empty list after revocation.
  // Older responses that omit bindings use the legacy role labels.
  if (account.role_bindings != null) {
    return account.role_bindings.map((binding, index) => {
      const kind = binding?.scope_kind
      const scopeId = binding?.scope_id
      return {
        key: binding?.id || `binding-${index}`,
        title: binding?.role?.title || binding?.role_id || 'Unknown role',
        scope: !kind
          ? 'Scope unavailable'
          : scopeId === '*'
            ? formatWildcardScope(kind)
            : humanize(kind),
        scopeId:
          scopeId === '*'
            ? kind === 'org'
              ? binding.org_id
              : undefined
            : scopeId,
        summary: compactScope(kind, scopeId),
        readOnly: isReadOnlyBinding(binding),
        rank: assignmentRank(binding?.role?.system_key, kind, scopeId),
      }
    })
  }

  return (account.roles ?? []).map((role, index) => ({
    key: role.id || `legacy-${index}`,
    title:
      role.title ||
      (role.role_type ? roleTitle(role.role_type) : 'Unknown role'),
    scope: 'Legacy role · Scope unavailable',
    summary: 'Legacy role',
    readOnly: false,
    rank: role.role_type === 'org_admin' ? 0 : 1,
  }))
}

export function orgPresetRole(
  account: Pick<TAccount, 'role_bindings' | 'roles'>
): string {
  if (account.role_bindings != null) {
    const presets = account.role_bindings.filter(
      (binding) =>
        binding?.scope_kind === 'org' &&
        !isReadOnlyBinding(binding) &&
        ['org_admin', 'org_reader'].includes(binding?.role?.system_key)
    )
    const key = presets.some(({ role }) => role?.system_key === 'org_admin')
      ? 'org_admin'
      : presets[0]?.role?.system_key
    return key === 'org_reader' ? 'org_read_only' : key || ''
  }
  return (
    account.roles?.find((role) => role.role_type?.startsWith('org_'))
      ?.role_type ||
    account.roles?.[0]?.role_type ||
    ''
  )
}

export function orgPresetChangeDisabled(
  account: Pick<TAccount, 'role_bindings'>
): boolean {
  const bindings = account.role_bindings ?? []
  return (
    bindings.some(
      (binding) =>
        binding?.scope_kind === 'org' &&
        isReadOnlyBinding(binding) &&
        ['org_admin', 'org_reader'].includes(binding?.role?.system_key)
    ) ||
    (bindings.length > 0 && bindings.every(isReadOnlyBinding))
  )
}
