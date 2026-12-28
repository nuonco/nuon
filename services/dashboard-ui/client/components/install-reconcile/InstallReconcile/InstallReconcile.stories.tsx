export default {
  title: 'Features / Installs / Reconcile',
}

import { useState } from 'react'
import { ModalStory } from '@/components/__stories__/helpers'
import { Button } from '@/components/common/Button'
import { Timeline } from '@/components/common/Timeline'
import { LiveView } from '@/components/installs/DeploymentLiveView/LiveView'
import { SurfacesProvider } from '@/providers/surfaces-provider'
import { CycleChanges } from './CyclePanel'
import { CycleEvent } from './CycleEvent'
import type {
  TInstallReconcile,
  TInstallReconcileResource,
  TInstallReconcileRun,
  TSetFreezeBody,
} from '@/types'
import { FreezeList } from './ReconcileFreezes'
import { EnterReconcileModeModal } from './EnterReconcileModeModal'
import { FreezeModal } from './FreezeAction'
import { InstallReconcile } from './InstallReconcile'
import { ReconcileReview } from './ReconcileReview'
import { reconcileScope } from './reconcile-utils'
import { ExitReconcileModeModal } from './ExitReconcileModeModal'

const checkedAt = new Date(Date.now() - 4 * 60_000).toISOString()

export const CycleChangeSummary = () => (
  <SurfacesProvider>
    <div className="flex flex-col gap-6">
      <CycleChanges
        inputs={{
          previous: { values: { replicas: '2' } },
          revision: { values: { replicas: '5' } },
        }}
        deployHref={() => '#source-deploy'}
        run={{
          change_summary: {
            causes: [
              'inputs-change',
              'template-change',
              'upstream-output-change',
            ],
          },
          input_changes: { api: { replicas: { old: '1', new: '5' } } },
          output_changes: {
            api: {
              'components.db.outputs.host': {
                old: 'primary.example.com',
                new: 'replica.example.com',
                old_present: true,
                new_present: true,
                masked: false,
              },
              'components.db.outputs.port': {
                old: 5432,
                old_present: true,
                new_present: false,
                masked: false,
              },
            },
          },
          evidence: {
            freezes: [
              {
                freeze_id: 'cert',
                origin: 'certificate',
                reason: 'Waiting for rotation.',
                resources: { cert: 'certificate' },
              },
            ],
            resources: [
              {
                resource_name: 'api',
                resource_id: 'api',
                stage: 2,
                causes: [
                  'template-change',
                  'inputs-change',
                  'upstream-output-change',
                ],
                expected_build_id: 'build-api',
                input_names: ['replicas'],
                output_names: [
                  'components.db.outputs.host',
                  'components.db.outputs.port',
                ],
                output_deploy_ids: {
                  'components.db.outputs.host': 'deploy-db',
                  'components.db.outputs.port': 'deploy-db',
                },
              },
            ],
          },
        }}
      />
    </div>
  </SurfacesProvider>
)

const resource = (
  overrides: TInstallReconcileResource
): TInstallReconcileResource => ({
  kind: 'component',
  category: 'in-sync',
  needs_reconcile: false,
  drift_causes: [],
  hooks: [],
  state_checked_at: checkedAt,
  ...overrides,
})

const resources: TInstallReconcileResource[] = [
  resource({
    id: 'sandbox',
    name: 'sandbox',
    kind: 'sandbox',
    stage: 1,
    hooks: [{ name: 'backup-state', trigger: 'pre-reprovision-sandbox' }],
  }),
  resource({
    id: 'cert',
    name: 'certificate',
    stage: 2,
    category: 'changes-not-applied',
    needs_reconcile: true,
    drift_causes: ['template-change'],
  }),
  resource({ id: 'db', name: 'database', stage: 2 }),
  resource({
    id: 'api',
    name: 'api',
    stage: 3,
    category: 'state-drift-detected',
    needs_reconcile: true,
    drift_causes: ['template-change', 'inputs-change', 'state-drift'],
    hooks: [{ name: 'smoke-test', trigger: 'post-deploy-component' }],
  }),
  resource({
    id: 'img',
    name: 'img_api',
    kind: 'image',
    component_type: 'external_image',
    stage: 3,
  }),
  resource({
    id: 'act',
    name: 'action_curl',
    kind: 'image',
    component_type: 'external_image',
    stage: 2,
  }),
  resource({
    id: 'web',
    name: 'web',
    stage: 4,
    category: 'changes-not-applied',
    needs_reconcile: true,
    drift_causes: ['inputs-change', 'upstream-output-change'],
  }),
]

