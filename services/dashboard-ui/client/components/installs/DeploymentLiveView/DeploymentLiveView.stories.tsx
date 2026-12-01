import type { TOTELLog, TWorkflowStep } from '@/types'
import { LiveView } from './LiveView'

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

export const Running = () => (
  <LiveView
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
