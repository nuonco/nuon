export default {
  title: 'Features / Installs / Reconcile',
}

import { useState } from 'react'
import { ModalStory } from '@/components/__stories__/helpers'
import { LiveView } from '@/components/installs/DeploymentLiveView/LiveView'
import { SurfacesProvider } from '@/providers/surfaces-provider'
import { CycleChanges } from './CyclePanel'
import type {
  TInstallReconcile,
  TInstallReconcileResource,
  TSetFreezeBody,
} from '@/types'
import { FreezeList } from './ReconcileFreezes'
import { EnterReconcileModeModal } from './EnterReconcileModeModal'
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