const branchRun = {
  run_id: 'abr123',
  sha: '4f9c2a1d7e',
  message: 'Raise api replica count',
}

const idle: TInstallReconcile = {
  app_config_id: 'acv123',
  inputs_id: 'inp456',
  branch_run: branchRun,
  stack: {
    id: 'stack',
    name: 'stack',
    kind: 'stack',
    category: 'changes-not-applied',
    applied_config_id: 'acv122',
    expected_config_id: 'acv123',
    drift_causes: ['template-change'],
    stack: { desired_version_status: 'awaiting-user-run' },
  },
  resources: [
    ...resources,
    {
      id: 'old-lb',
      kind: 'component',
      name: 'old_load_balancer',
      stage: 2,
      category: 'unknown',
      needs_reconcile: false,
      reason: "component is not part of the install's selected app config",
    },
  ],
}

const running: TInstallReconcile = {
  ...idle,
  latest_run: {
    active: true,
    status: 'in-progress',
    workflow_id: 'wfl789',
    created_at: checkedAt,
    stage: 1,
    branch_run: branchRun,
    inputs_id: 'inp456',
  },
  resources: resources.map((r) =>
    r.id === 'sandbox' || r.id === 'db'
      ? { ...r, phase: 'skipped' }
      : r.id === 'cert'
        ? { ...r, phase: 'reconciled', category: 'in-sync', drift_causes: [] }
        : r.id === 'api'
          ? { ...r, phase: 'awaiting-approval', phase_step_id: 'stp1' }
          : { ...r, phase: 'pending' }
  ),
}

const failed: TInstallReconcile = {
  ...running,
  latest_run: { ...running.latest_run, active: false, status: 'error' },
  resources: running.resources?.map((r) =>
    r.id === 'api' ? { ...r, phase: 'failed' } : r
  ),
}

const Frame = ({ children }: { children: React.ReactNode }) => (
  <div className="p-6 max-w-7xl">{children}</div>
)

export const Freeze = () => <FreezeDemo />
export const Freezes = () => <FreezeDemo list />

