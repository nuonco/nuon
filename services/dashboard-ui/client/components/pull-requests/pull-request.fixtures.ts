import type { DiffSectionData } from '@/components/approvals/plan-diffs/app-config/AppConfigDiff'
import type { TInstallWorkflow, TPreviewSourcePR } from '@/types'

export const HEAD_SHA = 'a1b2c3d4e5f67890abcd1234567890abcdef12'
export const OLD_SHA = '9f2c1ab07d3e4f5a6b7c8d9e0f1a2b3c4d5e6f70'

export const source: TPreviewSourcePR = {
  pr_number: 128,
  title: 'Retry checkout when the payment provider times out',
  head_ref: 'feat/checkout-retries',
  head_sha: HEAD_SHA,
  url: 'https://github.com/acme/payments/pull/128',
  author: 'devon',
  is_draft: false,
  labels: [{ name: 'payments', color: '0e8a16' }],
  created_at: '2026-10-26T15:04:00Z',
}

export const branchConfig = {
  mode: 'plan-only' as const,
  install_id: 'inst-staging',
  install_name: 'staging',
}

const STEP_NAMES = [
  'fetch commit',
  'fetch app config',
  'building components and sandbox',
  'plan preview install',
] as const

export const BUILD_STEP = 2

export type TMockBuildStatus = 'queued' | 'building' | 'success' | 'skipped'

export const mockBuilds = (
  api: TMockBuildStatus,
  worker: TMockBuildStatus
) => [
  {
    component_id: 'cmp-api',
    component_name: 'api',
    component_type: 'external_image',
    status: api,
    change_reason: 'source_changed',
  },
  {
    component_id: 'cmp-worker',
    component_name: 'worker',
    component_type: 'helm_chart',
    status: worker,
    change_reason: 'config_changed',
  },
  {
    component_id: 'sandbox',
    component_type: 'sandbox',
    component_name: 'Sandbox',
    status: 'skipped',
    change_reason: 'no_changes',
  },
]

type TRunOptions = {
  id: string
  createdAt: string
  sha?: string
  active?: number
  failedAt?: number
  finished?: boolean
  description?: string
  builds?: ReturnType<typeof mockBuilds>
  queued?: boolean
  cancelled?: boolean
}

export const previewRun = ({
  id,
  createdAt,
  sha = HEAD_SHA,
  active = STEP_NAMES.length,
  failedAt,
  finished = false,
  description,
  builds = mockBuilds('success', 'success'),
  queued = false,
  cancelled = false,
}: TRunOptions): TInstallWorkflow => {
  const failed = failedAt !== undefined
  const status = cancelled
    ? 'cancelled'
    : failed
      ? 'error'
      : queued
        ? 'pending'
        : finished
          ? 'success'
          : 'building'
  return {
    id,
    created_at: createdAt,
    started_at: queued ? undefined : createdAt,
    finished: finished || failed || cancelled,
    execution_time: finished ? 94_000_000_000 : undefined,
    status: {
      status,
      status_human_description:
        description ??
        (failed ? 'One or more component builds failed.' : undefined),
    },
    steps: queued
      ? []
      : STEP_NAMES.map((name, index) => {
          const done = finished || (!failed && index < active)
          const isFailed = failed && index === failedAt
          return {
            id: `${id}-step-${index}`,
            name,
            idx: index,
            group_idx: index,
            finished: done || isFailed,
            status: {
              status: isFailed
                ? 'error'
                : done
                  ? 'success'
                  : !failed && index === active
                    ? 'building'
                    : 'pending',
              status_human_description: isFailed
                ? 'One or more component builds failed.'
                : undefined,
              metadata:
                index === BUILD_STEP && active >= BUILD_STEP
                  ? { builds }
                  : undefined,
            },
          }
        }),
    app_branch_runs: [
      {
        id: `brun-${id}`,
        pr_number: source.pr_number,
        created_at: createdAt,
        status,
        head_sha: sha,
        vcs_connection_commit: {
          sha,
          message: 'fix: retry checkout on provider timeout',
          author_name: 'devon',
          created_at: createdAt,
        },
        preview: {
          mode: 'plan-only',
          install_name: 'staging',
          resolved_preview_config: { mode: 'plan-only', install_name: 'staging' },
          branch_preview_config: { mode: 'plan-only', install_name: 'staging' },
        },
      },
    ],
  } as TInstallWorkflow
}

export const queuedRun = previewRun({
  id: 'wf-queued',
  createdAt: '2026-10-28T09:44:00Z',
  queued: true,
})

export const runningRun = previewRun({
  id: 'wf-running',
  createdAt: '2026-10-28T09:40:00Z',
  active: BUILD_STEP,
  description: 'building 2 components',
  builds: mockBuilds('success', 'building'),
})

export const outdatedRunningRun = previewRun({
  id: 'wf-outdated',
  createdAt: '2026-10-28T09:20:00Z',
  sha: OLD_SHA,
  active: 3,
  description: 'planning against staging',
})

export const succeededRun = previewRun({
  id: 'wf-succeeded',
  createdAt: '2026-10-27T18:12:00Z',
  finished: true,
})

export const failedRun = previewRun({
  id: 'wf-failed',
  createdAt: '2026-10-27T12:30:00Z',
  sha: OLD_SHA,
  failedAt: BUILD_STEP,
})

export const cancelledRun = previewRun({
  id: 'wf-cancelled',
  createdAt: '2026-10-26T16:00:00Z',
  sha: OLD_SHA,
  cancelled: true,
})

export const mockDiff: DiffSectionData[] = [
  {
    name: 'Components',
    sectionKey: 'components',
    grouped: true,
    additions: 0,
    removals: 0,
    changed: 2,
    fields: [],
    entities: [
      {
        name: 'api',
        op: 'change',
        componentType: 'external_image',
        fields: [
          { key: 'dockerfile', op: 'change', diff: "'Dockerfile' -> 'Dockerfile.retry'" },
        ],
      },
      {
        name: 'worker',
        op: 'change',
        componentType: 'helm_chart',
        fields: [
          { key: 'namespace', op: 'change', diff: "'payments' -> 'payments-retry'" },
          { key: 'chart_version', op: 'change', diff: "'2.3.0' -> '2.4.1'" },
        ],
      },
      ...['billing', 'ledger', 'notifier', 'scheduler', 'webhook-relay'].map(
        (name) => ({
          name,
          op: 'change' as const,
          componentType: 'terraform_module' as const,
          fields: [
            { key: 'timeout', op: 'change' as const, diff: "'5m' -> '10m'" },
            { key: 'retries', op: 'change' as const, diff: "'1' -> '3'" },
          ],
        })
      ),
    ],
  },
  {
    name: 'Install inputs',
    sectionKey: 'inputs',
    grouped: true,
    additions: 1,
    removals: 0,
    changed: 1,
    fields: [],
    entities: [
      {
        name: 'input.retry_budget',
        op: 'add',
        fields: [{ key: 'default', op: 'add', diff: `'' -> '"8"'` }],
      },
      {
        name: 'input.timeout_seconds',
        op: 'change',
        fields: [{ key: 'default', op: 'change', diff: `'"30"' -> '"45"'` }],
      },
    ],
  },
]

