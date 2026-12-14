import type {
  TAccessBinding,
  TAccountAccess,
  TRoleDefinitionView,
} from '@/types'
import { inviteRoles } from './invite-roles'

const OPERATIONS: Record<string, string[]> = {
  org_reader: ['org.inspect', 'app.inspect', 'install.inspect'],
  app_reader: ['app.inspect', 'install.inspect'],
  install_reader: ['install.inspect'],
  app_admin: ['app.config.write', 'install.execute', 'install.administer'],
  install_admin: ['install.execute', 'install.administer'],
  org_admin: [
    'org.delete',
    'org.member.role.update',
    'token.create',
    'install.execute',
  ],
  org_editor: [
    'app.config.write',
    'install.execute',
    'trigger.credentials.manage',
  ],
  app_editor: ['app.config.write', 'install.execute'],
  install_editor: ['install.execute'],
}

export const accessRoles = [
  ...inviteRoles,
  ...['app_reader', 'app_admin', 'install_reader', 'install_admin'].map(
    (key) => {
      const [family, level] = key.split('_')
      return {
        ...inviteRoles.find((r) => r.system_key === `${family}_editor`),
        id: `role-${family}-${level}`,
        system_key: key,
        title: `${family === 'app' ? 'App' : 'Install'} ${level === 'admin' ? 'Admin' : 'Reader'}`,
        description:
          level === 'admin'
            ? 'Manage install records, including deletion.'
            : 'Inspect resources and their configuration.',
      }
    }
  ),
].map((role) => ({
  ...role,
  assignment: {
    ...role.assignment,
    eligible: !role.workload_only,
    reason: 'eligible',
    catalog_revision: 'catalog-1',
    presentation: {
      grid: {
        row: role.system_key.split('_')[0],
        column: role.system_key.split('_')[1],
      },
    },
    permission_details: {
      operations: OPERATIONS[role.system_key]?.map((id) => ({
        id,
        title: id.replaceAll('.', ' '),
      })),
    },
    operations: OPERATIONS[role.system_key ?? ''] ?? [],
  },
})) as TRoleDefinitionView[]

const binding = (
  id: string,
  roleId: string,
  scope_kind: string,
  scope_id: string,
  scope_label?: string,
  status = 'valid'
): TAccessBinding =>
  ({
    id,
    org_id: 'org-acme',
    principal_id: 'acc-alex',
    role_id: roleId,
    role: accessRoles.find((role) => role.id === roleId),
    scope_kind,
    scope_id,
    scope_label,
    source: 'customer',
    status,
    editable: true,
  }) as TAccessBinding

export const accountAccess: TAccountAccess = {
  org_id: 'org-acme',
  account_id: 'acc-alex',
  catalog_revision: 'catalog-1',
  revision: 'rev-1',
  manage: { allowed: true },
  bindings: [
    binding('bind-org-reader', 'role-org-reader', 'org', 'org-acme', 'acme'),
    binding(
      'bind-app-editor',
      'role-app-editor',
      'app',
      'app-acme-api',
      'acme-api'
    ),
    binding(
      'bind-install-editor',
      'role-install-editor',
      'install',
      'inst-acme-api-prod',
      'production'
    ),
  ],
  protected_bindings: [],
}

export const inertBinding = binding(
  'bind-missing-install',
  'role-install-editor',
  'install',
  'inst-deleted',
  undefined,
  'missing_scope'
)