const FreezeDemo = ({ list = false }: { list?: boolean }) => {
  const [released, setReleased] = useState(false)
  const [past, setPast] = useState<NonNullable<TInstallReconcile['freezes']>>(
    []
  )
  const [freezes, setFreezes] = useState<
    NonNullable<TInstallReconcile['freezes']>
  >([
    {
      id: 'hold',
      resource_id: 'cert',
      resource_name: 'certificate',
      created_at: checkedAt,
      revisions: [
        {
          scope: 'resource',
          actor_id: 'operator',
          at: checkedAt,
          reason: 'Waiting for certificate rotation.',
        },
      ],
      scope: 'resource',
      created_by_id: 'operator',
      reason: 'Waiting for certificate rotation.',
    },
    ...(list
      ? [
          {
            id: 'migration',
            resource_id: 'db',
            resource_name: 'database',
            scope: 'both' as const,
            created_at: checkedAt,
            created_by_id: 'alex',
            reason: 'Migration requires two hours of downtime.',
            reminder: '2026-12-16',
            revisions: [
              {
                scope: 'resource',
                actor_id: 'alex',
                at: checkedAt,
                reason: 'Migration requires 30 minutes of downtime.',
              },
              {
                scope: 'both',
                actor_id: 'sam',
                at: new Date().toISOString(),
                reason: 'Migration requires two hours of downtime.',
                reminder: '2026-12-16',
              },
            ],
          },
        ]
      : []),
  ])
  const dependents: Record<string, string[]> = {
    stack: resources.map((r) => r.id!),
    sandbox: ['db', 'api', 'web'],
    cert: ['api', 'web'],
    db: ['api', 'web'],
    api: ['web'],
  }
  const data: TInstallReconcile = {
    ...idle,
    mode: 'continuous',
    freezes,
    resources: resources.map((r) => ({
      ...r,
      dependent_ids: dependents[r.id!],
      frozen_by: freezes
        .filter((h) =>
          h.resource_id === r.id
            ? h.scope !== 'dependents'
            : h.scope !== 'resource' &&
              dependents[h.resource_id!]?.includes(r.id!)
        )
        .map((h) => h.resource_id!),
      frozen_upstreams:
        r.id === 'api' &&
        freezes.some((h) => h.resource_id === 'cert' && h.scope === 'resource')
          ? ['certificate']
          : [],
    })),
  }
  const onFreeze = async ({
    scope,
    freeze_id,
    duration_minutes,
    expires_at,
    ...body
  }: TSetFreezeBody) => {
    const expiresAt = duration_minutes
      ? new Date(Date.now() + duration_minutes * 60000).toISOString()
      : expires_at
    const previous = freezes.find((h) => h.id === freeze_id)
    const rest = freezes.filter((h) => h.id !== freeze_id)
    const at = new Date().toISOString()
    if (scope === 'release') {
      setPast([
        { ...previous, released_at: at, released_by_id: 'operator' },
        ...past,
      ])
      setFreezes(rest)
    } else
      setFreezes([
        ...rest,
        {
          id: body.resource_id,
          resource_name:
            resources.find((r) => r.id === body.resource_id)?.name ?? 'stack',
          created_by_id: 'operator',
          created_at: at,
          ...previous,
          ...body,
          expires_at: expiresAt,
          scope,
          revisions: [
            ...(previous?.revisions ?? []),
            { ...body, expires_at: expiresAt, scope, actor_id: 'operator', at },
          ],
        },
      ])
  }
  return (
    <Frame>
      <SurfacesProvider>
        {list ? (
          <FreezeList
            data={data}
            onFreeze={onFreeze}
            past={past}
            released={released}
            onFilter={setReleased}
          />
        ) : (
          <InstallReconcile
            data={data}
            onFreeze={onFreeze}
            onReconcile={() => {}}
            onViewChanges={() => {}}
            onHistory={() => {}}
          />
        )}
      </SurfacesProvider>
    </Frame>
  )
}

export const Live = () => (
  <Frame>
    <InstallReconcile
      live
      renderWorkflow={() => (
        <LiveView
          generating
          steps={[
            {
              id: 'plan',
              name: 'Plan sandbox',
              status: { status: 'in-progress' },
            },
          ]}
          logs={{ plan: [] }}
        />
      )}
      onReconcile={() => {}}
      data={{
        ...running,
        mode: 'continuous',
        inputs_id: 'inp789',
        pending_changes: true,
        latest_run: {
          ...running.latest_run,
          follow_up: true,
          trigger: 'manual',
          app_config_id: running.app_config_id,
        },
      }}
      onHistory={() => {}}
      onViewInputs={() => {}}
      onOpenStep={() => {}}
    />
  </Frame>
)

export const RunsBehind = () => {
  const runs = [
    'Update stack permissions',
    'Add a stack role',
    'Upgrade the sandbox',
    'Renew the certificate',
  ].map((message, i) => ({
    run_id: `run-${i}`,
    workflow_id: `workflow-${i}`,
    branch_id: 'main',
    message,
    created_at: new Date(Date.now() - (i + 1) * 3600000).toISOString(),
    sha: `abc123${i}`,
    run_status: 'success',
  }))
  return (
    <SurfacesProvider>
      <Frame>
        <InstallReconcile
          data={{
            ...idle,
            stack: {
              ...idle.stack,
              newer_branch_runs: 2,
              pending_branch_runs: runs.slice(0, 2),
            },
            resources: resources.map((r) =>
              r.id === 'sandbox' || r.id === 'cert'
                ? {
                    ...r,
                    category: 'changes-not-applied',
                    drift_causes: ['template-change'],
                    needs_reconcile: true,
                    newer_branch_runs: 1,
                    pending_branch_runs: [runs[r.id === 'sandbox' ? 2 : 3]],
                  }
                : r
            ),
          }}
          onReconcile={() => {}}
          onViewChanges={() => {}}
        />
      </Frame>
    </SurfacesProvider>
  )
}

