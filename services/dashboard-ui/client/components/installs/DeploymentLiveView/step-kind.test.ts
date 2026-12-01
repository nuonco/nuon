import { expect, test } from 'bun:test'
import type { TWorkflowStep } from '@/types'
import { isExpandable, liveStepKind } from './step-kind'

const step = ({
  status,
  ...fields
}: Omit<Partial<TWorkflowStep>, 'status'> & { status?: string }) =>
  ({
    ...fields,
    status: { status: status ?? 'in-progress' },
  }) as TWorkflowStep

test.each([
  'install_deploys',
  'install_sandbox_runs',
  'install_action_workflow_runs',
  'install_workflow_steps',
])('%s steps stream logs', (target) => {
  expect(liveStepKind(step({ step_target_type: target }))).toBe('logs')
})

test.each([
  'install_stack_versions',
  'runners',
  'install_components',
  'app_branches',
])('%s steps show their details', (target) => {
  expect(liveStepKind(step({ step_target_type: target }))).toBe('details')
})

test('a step with its own log stream streams logs', () => {
  expect(
    liveStepKind(step({ log_stream: { id: 'log-1' } }))
  ).toBe('logs')
})

test('static logs win over the step target', () => {
  expect(
    liveStepKind(step({ step_target_type: 'install_stack_versions' }), true)
  ).toBe('logs')
})

test('system steps without a target only get a summary', () => {
  expect(liveStepKind(step({ execution_type: 'system' }))).toBe('summary')
})

test('summary steps only expand when they need attention', () => {
  expect(isExpandable('summary', step({ status: 'in-progress' }))).toBe(false)
  expect(isExpandable('summary', step({ status: 'success' }))).toBe(false)
  expect(isExpandable('summary', step({ status: 'failed-pending-retry' }))).toBe(
    true
  )
  expect(isExpandable('summary', step({ status: 'error' }))).toBe(true)
  expect(isExpandable('details', step({ status: 'success' }))).toBe(true)
})
