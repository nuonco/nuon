import type { TAWSMarketplaceChangeSet } from '@/types'

const now = Date.now()
const minutesAgo = (m: number) => new Date(now - m * 60_000).toISOString()

export const mockChangeSets: TAWSMarketplaceChangeSet[] = [
  {
    id: 'mcs1',
    change_set_id: '7p9t24t6lsy5o2d27el35yqcz',
    kind: 'quick_launch_template',
    status: 'applying',
    package_hash: '9c1f4e2ab7d04f6e8a1b',
    created_at: minutesAgo(4),
  },
  {
    id: 'mcs2',
    change_set_id: '8lc6mpw8gege4skyhhvuefhrl',
    kind: 'quick_launch_template',
    status: 'failed',
    package_hash: '3b7a90c1e4f2d8a6b5c3',
    failure_code: 'SCAN_ERROR',
    findings: [
      {
        code: 'SCAN_ERROR',
        message:
          'Write actions that support resource-level permissions must be scoped to specific resources or conditions.',
        logical_ids: ['Admin', 'WorkloadPermissionBoundary'],
      },
    ],
    created_at: minutesAgo(90),
    finished_at: minutesAgo(70),
  },
  {
    id: 'mcs3',
    change_set_id: '2v8h1k0q9w7x6c5z4b3n2m1lp',
    kind: 'container_version',
    status: 'succeeded',
    version: '1.4.2',
    created_at: minutesAgo(60 * 26),
    finished_at: minutesAgo(60 * 25),
  },
] as TAWSMarketplaceChangeSet[]