export const Default = () => (
  <Frame>
    <InstallReconcile
      data={idle}
      stackHref="#stack"
      branchRunHref="#run"
      onReconcile={() => {}}
      onViewChanges={() => {}}
      onViewInputs={() => {}}
    />
  </Frame>
)

export const ReviewOpen = () => (
  <Frame>
    <InstallReconcile
      data={idle}
      branchRunHref="#run"
      initialReviewStage={1}
      onReconcile={() => {}}
      onViewChanges={() => {}}
      onViewInputs={() => {}}
    />
  </Frame>
)

export const Running = () => (
  <Frame>
    <InstallReconcile
      data={running}
      branchRunHref="#run"
      deploymentHref="#deployment"
      onReconcile={() => {}}
      onOpenStep={() => {}}
      onViewChanges={() => {}}
      onViewInputs={() => {}}
    />
  </Frame>
)

export const WaitingForRetry = () => (
  <Frame>
    <InstallReconcile
      data={{
        ...running,
        mode: 'continuous',
        inputs_id: 'inp-new',
        pending_changes: true,
        latest_run: { ...running.latest_run, follow_up: true },
        resources: running.resources?.map((r) =>
          r.id === 'api'
            ? { ...r, phase: 'failed', failure_count: 2, step_name: 'Plan API' }
            : r
        ),
      }}
      onHistory={() => {}}
      onOpenStep={() => {}}
      onReconcile={() => {}}
    />
  </Frame>
)

export const Failed = () => (
  <Frame>
    <InstallReconcile
      data={failed}
      deploymentHref="#deployment"
      onReconcile={() => {}}
      onOpenStep={() => {}}
      onViewChanges={() => {}}
      onViewInputs={() => {}}
    />
  </Frame>
)

export const PendingSetup = () => (
  <Frame>
    <InstallReconcile
      data={{
        ...idle,
        stack: {
          id: 'stack',
          name: 'stack',
          kind: 'stack',
          category: 'changes-not-applied',
        },
      }}
    />
  </Frame>
)

export const InSync = () => (
  <Frame>
    <InstallReconcile
      data={{
        ...idle,
        stack: {
          id: 'stack',
          name: 'stack',
          kind: 'stack',
          category: 'in-sync',
        },
        resources: resources.map((r) => ({
          ...r,
          category: 'in-sync',
          needs_reconcile: false,
          drift_causes: [],
        })),
      }}
      onReconcile={() => {}}
    />
  </Frame>
)

export const Loading = () => (
  <Frame>
    <InstallReconcile loading />
  </Frame>
)

export const LoadError = () => (
  <Frame>
    <InstallReconcile
      error={{
        error: 'internal error',
        description: 'Unable to read resources.',
        user_error: false,
      }}
      onRetry={() => {}}
    />
  </Frame>
)

export const ReviewAll = () => (
  <div className="p-6 max-w-lg">
    <ReconcileReview
      stage={1}
      firstStage
      lastStage={4}
      resources={reconcileScope(resources, 1)}
      skipped={2}
      isPending={false}
      onClose={() => {}}
      onSubmit={() => {}}
    />
  </div>
)

export const ReviewFromStage = () => (
  <div className="p-6 max-w-lg">
    <ReconcileReview
      stage={3}
      firstStage={false}
      lastStage={4}
      resources={reconcileScope(resources, 3)}
      skipped={0}
      isPending={false}
      error={{
        status: 409,
        error: 'app config moved to acv999',
        description:
          "The install's desired app branch run changed. Review the Reconcile page again and restart.",
        user_error: true,
      }}
      onClose={() => {}}
      onSubmit={() => {}}
    />
  </div>
)

export const ManualMode = () => (
  <Frame>
    <InstallReconcile
      data={{
        mode: 'manual',
        app_config_id: 'acv1',
        inputs_id: 'inp01j9exampleinputs00001',
        resources,
      }}
      onSwitchMode={() => {}}
      onExitMode={() => {}}
      onReconcile={() => {}}
      onViewChanges={() => {}}
      onViewInputs={() => {}}
    />
  </Frame>
)

