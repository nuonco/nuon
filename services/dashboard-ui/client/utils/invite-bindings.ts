import type {
  TAPIError,
  TOrgInvite,
  TOrgInviteBinding,
  TResourceKind,
  TRoleDefinitionView,
} from '@/types'
import {
  assignmentRank,
  compactScope,
  formatWildcardScope,
  type TRoleAssignment,
} from './role-bindings'
import { humanize } from './string-utils'

export type TInviteScopeKind = Extract<TResourceKind, 'org' | 'app' | 'install'>

const SCOPE_KINDS: TInviteScopeKind[] = ['org', 'app', 'install']

const SCOPE_LABELS: Record<TInviteScopeKind, string> = {
  org: 'Organization',
  app: 'App',
  install: 'Install',
}

const INELIGIBLE_REASONS: Record<string, string> = {
  insufficient_grant_authority: 'You can only grant roles you hold org-wide.',
  invalid_definition: 'This role definition is invalid.',
}

export const isInvitableRole = (role: TRoleDefinitionView) =>
  !!role?.managed && !!role?.system_key && !role?.workload_only

export function inviteRoleOptions(roles: TRoleDefinitionView[]) {
  return roles.filter(isInvitableRole).map((role) => {
    const eligible = !!role.assignment?.eligible
    return {
      value: role.id ?? '',
      label: role.title || humanize(role.system_key),
      description: role.description,
      detail: eligible
        ? undefined
        : (INELIGIBLE_REASONS[role.assignment?.reason ?? ''] ??
          'You can\u2019t grant this role.'),
      disabled: !eligible,
    }
  })
}

export const supportsScope = (
  role: TRoleDefinitionView | undefined,
  kind: TInviteScopeKind
) => (role?.assignment?.supported_scopes ?? role?.scopes ?? []).includes(kind)

export function inviteScopeOptions(role?: TRoleDefinitionView) {
  return SCOPE_KINDS.filter((kind) => supportsScope(role, kind)).map(
    (kind) => ({
      value: kind,
      label: SCOPE_LABELS[kind],
    })
  )
}

export const defaultInviteScopeKind = (
  role?: TRoleDefinitionView
): TInviteScopeKind => inviteScopeOptions(role)[0]?.value ?? 'org'

export const defaultInviteScopeId = (kind: TInviteScopeKind, orgId: string) =>
  kind === 'org' ? orgId : '*'

export function inviteBindingSummary(
  binding: TOrgInviteBinding,
  roles: TRoleDefinitionView[]
) {
  const role = roles.find((r) => r.id === binding?.role_id)
  const kind = binding?.scope?.kind
  const id = binding?.scope?.id
  return {
    title: role?.title || 'Unknown role',
    scope: !kind
      ? 'Scope unavailable'
      : kind === 'org'
        ? 'Org-wide'
        : id === '*'
          ? formatWildcardScope(kind)
          : (SCOPE_LABELS[kind as TInviteScopeKind] ?? humanize(kind)),
    scopeId: kind === 'org' || id === '*' ? undefined : id,
    summary: compactScope(kind, id),
    rank: assignmentRank(role?.system_key, kind, id),
  }
}

export function inviteAssignments(
  invite: Pick<TOrgInvite, 'bindings' | 'role_type'>,
  roles: TRoleDefinitionView[],
  roleTitle: (roleType: string) => string = humanize
): TRoleAssignment[] {
  if (invite?.bindings?.length) {
    return invite.bindings.map((binding, index) => ({
      key: `binding-${index}`,
      readOnly: false,
      ...inviteBindingSummary(binding, roles),
    }))
  }
  return invite?.role_type
    ? [
        {
          key: 'legacy',
          title: roleTitle(invite.role_type),
          scope: 'Org-wide',
          summary: 'Org-wide',
          readOnly: false,
          rank: invite.role_type === 'org_admin' ? 0 : 1,
        },
      ]
    : []
}

type TAccessError = TAPIError & { code?: string }

const ACCESS_ERROR_HEADINGS: Record<string, string> = {
  role_exceeds_caller_authority: 'You can\u2019t grant this role',
  role_not_assignable: 'This role can\u2019t be assigned to people',
  invalid_assignment: 'This role can\u2019t be assigned at that scope',
  scope_not_found: 'That app or install isn\u2019t in this org',
  invalid_invite: 'Invite is invalid',
}

export function inviteError(error: TAPIError | null): TAPIError | null {
  if (!error) return null
  const { code } = error as TAccessError
  const heading = code ? ACCESS_ERROR_HEADINGS[code] : undefined
  return heading ? { ...error, error: heading } : error
}
