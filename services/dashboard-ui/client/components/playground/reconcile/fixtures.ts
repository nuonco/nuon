import type { TInstallResourceSyncStatusOrigin } from '@/types'
import type { TConfigSourceFile } from '@/components/branches/ConfigChanges/config-changes'
import type { TInstall, TNavItem } from '@/types'

export const installBase = '/org-mock/installs/acme-production'

export const mockInstall = {
  id: 'inst-mock-001',
  org_id: 'org-mock-001',
  app_id: 'app-mock-001',
  app: { id: 'app-mock-001', name: 'acme' },
  app_branch: { id: 'brnch-mock-001', name: 'main' },
  name: 'acme-production',
  created_at: '2026-06-01T12:00:00Z',
  updated_at: '2026-11-15T12:00:00Z',
  cloud_platform: 'aws',
  aws_account: { region: 'us-west-2' },
  labels: { env: 'production' },
  runner_status: 'active',
  sandbox_status: 'active',
  composite_component_status: 'active',
  drifted_objects: [],
} as unknown as TInstall

// Mirrors NEW_INSTALL_NAV_LINKS from views/install/InstallLayout with the
// proposed Reconcile entry inserted, so the prototype can render the shell
// without importing the routed layout.
export const installNavLinks: TNavItem[] = [
  { path: '/', iconVariant: 'HouseSimpleIcon', text: 'Overview' },
  {
    path: '/deployments',
    iconVariant: 'ArrowsClockwiseIcon',
    text: 'Deployments',
  },
  { path: '/resources', iconVariant: 'CardsIcon', text: 'Resources' },
  { path: '/reconcile', iconVariant: 'GraphIcon', text: 'Reconcile' },
  { path: '/health', iconVariant: 'PulseIcon', text: 'Health' },
  {
    path: '/operations',
    iconVariant: 'TerminalWindowIcon',
    text: 'Operations',
  },
  { path: '/configuration', iconVariant: 'FadersIcon', text: 'Configuration' },
]

export const runs = {
  initial: { sha: 'a21b7c3', message: 'Initial database setup' },
  worker: { sha: 'b5d8e20', message: 'Add worker service' },
  desired: { sha: 'c9e4a12', message: 'Increase database capacity' },
  next: { sha: '8f13bc2', message: 'Increase database storage to 250 GB' },
} satisfies Record<string, NonNullable<TInstallResourceSyncStatusOrigin['run']>>

export const pinnedInputs = 14

const runOrder = ['initial', 'worker', 'desired'] as const

export const runsBehind = (resource: TResource) =>
  runOrder.length - 1 - runOrder.indexOf(resource.applied)

export type TResource = {
  id: string
  kind: 'Stack' | 'Sandbox' | 'Component'
  applied: (typeof runOrder)[number]
  appliedAt: string
  observation: string
  verified?: boolean
  labels?: string[]
  drift?: { expected: string; observed: string; checkedAt: string }
  inputs?: { before: string; after: string }
  outputs?: { before: string; after: string }
  file?: TConfigSourceFile
  lifecycle?: { pre: string[]; post: string[] }
}

