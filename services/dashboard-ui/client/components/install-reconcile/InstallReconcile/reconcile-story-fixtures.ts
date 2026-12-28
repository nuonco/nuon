import type { DiffSectionData } from '@/components/approvals/plan-diffs/app-config/AppConfigDiff'
import type {
  TInstallDeploymentSummary,
  TInstallOverviewCommit,
  TInstallReconcileResource,
  TInstallReconcileRun,
  TInstallResourceSyncStatusResource,
} from '@/types'
import type {
  TResourceAttempt,
  TResourceAttemptEvent,
} from './ResourceAttempts'

export const hoursAgo = (hours: number) =>
  new Date(Date.now() - hours * 3600_000).toISOString()

export const branchRun = (
  overrides: TInstallOverviewCommit = {}
): TInstallOverviewCommit => ({
  run_id: 'abr-acme-1',
  sha: '4f9c2a1d7e',
  message: 'Raise api replica count',
  ...overrides,
})

export const HISTORY_RESOURCES = [
  { value: 'sandbox', label: 'sandbox' },
  { value: 'api', label: 'api' },
  { value: 'database', label: 'database' },
]

export const cycle = (
  overrides: TInstallReconcileRun = {}
): TInstallReconcileRun => ({
  id: 'cycle-acme-1',
  active: false,
  status: 'success',
  created_at: hoursAgo(6),
  finished_at: hoursAgo(5),
  stage: 1,
  trigger: 'manual',
  start_reason: 'operator-request',
  actor_id: 'operator',
  branch_run: branchRun(),
  app_config_id: 'acv-acme-1',
  inputs_id: 'inp-acme-1',
  change_summary: { causes: ['template-change'] },
  workflows: [
    {
      workflow_id: 'wfl-acme-1',
      status: 'success',
      sequence: 1,
      name: 'Reconcile install',
    },
  ],
  ...overrides,
})

export const workflowSummary = (
  overrides: Partial<TInstallDeploymentSummary> = {}
): TInstallDeploymentSummary => ({
  id: 'dep-acme-1',
  type: 'component_deploy',
  title: 'Deploy api',
  status: 'success',
  created_at: hoursAgo(8),
  finished: true,
  steps: [],
  ...overrides,
})

export const historyEvents = (): Array<
  TInstallReconcileRun | TInstallDeploymentSummary
> => [
  cycle({
    id: 'cycle-active',
    active: true,
    status: 'in-progress',
    created_at: hoursAgo(0.2),
    finished_at: undefined,
    trigger: 'continuous',
    start_reason: 'notification',
    drift_kind: 'inputs-change',
    stage: 2,
    change_summary: { causes: ['inputs-change'] },
    workflows: [
      {
        workflow_id: 'wfl-active-1',
        status: 'in-progress',
        sequence: 1,
        name: 'Reconcile sandbox',
      },
      {
        workflow_id: 'wfl-active-2',
        status: 'pending',
        sequence: 2,
        name: 'Reconcile api',
      },
    ],
  }),
  cycle({
    id: 'cycle-failed',
    status: 'error',
    created_at: hoursAgo(2),
    finished_at: hoursAgo(1.5),
    trigger: 'continuous',
    start_reason: 'notification',
    drift_kind: 'state-drift',
    stage: 3,
    change_summary: { causes: ['state-drift'] },
    attempts: [
      {
        workflow_id: 'wfl-failed-1',
        step_id: 'stp-plan-api',
        name: 'Plan api',
        failed: true,
        failure_count: 2,
        failure: 'Plan generation timed out after 15 minutes.',
        created_at: hoursAgo(1.6),
        status: 'error',
      },
    ],
    workflows: [
      {
        workflow_id: 'wfl-failed-1',
        status: 'error',
        sequence: 1,
        name: 'Reconcile api',
      },
    ],
  }),
  cycle({
    id: 'cycle-success',
    status: 'success',
    created_at: hoursAgo(6),
    finished_at: hoursAgo(5),
    change_summary: {
      causes: ['template-change', 'inputs-change'],
    },
  }),
  cycle({
    id: 'cycle-restart',
    status: 'success',
    created_at: hoursAgo(12),
    finished_at: hoursAgo(11),
    trigger: 'manual',
    start_reason: 'restart',
    stage: 3,
    predecessor: 'cycle-prior',
    change_summary: { causes: [] },
    branch_run: undefined,
  }),
  workflowSummary({
    id: 'dep-standalone',
    type: 'component_deploy',
    title: 'Deploy worker',
    status: 'success',
    created_at: hoursAgo(18),
  }),
]

export const cycleTriggerExamples = (): TInstallReconcileRun[] => [
  cycle({
    id: 'cycle-manual',
    start_reason: 'operator-request',
    trigger: 'manual',
    change_summary: { causes: ['template-change'] },
  }),
  cycle({
    id: 'cycle-inputs',
    created_at: hoursAgo(3),
    start_reason: 'notification',
    drift_kind: 'inputs-change',
    trigger: 'continuous',
    change_summary: {
      causes: ['inputs-change'],
      source_counts: { inputs: 3 },
      sources_truncated: true,
    },
    branch_run: undefined,
  }),
  cycle({
    id: 'cycle-unfreeze',
    created_at: hoursAgo(4),
    start_reason: 'notification',
    drift_kind: 'unfreeze',
    trigger: 'continuous',
    change_summary: { causes: ['template-change'] },
  }),
  cycle({
    id: 'cycle-follow-up',
    created_at: hoursAgo(5),
    start_reason: 'merged-follow-up',
    trigger: 'continuous',
    change_summary: { causes: ['upstream-output-change'] },
    branch_run: undefined,
  }),
  cycle({
    id: 'cycle-recheck',
    created_at: hoursAgo(7),
    start_reason: 'full-recheck',
    trigger: 'manual',
    change_summary: { causes: [] },
    branch_run: undefined,
  }),
]

