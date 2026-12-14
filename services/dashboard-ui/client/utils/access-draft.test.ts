import { describe, expect, test } from 'bun:test'
import {
  accessRoles,
  accountAccess,
  inertBinding,
} from '@/lib/fixtures/account-access'
import type { TAccountAccess } from '@/types'
import {
  draftProblem,
  draftRequest,
  initialDraft,
  rebaseDraft,
  remainsEffective,
  type TAccessDraftRow,
} from './access-draft'

const [reader, editor, installEditor] = accountAccess.bindings!
const allApps = {
  roleId: 'role-app-editor',
  scope: { kind: 'app', id: '*' },
} as const

const edited = (): TAccessDraftRow[] =>
  initialDraft(accountAccess).map((row) =>
    row.key === editor.id
      ? { ...row, next: allApps }
      : row.key === installEditor.id
        ? { ...row, next: null }
        : row
  )

describe('draftRequest', () => {
  test('retains unchanged bindings by id, replaces edits and omits removals', () => {
    const rows: TAccessDraftRow[] = [
      ...edited(),
      {
        key: 'new-1',
        next: {
          roleId: 'role-install-editor',
          scope: { kind: 'install', id: '*' },
        },
      },
    ]
    expect(draftRequest(rows, 'catalog-1')).toEqual({
      body: {
        catalog_revision: 'catalog-1',
        bindings: [
          { binding_id: reader.id },
          { role_id: 'role-app-editor', scope: { kind: 'app', id: '*' } },
          {
            role_id: 'role-install-editor',
            scope: { kind: 'install', id: '*' },
          },
        ],
      },
      keys: [reader.id, editor.id, 'new-1'],
    })
  })
})

describe('rebaseDraft', () => {
  test('keeps the draft on top of another admin’s changes', () => {
    const added = {
      ...reader,
      id: 'bind-new',
      role_id: 'role-app-editor',
      scope_kind: 'app' as const,
      scope_id: 'app-acme-worker',
    }
    const latest: TAccountAccess = {
      ...accountAccess,
      revision: 'rev-2',
      bindings: [{ ...reader, scope_label: 'acme renamed' }, added],
    }
    const rebased = rebaseDraft(edited(), latest)
    expect(draftProblem(rebased, latest, accessRoles)).toContain(
      'removed assignment'
    )
    expect(rebased[1].removedByOther?.id).toBe(editor.id)
    delete rebased[1].removedByOther
    expect(draftProblem(rebased, latest, accessRoles)).toBeUndefined()
    expect(rebased.map((row) => [row.key, row.current?.id, row.next])).toEqual([
      [
        reader.id,
        reader.id,
        {
          roleId: reader.role_id,
          scope: { kind: 'org', id: 'org-acme', label: 'acme renamed' },
        },
      ],
      [editor.id, undefined, allApps],
      [
        'bind-new',
        'bind-new',
        {
          roleId: 'role-app-editor',
          scope: {
            kind: 'app',
            id: 'app-acme-worker',
            label: reader.scope_label,
          },
        },
      ],
    ])
    expect(draftRequest(rebased, 'catalog-1').body.bindings).toEqual([
      { binding_id: reader.id },
      { role_id: 'role-app-editor', scope: { kind: 'app', id: '*' } },
      { binding_id: 'bind-new' },
    ])
  })
})

describe('remainsEffective', () => {
  const access = { ...accountAccess, bindings: [reader, inertBinding] }

  test('rejects a draft that keeps only assignments granting no access', () => {
    const rows = initialDraft(access).map((row) =>
      row.key === reader.id ? { ...row, next: null } : row
    )
    expect(remainsEffective(rows, access)).toBe(false)
    expect(draftProblem(rows, access, accessRoles)).toContain('active role')
    expect(
      draftProblem(
        [...rows, { key: 'new', next: allApps }],
        access,
        accessRoles
      )
    ).toBeUndefined()
  })

  test('allows clearing an account that already had no effective access', () => {
    const inertOnly = { ...accountAccess, bindings: [inertBinding] }
    const rows = initialDraft(inertOnly).map((row) => ({ ...row, next: null }))
    expect(remainsEffective(rows, inertOnly)).toBe(true)
  })
})