export const ContinuousMode = () => (
  <Frame>
    <InstallReconcile
      data={{
        mode: 'continuous',
        app_config_id: 'acv1',
        inputs_id: 'inp01j9exampleinputs00001',
        resources: resources.map((r, i) =>
          i === 1
            ? {
                ...r,
                keeps_drifting: true,
                keeps_drifting_reason:
                  'Reconciled for state drift 3 times in the last hour.',
              }
            : r
        ),
      }}
      onSwitchMode={() => {}}
      onExitMode={() => {}}
      onReconcile={() => {}}
      onViewChanges={() => {}}
      onViewInputs={() => {}}
    />
  </Frame>
)

export const EnterModeForm = () => (
  <ModalStory label="Enter reconcile mode">
    <EnterReconcileModeModal
      activeDeployments={[
        {
          workflow_id: 'wf-1',
          type: 'deploy_components',
          name: 'Deploy api',
          status: 'in-progress',
        },
        {
          workflow_id: 'wf-3',
          type: 'reprovision_sandbox',
          name: 'Reprovisioning sandbox',
          status: 'failed-pending-retry',
        },
      ]}
      exemptRunbooks={[
        {
          workflow_id: 'wf-2',
          type: 'runbook_run',
          name: 'Nightly backup',
          status: 'in-progress',
        },
      ]}
      onConfirm={() => {}}
    />
  </ModalStory>
)

export const ExitModeForm = () => (
  <ModalStory label="Exit reconcile mode">
    <ExitReconcileModeModal onConfirm={() => {}} />
  </ModalStory>
)

export const EnterModeQuiet = () => (
  <ModalStory label="Enter reconcile mode">
    <EnterReconcileModeModal
      exemptRunbooks={[
        {
          workflow_id: 'wf-action',
          type: 'runbook_run',
          name: 'Nightly backup',
          status: 'in-progress',
        },
      ]}
      onConfirm={() => {}}
    />
  </ModalStory>
)

export const EnterModeError = () => (
  <ModalStory label="Enter reconcile mode (error)">
    <EnterReconcileModeModal
      activeDeployments={[
        {
          workflow_id: 'wf-1',
          type: 'deploy_components',
          name: 'Deploy api',
          status: 'in-progress',
        },
      ]}
      error={{
        status: 409,
        error: 'active deployments still running',
        description:
          'Unable to cancel Deploy api. Force cancel or wait for the current step group to finish.',
        user_error: true,
      }}
      onConfirm={() => {}}
    />
  </ModalStory>
)

export const Draining = () => (
  <Frame>
    <InstallReconcile
      data={{
        ...idle,
        mode: 'manual',
        draining: true,
        active_deployments: [
          {
            workflow_id: 'wf-1',
            type: 'deploy_components',
            name: 'Deploy api',
            status: 'in-progress',
          },
        ],
      }}
      onSwitchMode={() => {}}
      onExitMode={() => {}}
      onForceCancelDrain={() => {}}
      onReconcile={() => {}}
      onViewChanges={() => {}}
      onViewInputs={() => {}}
    />
  </Frame>
)

export const RestartRequested = () => (
  <Frame>
    <InstallReconcile
      data={{
        ...running,
        mode: 'manual',
        latest_run: {
          ...running.latest_run,
          restart_stage: 3,
          status: 'in-progress',
        },
      }}
      onSwitchMode={() => {}}
      onExitMode={() => {}}
      onReconcile={() => {}}
      onOpenStep={() => {}}
      onViewChanges={() => {}}
      onViewInputs={() => {}}
      cancelAction={<Button>Cancel</Button>}
    />
  </Frame>
)

export const RetryBlockedByFreeze = () => (
  <Frame>
    <InstallReconcile
      data={{
        ...failed,
        mode: 'manual',
        retry_blocked_by_freeze: true,
        freezes: [
          {
            id: 'hold',
            resource_id: 'api',
            resource_name: 'api',
            created_at: checkedAt,
            created_by_id: 'operator',
            scope: 'resource',
            reason: 'Waiting on customer change window.',
          },
        ],
        resources: failed.resources?.map((r) =>
          r.id === 'api'
            ? { ...r, frozen_by: ['api'], phase: 'failed', failure_count: 1 }
            : r
        ),
      }}
      onFreeze={async () => {}}
      onSwitchMode={() => {}}
      onExitMode={() => {}}
      onReconcile={() => {}}
      onOpenStep={() => {}}
      onViewChanges={() => {}}
      onViewInputs={() => {}}
    />
  </Frame>
)