export const apiResource = (
  overrides: TInstallReconcileResource = {}
): TInstallReconcileResource => ({
  id: 'api',
  name: 'api',
  kind: 'component',
  category: 'state-drift-detected',
  stage: 3,
  needs_reconcile: true,
  drift_causes: ['state-drift'],
  applied_deploy_at: hoursAgo(48),
  state_checked_at: hoursAgo(1),
  failure_count: 2,
  ...overrides,
})

export const stackResource = (
  overrides: TInstallResourceSyncStatusResource = {}
): TInstallResourceSyncStatusResource => ({
  id: 'stack',
  name: 'stack',
  kind: 'stack',
  category: 'changes-not-applied',
  applied_config_id: 'acv-acme-prev',
  expected_config_id: 'acv-acme-1',
  drift_causes: ['template-change'],
  stack: { desired_version_status: 'awaiting-user-run' },
  ...overrides,
})

const attempt = (
  overrides: Partial<TResourceAttempt> &
    Pick<TResourceAttempt, 'step_id' | 'run'>
): TResourceAttempt => ({
  workflow_id: 'wfl-attempt-1',
  name: 'Plan api',
  status: 'success',
  failed: false,
  created_at: hoursAgo(2),
  group_idx: 1,
  group_retry_idx: 0,
  resource_id: 'api',
  ...overrides,
})

const attemptRun = (
  overrides: TInstallReconcileRun = {}
): TInstallReconcileRun =>
  cycle({
    id: 'cycle-attempt-source',
    status: 'error',
    branch_run: branchRun({
      message: 'Tune worker concurrency\n\nKeep api replicas at 3.',
    }),
    ...overrides,
  })

export const attemptEvents = (): TResourceAttemptEvent[] => {
  const failedRun = attemptRun({ id: 'cycle-attempt-failed', status: 'error' })
  const okRun = attemptRun({
    id: 'cycle-attempt-ok',
    status: 'success',
    created_at: hoursAgo(10),
    finished_at: hoursAgo(9),
  })
  const failed = attempt({
    step_id: 'stp-plan-failed',
    run: failedRun,
    failed: true,
    status: 'error',
    failure_count: 3,
    failure: 'Plan generation timed out after 15 minutes.',
    created_at: hoursAgo(1.5),
  })
  const retries: TResourceAttempt[] = [
    attempt({
      step_id: 'stp-plan-retry-1',
      run: failedRun,
      automatic: true,
      failed: true,
      status: 'error',
      failure: 'Temporary runner disconnect.',
      created_at: hoursAgo(1.8),
    }),
    attempt({
      step_id: 'stp-plan-retry-2',
      run: failedRun,
      automatic: true,
      failed: true,
      status: 'error',
      failure: 'Temporary runner disconnect.',
      created_at: hoursAgo(2),
    }),
  ]
  return [
    { ...failed, retries },
    {
      ...attempt({
        step_id: 'stp-apply-ok',
        run: okRun,
        name: 'Apply api',
        status: 'success',
        created_at: hoursAgo(9.5),
      }),
      retries: [],
    },
  ]
}

export const longFailureEvent = (): TResourceAttemptEvent => {
  const run = attemptRun({ id: 'cycle-long-failure' })
  return {
    ...attempt({
      step_id: 'stp-long-failure',
      run,
      name: 'Apply api',
      failed: true,
      status: 'error',
      failure: [
        'job did not finish successfully:',
        'Error: deleting ENIs using Security Group (sg-acme0000000000001):',
        'operation error EC2: DescribeNetworkInterfaces, https response error StatusCode: 400',
        'api error UnauthorizedOperation: User: arn:aws:sts::000000000000:assumed-role/acme-runner-role/component-deploy-dplacme0001',
        'is not authorized to perform: ec2:DescribeNetworkInterfaces on resource: arn:aws:ec2:us-east-1:000000000000:network-interface/*',
        'because no identity-based policy allows the ec2:DescribeNetworkInterfaces action',
        'Apply exited with status 1 after 14m32s. Runner kept the workspace lock until cleanup finished.',
      ].join('\n'),
      created_at: hoursAgo(1),
    }),
    retries: [],
  }
}

export const stackDiffSections = (): DiffSectionData[] => [
  {
    name: 'Permissions',
    sectionKey: 'permissions',
    additions: 1,
    removals: 0,
    changed: 1,
    grouped: true,
    fields: [],
    entities: [
      {
        name: 'runner',
        op: 'change',
        fields: [
          {
            key: 'policies',
            op: 'add',
            diff: "'s3:GetObject'",
          },
          {
            key: 'role_name',
            op: 'change',
            diff: "'acme-runner' -> 'acme-runner-v2'",
          },
        ],
      },
    ],
  },
  {
    name: 'Runner',
    sectionKey: 'runner',
    additions: 0,
    removals: 0,
    changed: 1,
    grouped: true,
    fields: [
      {
        key: 'instance_type',
        op: 'change',
        diff: "'t3.medium' -> 't3.large'",
      },
    ],
    entities: [],
  },
]
