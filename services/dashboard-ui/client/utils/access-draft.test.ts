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
  operationsByDomain,
  rebaseDraft,
  reconcileDraft,
  remainsEffective,
  reviewPermissions,
  risksByDomain,
  roleRisks,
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

describe('reconcileDraft', () => {
  test('re-adding a removed grant retains its binding and leaves nothing to save', () => {
    const original = initialDraft(accountAccess)
    const rows = reconcileDraft([
      { ...original[0], next: null },
      ...original.slice(1),
      { key: 'new', next: original[0].next },
    ])
    expect(rows).toEqual(original)
    expect(draftProblem(rows, accountAccess, accessRoles)).toBeDefined()
  })
})

describe('rebaseDraft', () => {
  test('keeps both scopes when the original grant is added back after an edit', () => {
    const [org, app, install] = initialDraft(accountAccess)
    const latest = { ...accountAccess, bindings: [reader, editor] }
    const rows = rebaseDraft(
      [org, { ...app, next: allApps }, install, { key: 'new', next: app.next }],
      latest
    )
    expect(draftRequest(rows, 'catalog-1').body.bindings).toEqual([
      { binding_id: reader.id },
      { binding_id: editor.id },
      { role_id: 'role-app-editor', scope: { kind: 'app', id: '*' } },
    ])
  })

  test('retains a replacement already granted by another admin', () => {
    const latest = {
      ...accountAccess,
      bindings: [
        reader,
        editor,
        { ...editor, id: 'concurrent', scope_id: '*' },
      ],
    }
    expect(
      draftRequest(rebaseDraft(edited(), latest), 'catalog-1').body.bindings
    ).toEqual([{ binding_id: reader.id }, { binding_id: 'concurrent' }])
  })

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

describe('role catalog presentation', () => {
  const admin = accessRoles.find((role) => role.system_key === 'org_admin')!
  const operations = admin.assignment.permission_details.operations
  const appEditor = accessRoles.find(
    (role) => role.system_key === 'app_editor'
  )!
  const appAdmin = accessRoles.find((role) => role.system_key === 'app_admin')!

  test('compares roles in both directions without repeating existing cautions', () => {
    const upgrade = reviewPermissions(appEditor, appAdmin)
    expect(upgrade.changes.added.map((op) => op.id)).toEqual([
      'install.administer',
    ])
    expect(upgrade.changes.removed).toEqual([])
    expect(upgrade.risks.map((r) => r.code)).toEqual([
      'install_record_deletion',
    ])
    const downgrade = reviewPermissions(appAdmin, appEditor)
    expect(downgrade.changes.removed).toEqual(upgrade.changes.added)
    expect(downgrade.risks).toEqual([])
  })

  test('keeps destination cautions without a comparable role or complete catalog', () => {
    const partial = {
      ...appEditor,
      assignment: {
        ...appEditor.assignment,
        permission_details: {
          operations:
            appEditor.assignment.permission_details.operations.slice(1),
        },
      },
    }
    for (const before of [undefined, partial]) {
      expect(reviewPermissions(before, appAdmin)).toEqual({
        changes: undefined,
        risks: roleRisks(appAdmin),
      })
    }
    expect(reviewPermissions(appAdmin, partial).changes).toBeUndefined()
  })

  test('shared cautions retain all source permissions', () => {
    const risks = roleRisks(admin).filter(
      (r) => r.code === 'configuration_authoring'
    )
    expect(risks.map((r) => r.sources.sort())).toEqual([
      ['action.config.write', 'app.config.write', 'runbook.config.write'],
    ])
    // Listed once, under the earliest domain any source belongs to.
    expect(risks[0].domain).toBe('apps')
  })

  test('keeps org deletion, admin grants and arbitrary execution visible before expansion', () => {
    const risks = roleRisks(admin)
    const preview = risksByDomain(risks, 3).flatMap((group) => group.risks)
    expect(preview.map((risk) => risk.code)).toEqual([
      'org_deletion',
      'admin_access',
      'adhoc_execution',
    ])
    expect(risksByDomain(risks).flatMap((group) => group.risks)).toHaveLength(
      risks.length
    )
  })

  test('groups remaining cautions by domain in catalog order', () => {
    const groups = risksByDomain([
      { code: 'a', description: 'A', sources: [], domain: 'organization' },
      { code: 'b', description: 'B', sources: [], domain: 'apps' },
      { code: 'c', description: 'C', sources: [] },
      { code: 'd', description: 'D', sources: [], domain: 'organization' },
    ])
    expect(groups.map((g) => [g.label, g.risks.map((r) => r.code)])).toEqual([
      ['Apps, components, and builds', ['b']],
      ['Org settings and onboarding', ['a', 'd']],
      [undefined, ['c']],
    ])
  })

  test('searches titles, IDs and descriptions without empty domains', () => {
    for (const query of [
      'READ infrastructure state',
      'terraform.read',
      'history of Terraform',
    ]) {
      const groups = operationsByDomain(operations, query)
      expect(
        groups.map((g) => [g.domain, g.operations.map((op) => op.id)])
      ).toEqual([['infrastructure', ['terraform.read']]])
    }
    expect(operationsByDomain(operations, 'no such permission')).toEqual([])
  })

  test('older catalogs stay flat and retain org administration warnings', () => {
    const legacy = operations.map(({ id, title }) => ({ id, title }))
    expect(
      operationsByDomain(legacy, 'Read infrastructure')[0].label
    ).toBeUndefined()
    expect(
      roleRisks({
        assignment: {
          operations: admin.assignment.operations,
          permission_details: { operations: legacy },
        },
      }).map((r) => r.code)
    ).toEqual(['org.delete', 'member.role.update'])
  })
})