export const RefreshError = () => (
  <Frame>
    <InstallReconcile
      data={idle}
      error={{
        error: 'timeout',
        description: 'Reconcile refresh timed out.',
        user_error: false,
      }}
      onReconcile={() => {}}
      onViewChanges={() => {}}
      onViewInputs={() => {}}
    />
  </Frame>
)

export const EmptyResources = () => (
  <Frame>
    <InstallReconcile
      data={{
        mode: 'manual',
        app_config_id: 'acv1',
        inputs_id: 'inp01j9exampleinputs00001',
        branch_run: branchRun,
        resources: [],
        stack: {
          id: 'stack',
          name: 'stack',
          kind: 'stack',
          category: 'in-sync',
        },
      }}
      onSwitchMode={() => {}}
      onExitMode={() => {}}
      onReconcile={() => {}}
      onViewInputs={() => {}}
    />
  </Frame>
)

export const ModeOff = () => (
  <Frame>
    <InstallReconcile
      data={{
        ...idle,
        mode: 'off',
      }}
      onReconcile={() => {}}
      onViewChanges={() => {}}
      onViewInputs={() => {}}
    />
  </Frame>
)

const liveWorkflow = () => (
  <LiveView
    generating
    steps={[
      {
        id: 'plan',
        name: 'Plan api',
        status: { status: 'approval-awaiting' },
      },
    ]}
    logs={{ plan: [] }}
  />
)

export const LiveLoading = () => (
  <Frame>
    <InstallReconcile live loading />
  </Frame>
)

export const LiveError = () => (
  <Frame>
    <InstallReconcile
      live
      error={{
        error: 'internal error',
        description: 'Unable to load the active reconcile cycle.',
        user_error: false,
      }}
      onRetry={() => {}}
    />
  </Frame>
)

export const LiveIdle = () => (
  <Frame>
    <InstallReconcile
      live
      data={{
        ...idle,
        mode: 'manual',
        latest_run: {
          active: false,
          status: 'success',
          workflow_id: 'wfl789',
          created_at: checkedAt,
          finished_at: checkedAt,
          stage: 1,
          branch_run: branchRun,
        },
      }}
      deploymentHref="#deployment"
    />
  </Frame>
)

export const LiveHandoffFailed = () => (
  <Frame>
    <InstallReconcile
      live
      data={{
        ...idle,
        mode: 'continuous',
        latest_run: {
          active: false,
          status: 'error',
          handoff_failed: true,
          workflow_id: 'wfl789',
          created_at: checkedAt,
          finished_at: checkedAt,
          stage: 2,
          branch_run: branchRun,
        },
      }}
      deploymentHref="#deployment"
    />
  </Frame>
)

export const LiveRestarting = () => (
  <Frame>
    <InstallReconcile
      live
      data={{
        ...running,
        mode: 'continuous',
        latest_run: {
          ...running.latest_run,
          restart_stage: 2,
        },
        pending_changes: true,
        branch_run: {
          run_id: 'abr999',
          sha: 'aa11bb22cc',
          message: 'Pin worker image',
        },
      }}
      renderWorkflow={liveWorkflow}
      branchRunHref="#run"
      desiredHref="#desired"
      onViewInputs={() => {}}
      onCycleChanges={() => {}}
      onOpenStep={() => {}}
    />
  </Frame>
)

export const LiveAwaitingApproval = () => (
  <Frame>
    <InstallReconcile
      live
      data={{
        ...running,
        mode: 'manual',
        latest_run: {
          ...running.latest_run,
          status: 'pending_approval',
          workflows: [
            {
              workflow_id: 'wfl789',
              status: 'pending_approval',
              sequence: 1,
              name: 'Reconcile api',
            },
          ],
        },
        resources: running.resources?.map((r) =>
          r.id === 'api'
            ? {
                ...r,
                phase: 'awaiting-approval',
                phase_step_id: 'stp-approve',
              }
            : r
        ),
      }}
      renderWorkflow={liveWorkflow}
      branchRunHref="#run"
      onOpenStep={() => {}}
      onViewInputs={() => {}}
      onCycleChanges={() => {}}
      onReconcile={() => {}}
      cancelAction={<Button>Cancel reconcile</Button>}
    />
  </Frame>
)