export const resources: TResource[] = [
  {
    id: 'sandbox',
    kind: 'Sandbox',
    labels: ['platform'],
    applied: 'desired',
    appliedAt: '2026-12-01T09:00:00Z',
    verified: true,
    inputs: {
      before: 'availability_zones = 2\n',
      after: 'availability_zones = 3\n',
    },
    outputs: {
      before: 'stack.vpc_id = "vpc-acme-old"\n',
      after: 'stack.vpc_id = "vpc-acme-current"\n',
    },
    observation:
      'No drift found in the scan at 09:15 UTC. Not a continuous guarantee.',
  },
  {
    id: 'database',
    kind: 'Component',
    lifecycle: { pre: ['check-db-access'], post: ['verify-db-connection'] },
    labels: ['data', 'stateful'],
    applied: 'initial',
    appliedAt: '2026-09-01T12:00:00Z',
    verified: true,
    inputs: {
      before: 'backup_retention_days = 7\n',
      after: 'backup_retention_days = 14\n',
    },
    observation:
      'No drift found in the scan at 09:15 UTC. Desired template changes are still unapplied.',
    file: {
      path: 'components/database.toml',
      kind: 'app config',
      change: 'modified',
      before:
        'name = "database"\ntype = "terraform_module"\n\n[vars]\ninstance_class = "db.t3.medium"\nallocated_storage = "100"\n',
      after:
        'name = "database"\ntype = "terraform_module"\n\n[vars]\ninstance_class = "db.t3.large"\nallocated_storage = "200"\n',
    },
  },
  {
    id: 'cache',
    kind: 'Component',
    labels: ['data', 'stateful'],
    applied: 'worker',
    appliedAt: '2026-11-15T12:00:00Z',
    verified: true,
    observation:
      'No drift found at 09:15 UTC. Template and saved values match despite the older run.',
  },
  {
    id: 'api',
    kind: 'Component',
    lifecycle: { pre: ['check-api-dependencies'], post: ['verify-api-health'] },
    labels: ['app'],
    applied: 'worker',
    appliedAt: '2026-11-15T12:00:00Z',
    observation:
      'State drift detected in the scan at 09:15 UTC: 5 replicas observed; 2 expected from the applied deployment. The desired template separately requests 3.',
    drift: {
      expected: 'deployment.api.spec.replicas = 2\n',
      observed: 'deployment.api.spec.replicas = 5\n',
      checkedAt: '2026-12-01T09:15:00Z',
    },
    inputs: {
      before: 'request_timeout_seconds = 30\nlog_level = "info"\n',
      after: 'request_timeout_seconds = 60\nlog_level = "warn"\n',
    },
    outputs: {
      before:
        'database.endpoint = "db-old.internal"\nsandbox.namespace = "acme-v1"\n',
      after:
        'database.endpoint = "db-current.internal"\nsandbox.namespace = "acme-v2"\n',
    },
    file: {
      path: 'components/api.toml',
      kind: 'app config',
      change: 'modified',
      before: 'name = "api"\ntype = "helm_chart"\n\n[values]\nreplicas = "2"\n',
      after: 'name = "api"\ntype = "helm_chart"\n\n[values]\nreplicas = "3"\n',
    },
  },
  {
    id: 'worker',
    kind: 'Component',
    labels: ['app', 'batch'],
    applied: 'desired',
    appliedAt: '2026-12-01T09:00:00Z',
    drift: {
      expected: 'deployment.worker.spec.replicas = 2\n',
      observed: 'deployment.worker.spec.replicas = 0\n',
      checkedAt: '2026-12-01T09:15:00Z',
    },
    outputs: {
      before: 'database.endpoint = "db-old.internal"\n',
      after: 'database.endpoint = "db-current.internal"\n',
    },
    observation:
      'Desired run applied, but state drift detected at 09:15 UTC: 0 replicas observed; 2 expected from the applied deployment.',
  },
  {
    id: 'web',
    kind: 'Component',
    labels: ['app', 'edge'],
    applied: 'worker',
    appliedAt: '2026-11-15T12:00:00Z',
    observation: 'No recent drift scan. A deployment plan is still needed.',
    file: {
      path: 'components/web.toml',
      kind: 'app config',
      change: 'modified',
      before: 'name = "web"\ntype = "helm_chart"\n\n[values]\nreplicas = "2"\n',
      after: 'name = "web"\ntype = "helm_chart"\n\n[values]\nreplicas = "4"\n',
    },
  },
]

export const reconcilePlans: Partial<
  Record<string, { summary: string; before: string; after: string }>
> = {
  sandbox: {
    summary: 'Expand availability zones and consume current stack outputs.',
    before: 'availability_zones = 2\nstack.vpc_id = "vpc-acme-old"\n',
    after: 'availability_zones = 3\nstack.vpc_id = "vpc-acme-current"\n',
  },
  database: {
    summary: 'Increase database capacity and backup retention.',
    before:
      'instance_class = "db.t3.medium"\nallocated_storage = 100\nbackup_retention_days = 7\n',
    after:
      'instance_class = "db.t3.large"\nallocated_storage = 200\nbackup_retention_days = 14\n',
  },
  api: {
    summary:
      'Reconcile 5 observed replicas to 3 desired; update inputs and consumed outputs.',
    before: 'replicas = 5\nrequest_timeout_seconds = 30\nlog_level = "info"\n',
    after: 'replicas = 3\nrequest_timeout_seconds = 60\nlog_level = "warn"\n',
  },
  worker: {
    summary: 'Restore 2 replicas from 0 observed and refresh consumed outputs.',
    before: 'replicas = 0\n',
    after: 'replicas = 2\n',
  },
  web: {
    summary: 'Increase replicas to 4 and consume refreshed API outputs.',
    before: 'replicas = 2\n',
    after: 'replicas = 4\n',
  },
}

export const dependencies = [
  ['sandbox', 'database'],
  ['sandbox', 'cache'],
  ['sandbox', 'api'],
  ['database', 'api'],
  ['database', 'worker'],
  ['cache', 'api'],
  ['api', 'web'],
]

export const outputDependencies = [
  ['sandbox', 'api', 'namespace'],
  ['database', 'api', 'endpoint'],
  ['database', 'worker', 'endpoint'],
  ['api', 'web', 'service URL'],
]

export const existingDeployments = [
  { resource: 'api', operation: 'Deploy api', status: 'running' },
  {
    resource: 'worker',
    operation: 'Deploy worker',
    status: 'pending_approval',
  },
  {
    resource: 'web',
    operation: 'Runbook · Roll out web (deploys web)',
    status: 'queued',
  },
]

export const actionOnlyRunbooks = [
  {
    id: 'rotate-keys',
    operation: 'Runbook · Rotate API keys',
    status: 'running',
  },
]

export const scopeFor = (root: string) => {
  const included = new Set([root])
  const visit = (id: string) => {
    for (const [from, to] of dependencies) {
      if (from === id && !included.has(to)) {
        included.add(to)
        visit(to)
      }
    }
  }
  visit(root)
  return resources.filter(({ id }) => included.has(id))
}

export const policyDenials: Record<string, string> = {
  web: 'deny-public-ingress: the plan adds a public load balancer to web.',
}

export const keepsDrifting = {
  worker:
    'Reconciled 3 times in the last hour, and something outside Nuon changed it back each time.',
}
