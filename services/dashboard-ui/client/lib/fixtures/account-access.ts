import type {
  TAccessBinding,
  TAccountAccess,
  TRoleDefinitionView,
} from '@/types'
import catalog from './role-catalog.json'

type TOperation = {
  title: string
  description?: string
  domain?: string
  cautions?: { code: string; description: string }[]
}
const operations = catalog.operations as Record<string, TOperation>

// Standard roles from a local ctl-api catalog, so stories show real permission counts and copy.
export const accessRoles = catalog.roles.map((role) => {
  const [family, level] = role.system_key.split('_')
  return {
    id: `role-${family}-${level}`,
    org_id: 'org-acme',
    system_key: role.system_key,
    title: role.title,
    description: role.description,
    managed: true,
    workload_only: false,
    scopes: role.scopes,
    assignment: {
      eligible: true,
      reason: 'eligible',
      catalog_revision: 'catalog-1',
      supported_scopes: role.scopes,
      presentation: {
        grid: role.grid,
        summary: role.summary,
        exclusions: role.exclusions,
      },
      operations: role.operations,
      permission_details: {
        operations: role.operations.map((id) => ({ id, ...operations[id] })),
      },
    },
  }
}) as TRoleDefinitionView[]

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