export const LivePendingChanges = () => (
  <Frame>
    <InstallReconcile
      live
      data={{
        ...running,
        mode: 'manual',
        pending_changes: true,
        inputs_id: 'inp-newer',
        branch_run: {
          run_id: 'abr999',
          sha: 'aa11bb22cc',
          message: 'Raise worker count',
        },
        latest_run: {
          ...running.latest_run,
          app_config_id: 'acv122',
          inputs_id: 'inp456',
          follow_up: false,
          workflows: [
            {
              workflow_id: 'wfl789',
              status: 'in-progress',
              sequence: 1,
              name: 'Reconcile sandbox',
            },
          ],
        },
      }}
      renderWorkflow={liveWorkflow}
      branchRunHref="#run"
      desiredHref="#desired"
      onViewInputs={() => {}}
      onCycleChanges={() => {}}
      onReconcile={() => {}}
    />
  </Frame>
)

export const LiveDraining = () => (
  <Frame>
    <InstallReconcile
      live
      data={{
        ...idle,
        mode: 'manual',
        draining: true,
        latest_run: undefined,
      }}
    />
  </Frame>
)

export const ReviewWithFrozen = () => (
  <div className="p-6 max-w-lg">
    <ReconcileReview
      stage={2}
      firstStage={false}
      lastStage={4}
      resources={reconcileScope(resources, 2).map((r) =>
        r.id === 'api'
          ? { ...r, frozen_upstreams: ['certificate'] }
          : r.id === 'cert'
            ? { ...r, frozen_by: ['cert'] }
            : r
      )}
      frozen={[resources.find((r) => r.id === 'cert')!]}
      skipped={1}
      isPending={false}
      onClose={() => {}}
      onSubmit={() => {}}
    />
  </div>
)

export const ReviewRestart = () => (
  <div className="p-6 max-w-lg">
    <ReconcileReview
      stage={3}
      firstStage={false}
      lastStage={4}
      restart
      resources={reconcileScope(resources, 3)}
      skipped={0}
      isPending={false}
      onClose={() => {}}
      onSubmit={() => {}}
    />
  </div>
)

export const ReviewStarting = () => (
  <div className="p-6 max-w-lg">
    <ReconcileReview
      stage={1}
      firstStage
      lastStage={4}
      resources={reconcileScope(resources, 1)}
      skipped={2}
      isPending
      onClose={() => {}}
      onSubmit={() => {}}
    />
  </div>
)

const freezeResource = resources.find((r) => r.id === 'api')!
const freezeDependents: Record<string, string[]> = {
  api: ['web'],
  cert: ['api', 'web'],
  db: ['api', 'web'],
}
const freezeData: TInstallReconcile = {
  ...idle,
  mode: 'continuous',
  resources: resources.map((r) => ({
    ...r,
    dependent_ids: freezeDependents[r.id!] ?? [],
  })),
}

export const FreezeNew = () => (
  <ModalStory label="Freeze resource">
    <FreezeModal
      data={freezeData}
      resource={{ ...freezeResource, dependent_ids: ['web'] }}
      onFreeze={async () => {}}
    />
  </ModalStory>
)

export const FreezeManage = () => (
  <ModalStory label="Manage freeze">
    <FreezeModal
      data={{
        ...freezeData,
        freezes: [
          {
            id: 'api',
            resource_id: 'api',
            resource_name: 'api',
            created_at: checkedAt,
            created_by_id: 'operator',
            scope: 'both',
            reason: 'Waiting for the customer maintenance window.',
            reminder: '2026-12-20',
            revisions: [
              {
                scope: 'both',
                actor_id: 'operator',
                at: checkedAt,
                reason: 'Waiting for the customer maintenance window.',
                reminder: '2026-12-20',
              },
            ],
          },
        ],
        resources: freezeData.resources?.map((r) =>
          r.id === 'api' || r.id === 'web'
            ? { ...r, frozen_by: ['api'], dependent_ids: r.dependent_ids }
            : r
        ),
        latest_run: running.latest_run,
      }}
      resource={{ ...freezeResource, dependent_ids: ['web'] }}
      onFreeze={async () => {}}
    />
  </ModalStory>
)

