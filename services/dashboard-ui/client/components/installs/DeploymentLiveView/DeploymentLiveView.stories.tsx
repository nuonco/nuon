import type { TOTELLog, TWorkflowStep } from '@/types'
import { DeploymentLiveView } from './DeploymentLiveView'

export default { title: 'Features / Installs / Live view' }

const step = (
  id: string,
  name: string,
  status: string,
  finished = false
): TWorkflowStep =>
  ({
    id,
    name,
    finished,
    execution_type: 'system',
    status: { status },
    metadata: { component_name: 'acme-api' },
  }) as TWorkflowStep

const line = (id: string, body: string): TOTELLog =>
  ({
    id,
    timestamp: '2026-01-01T00:00:00Z',
    body,
    severity_number: 9,
    severity_text: 'Info',
    service_name: 'runner',
    scope_name: 'oteljob',
  }) as TOTELLog

const steps = [
  step('step-sync', 'Sync', 'success', true),
  step('step-plan', 'Plan stack', 'in-progress'),
]

const withDescription = (base: TWorkflowStep, description: string) =>
  ({
    ...base,
    status: { ...base.status, status_human_description: description },
  }) as TWorkflowStep

export const StepsWithoutLogs = () => (
  <DeploymentLiveView
    steps={[
      withDescription(
        step('step-state', 'Generate install state', 'success', true),
        'Install state generated.'
      ),
      step('step-plan', 'Plan stack', 'success', true),
      withDescription(
        step('step-check', 'Check install config', 'error', true),
        'Install config is missing a required input.'
      ),
      step('step-wait', 'Wait for approval window', 'pending'),
    ]}
    logs={{ 'step-plan': [line('log-4', 'Planning stack')] }}
  />
)

export const GeneratingSteps = () => (
  <DeploymentLiveView steps={[]} generating />
)

export const GeneratingMoreSteps = () => (
  <DeploymentLiveView
    steps={[
      step(
        'step-account',
        'Reprovision runner service account',
        'success',
        true
      ),
      step('step-stack', 'Generate install stack', 'in-progress'),
    ]}
    generating
  />
)

export const NoSteps = () => <DeploymentLiveView steps={[]} />

export const HistoricalAttempts = () => (
  <DeploymentLiveView
    readOnly
    steps={[
      {
        ...step('second', 'Update sandbox', 'success', true),
        started_at: '2026-01-01T00:05:00Z',
      },
    ]}
    attempts={{
      second: [
        {
          number: 1,
          startedAt: '2026-01-01T00:01:00Z',
          status: 'error',
          step: step('first', 'Update sandbox', 'error', true),
          logs: [line('1', 'No matching network found')],
        },
      ],
    }}
    logs={{ second: [line('2', 'Applied successfully')] }}
  />
)

export const Running = () => (
  <DeploymentLiveView
    steps={steps}
    logs={{
      'step-sync': [line('log-1', 'Synced acme-api config')],
      'step-plan': [
        line('log-2', 'Planning stack'),
        line('log-3', 'Refreshing state'),
      ],
    }}
  />
)

const approvalStep = (
  id: string,
  name: string,
  response: 'auto-approve' | 'approve',
  metadata?: Record<string, unknown>
) =>
  ({
    id,
    name,
    finished: true,
    execution_type: 'approval',
    approval: {
      id: `apr-${id}`,
      type: 'terraform_plan',
      response: { type: response },
    },
    status: { status: 'approved', metadata },
  }) as TWorkflowStep

export const AutoApprovedSteps = () => (
  <DeploymentLiveView
    steps={[
      step('step-plan', 'Plan stack', 'success', true),
      approvalStep('step-approve', 'Approve stack plan', 'auto-approve'),
      step('step-apply', 'Apply stack', 'in-progress'),
    ]}
  />
)

export const ApprovalOutcomes = () => (
  <DeploymentLiveView
    steps={[
      approvalStep('step-auto', 'Approve api plan', 'auto-approve'),
      approvalStep('step-policy', 'Approve worker plan', 'auto-approve', {
        check: 'policy-auto-approve',
        auto_approved: true,
      }),
      approvalStep('step-manual', 'Approve database plan', 'approve'),
    ]}
  />
)
