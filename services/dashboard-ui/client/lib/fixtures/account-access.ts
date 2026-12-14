import type {
  TAccessBinding,
  TAccountAccess,
  TRoleDefinitionView,
} from '@/types'
import { inviteRoles } from './invite-roles'

const OPERATIONS: Record<string, string[]> = {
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

export const accessRoles = inviteRoles.map((role) => ({
  ...role,
  assignment: {
    ...role.assignment,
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