export const FreezeStackDependents = () => (
  <ModalStory label="Freeze stack dependents">
    <FreezeModal
      data={freezeData}
      resource={{
        id: 'stack',
        name: 'stack',
        kind: 'stack',
        category: 'changes-not-applied',
        dependent_ids: resources.map((r) => r.id!),
      }}
      onFreeze={async () => {}}
    />
  </ModalStory>
)

const cycleRun = (
  overrides: TInstallReconcileRun = {}
): TInstallReconcileRun => ({
  id: 'cycle-1',
  active: false,
  status: 'success',
  created_at: checkedAt,
  finished_at: checkedAt,
  stage: 1,
  trigger: 'manual',
  actor_id: 'operator',
  branch_run: branchRun,
  app_config_id: 'acv123',
  inputs_id: 'inp456',
  ...overrides,
})

export const CycleChangesEmpty = () => (
  <SurfacesProvider>
    <div className="flex flex-col gap-6 p-6 max-w-3xl">
      <CycleChanges
        run={cycleRun({
          evidence: { resources: [], freezes: [], sources: [] },
          change_summary: { causes: [] },
        })}
      />
      <CycleChanges run={cycleRun({ evidence: undefined })} />
    </div>
  </SurfacesProvider>
)

export const CycleChangesStateDrift = () => (
  <SurfacesProvider>
    <div className="p-6 max-w-3xl">
      <CycleChanges
        run={cycleRun({
          change_summary: { causes: ['state-drift'] },
          evidence: {
            sources: [{ kind: 'drift-step', id: 'drift-scan-1' }],
            resources: [
              {
                resource_name: 'api',
                resource_id: 'api',
                stage: 3,
                causes: ['state-drift'],
                drift_check_id: 'drift-check-api',
              },
            ],
          },
        })}
      />
    </div>
  </SurfacesProvider>
)

export const CycleHistoryEvents = () => (
  <SurfacesProvider>
    <div className="p-6 max-w-3xl">
      <Timeline
        events={[
          cycleRun({
            id: 'cycle-success',
            status: 'success',
            trigger: 'manual',
            change_summary: {
              causes: ['inputs-change', 'template-change'],
            },
            workflows: [
              {
                workflow_id: 'wfl-1',
                status: 'success',
                sequence: 1,
                name: 'Reconcile install',
              },
            ],
          }),
          cycleRun({
            id: 'cycle-failed',
            status: 'error',
            trigger: 'continuous',
            stage: 3,
            created_at: new Date(Date.now() - 2 * 3600_000).toISOString(),
            change_summary: { causes: ['state-drift'] },
            attempts: [
              {
                workflow_id: 'wfl-2',
                step_id: 'stp-plan',
                name: 'Plan api',
                failed: true,
                failure_count: 2,
                failure: 'Plan generation timed out after 15 minutes.',
                created_at: checkedAt,
                status: 'error',
              },
            ],
            workflows: [
              {
                workflow_id: 'wfl-2',
                status: 'error',
                sequence: 1,
                name: 'Reconcile api',
              },
            ],
          }),
          cycleRun({
            id: 'cycle-active',
            active: true,
            status: 'in-progress',
            trigger: 'inputs',
            stage: 2,
            created_at: new Date(Date.now() - 10 * 60_000).toISOString(),
            finished_at: undefined,
            change_summary: { causes: ['inputs-change'] },
            workflows: [
              {
                workflow_id: 'wfl-3',
                status: 'in-progress',
                sequence: 1,
                name: 'Reconcile sandbox',
              },
              {
                workflow_id: 'wfl-4',
                status: 'pending',
                sequence: 2,
                name: 'Reconcile api',
              },
            ],
          }),
        ]}
        isLoading={false}
        pagination={{ offset: 0, limit: 10, hasNext: false }}
        getEventKey={(run) => run.id!}
        renderEvent={(run) => <CycleEvent run={run} />}
      />
    </div>
  </SurfacesProvider>
)
