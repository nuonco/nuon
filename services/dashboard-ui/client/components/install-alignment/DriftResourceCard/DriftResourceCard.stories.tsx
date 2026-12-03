export default {
  title: 'Features / Installs / Alignment / Drift resource card',
}

import {
  causeResources,
  manualOrigin,
  openDeploymentResource,
  stateDriftResource,
  unappliedResource,
} from '@/components/__fixtures__/install-alignment'
import type { TInstallResourceSyncStatusOrigin } from '@/types'
import { DriftResourceCard } from './DriftResourceCard'

const links = {
  originHref: (origin?: TInstallResourceSyncStatusOrigin) =>
    origin?.run
      ? `#run-${origin.run.run_id}`
      : `#workflow-${origin?.workflow_id}`,
  driftCheckHref: '#drift-check',
  historyHref: '#deploy-history',
  deploymentHref: '#deployment',
  nameHref: '#component',
  onResolve: () => {},
  onViewChanges: () => {},
  onViewPlan: () => {},
}

export const NoOpenDeployment = () => (
  <DriftResourceCard {...links} resource={unappliedResource()} />
)

export const InputChanges = () => (
  <DriftResourceCard
    {...links}
    onViewPlan={undefined}
    resource={unappliedResource({
      reason: 'Saved input changes haven’t been applied.',
      drift_causes: ['inputs-change'],
      inputs_state: 'changed',
      changed_inputs: {
        region: { old: 'us-east-1', new: 'eu-west-1' },
        api_key: { old: '********', new: '********' },
        extra_config: { old: 'enabled: true\nreplicas: 2', new: '' },
      },
    })}
  />
)

export const InputHistoryUnavailable = () => (
  <DriftResourceCard
    {...links}
    resource={unappliedResource({ drift_causes: [], inputs_state: 'unknown' })}
  />
)

export const UpstreamOutputChanges = () => (
  <DriftResourceCard
    {...links}
    onViewPlan={undefined}
    resource={unappliedResource({
      name: 'component-b',
      reason: 'Upstream outputs changed since this resource was last applied.',
      drift_causes: ['upstream-output-change'],
      outputs_state: 'changed',
      changed_outputs: {
        'components.component-a.outputs.endpoint': {
          old: 'https://old.example.com',
          new: 'https://api.example.com',
          old_present: true,
          new_present: true,
          masked: false,
        },
        'components.component-a.outputs.credentials': {
          old: 'user',
          new: 'app-user',
          old_present: true,
          new_present: true,
          masked: false,
        },
        'components.component-a.outputs.optional': {
          old: null,
          new: null,
          old_present: true,
          new_present: false,
          masked: false,
        },
        'sandbox.outputs.vpc.id': {
          old: 'vpc-0123',
          new: 'vpc-0456',
          old_present: true,
          new_present: true,
          masked: false,
        },
        'install_stack.outputs.region': {
          old: 'us-east-1',
          new: 'us-west-2',
          old_present: true,
          new_present: true,
          masked: false,
        },
      },
    })}
  />
)

export const OutputHistoryUnavailable = () => (
  <DriftResourceCard
    {...links}
    resource={unappliedResource({ drift_causes: [], outputs_state: 'unknown' })}
  />
)

export const CombinedChanges = () => (
  <DriftResourceCard
    {...links}
    resource={unappliedResource({
      drift_causes: [
        'template-change',
        'state-drift',
        'upstream-output-change',
        'inputs-change',
      ],
      inputs_state: 'changed',
      changed_inputs: { replicas: { old: '2', new: '3' } },
      outputs_state: 'changed',
      changed_outputs: {
        'components.database.outputs.endpoint': {
          old: 'old.example.com',
          new: 'db.example.com',
          old_present: true,
          new_present: true,
          masked: false,
        },
      },
    })}
  />
)

export const Resolving = () => (
  <DriftResourceCard {...links} resource={unappliedResource()} resolving />
)

export const ResolveError = () => (
  <DriftResourceCard
    {...links}
    resource={unappliedResource()}
    resolveError={{
      status: 409,
      user_error: true,
      error: 'Target changed',
      description: 'Input values changed. Reload Resources and try again.',
    }}
  />
)

export const LiveFromManualDeploy = () => (
  <DriftResourceCard
    {...links}
    resource={unappliedResource({ applied_by: manualOrigin })}
  />
)

export const OpenDeployment = () => (
  <DriftResourceCard {...links} resource={openDeploymentResource()} />
)

export const FirstImageSync = () => (
  <DriftResourceCard
    {...links}
    onViewPlan={undefined}
    resource={openDeploymentResource({
      kind: 'image',
      component_type: 'external_image',
      applied_build_id: undefined,
      applied_by: undefined,
      applied_deploy_at: undefined,
      plan: undefined,
      open_deployment: { id: 'wf-first-sync', status: 'in-progress' },
    })}
  />
)

export const SandboxAwaitingApproval = () => (
  <DriftResourceCard
    {...links}
    resource={openDeploymentResource({
      kind: 'sandbox',
      name: 'sandbox',
      component_id: undefined,
      component_type: undefined,
      open_deployment: {
        id: 'wf-sandbox',
        status: 'approval-awaiting',
        type: 'reprovision',
      },
    })}
  />
)

export const StateDriftDetected = () => (
  <DriftResourceCard
    {...links}
    resource={stateDriftResource({
      id: 'sbx-1',
      kind: 'sandbox',
      name: 'sandbox',
      component_id: undefined,
      component_type: undefined,
    })}
  />
)

const causeCard = (view: 'list' | 'grid') => {
  const Causes = () => (
    <div
      className={
        view === 'grid' ? 'grid md:grid-cols-2 gap-3' : 'flex flex-col divide-y'
      }
    >
      {causeResources().map((resource) => (
        <DriftResourceCard
          key={resource.id}
          {...links}
          view={view}
          resource={resource}
          driftCheckHref={resource.plan?.plan_only ? '#drift-check' : undefined}
          onViewPlan={resource.plan ? () => {} : undefined}
        />
      ))}
    </div>
  )
  return Causes
}

export const Causes = causeCard('list')
export const CausesGrid = causeCard('grid')

export const Grid = () => (
  <div className="grid md:grid-cols-2 gap-3">
    <DriftResourceCard {...links} view="grid" resource={unappliedResource()} />
    <DriftResourceCard
      {...links}
      view="grid"
      resource={openDeploymentResource({ id: 'ic-worker', name: 'worker' })}
    />
  </div>
)
