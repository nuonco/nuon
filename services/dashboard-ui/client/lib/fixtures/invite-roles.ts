import type { TApp, TInstall, TRoleDefinitionView } from '@/types'

const role = (
  id: string,
  system_key: string,
  title: string,
  description: string,
  scopes: TRoleDefinitionView['scopes'],
  eligible = true
): TRoleDefinitionView =>
  ({
    id,
    org_id: 'org-acme',
    system_key,
    title,
    description,
    managed: true,
    workload_only: false,
    scopes,
    assignment: {
      eligible,
      reason: eligible ? 'eligible' : 'insufficient_grant_authority',
      supported_scopes: scopes,
    },
  }) as TRoleDefinitionView

export const inviteRoles: TRoleDefinitionView[] = [
  role(
    'role-org-reader',
    'org_reader',
    'Org Reader',
    'Read the org and its resources.',
    ['org']
  ),
  role(
    'role-org-editor',
    'org_editor',
    'Org Editor',
    'Operate apps and installs across the org.',
    ['org']
  ),
  role(
    'role-org-admin',
    'org_admin',
    'Org Admin',
    'Manage the org, its resources and access.',
    ['org'],
    false
  ),
  role(
    'role-app-editor',
    'app_editor',
    'App Editor',
    'Author app configuration, sync branches, build and deploy to the app\u2019s installs.',
    ['org', 'app']
  ),
  role(
    'role-install-editor',
    'install_editor',
    'Install Editor',
    'Configure and operate installs, including deploys and teardown.',
    ['org', 'app', 'install']
  ),
  {
    ...role('role-runner', 'runner', 'Runner', 'Workload identity.', [
      'runner',
    ]),
    workload_only: true,
  } as TRoleDefinitionView,
]

export const inviteApps = [
  { id: 'app-acme-api', name: 'acme-api' },
  { id: 'app-acme-worker', name: 'acme-worker' },
] as TApp[]

export const inviteInstalls = [
  {
    id: 'inst-acme-api-prod',
    name: 'production',
    app_id: inviteApps[0].id,
    app: inviteApps[0],
  },
  {
    id: 'inst-acme-worker-prod',
    name: 'production',
    app_id: inviteApps[1].id,
    app: inviteApps[1],
  },
] as TInstall[]
