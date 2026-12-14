import { describe, expect, test } from 'bun:test'
import { inviteRoles } from '@/lib/fixtures/invite-roles'
import type { TAPIError, TRoleDefinitionView } from '@/types'
import {
  defaultInviteScopeId,
  defaultInviteScopeKind,
  inviteAssignments,
  inviteError,
  inviteRoleOptions,
  inviteScopeOptions,
} from './invite-bindings'

describe('invite bindings', () => {
  test('role options exclude workload roles and disable roles the caller cannot grant', () => {
    const options = inviteRoleOptions(inviteRoles)
    expect(options.map(({ value }) => value)).not.toContain('role-runner')
    const admin = options.find(({ value }) => value === 'role-org-admin')
    expect(admin?.disabled).toBe(true)
    expect(admin?.detail).toContain('org-wide')
    expect(
      options.find(({ value }) => value === 'role-app-editor')?.disabled
    ).toBe(false)
  })

  test('scope options follow the role and keep a stable org, app, install order', () => {
    const installEditor = inviteRoles.find(
      ({ id }) => id === 'role-install-editor'
    )
    expect(inviteScopeOptions(installEditor).map(({ value }) => value)).toEqual(
      ['org', 'app', 'install']
    )
    expect(inviteScopeOptions(undefined)).toEqual([])
  })

  test('the default scope is the broadest one the role supports', () => {
    const byId = (id: string) => inviteRoles.find((role) => role.id === id)
    expect(defaultInviteScopeKind(byId('role-org-editor'))).toBe('org')
    expect(defaultInviteScopeKind(byId('role-app-editor'))).toBe('org')
    const appOnly = {
      ...byId('role-install-editor'),
      assignment: { supported_scopes: ['install', 'app'] },
    } as TRoleDefinitionView
    expect(defaultInviteScopeKind(appOnly)).toBe('app')
    expect(defaultInviteScopeId('org', 'org-acme')).toBe('org-acme')
    expect(defaultInviteScopeId('app', 'org-acme')).toBe('*')
  })

  test('scoped bindings win over the legacy role type', () => {
    const [assignment] = inviteAssignments(
      {
        role_type: 'org_admin',
        bindings: [
          {
            role_id: 'role-install-editor',
            scope: { kind: 'install', id: '*' },
          },
        ],
      },
      inviteRoles
    )
    expect(assignment.title).toBe('Install Editor')
    expect(assignment.scope).toBe('All installs · current and future')
    expect(assignment.scopeId).toBeUndefined()
  })

  test('a specific app scope exposes its ID and a legacy invite reads as org-wide', () => {
    expect(
      inviteAssignments(
        {
          bindings: [
            {
              role_id: 'role-app-editor',
              scope: { kind: 'app', id: 'app-acme-api' },
            },
          ],
        },
        inviteRoles
      )[0]
    ).toMatchObject({
      title: 'App Editor',
      scope: 'App',
      scopeId: 'app-acme-api',
    })
    expect(
      inviteAssignments(
        { role_type: 'org_read_only' },
        inviteRoles,
        () => 'Read-only'
      )[0]
    ).toMatchObject({
      title: 'Read-only',
      scope: 'Org-wide',
    })
  })

  test('structured access errors get a readable heading and keep the description', () => {
    const error = {
      error: 'invalid_assignment',
      code: 'invalid_assignment',
      description: 'invalid role binding',
      user_error: true,
    } as TAPIError
    expect(inviteError(error)).toMatchObject({
      error: 'This role can’t be assigned at that scope',
      description: 'invalid role binding',
    })
    const plain = { error: 'Bad Gateway', description: '', user_error: true }
    expect(inviteError(plain)).toBe(plain)
  })
})
