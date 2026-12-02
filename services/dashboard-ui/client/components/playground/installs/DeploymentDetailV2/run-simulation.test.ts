import { describe, expect, it } from 'bun:test'
import { RUN_SCRIPT } from './run-script'
import {
  advanceRun,
  initRun,
  toWorkflowSteps,
  visibleLogs,
  workflowStatusOf,
  type IRunState,
  type TRunAction,
} from './run-simulation'

type TTestAction =
  | { type: 'tick'; autoApprove?: boolean }
  | { type: 'approve' }
  | { type: 'deny' }
  | { type: 'retry' }
  | { type: 'skip' }

const run = (state: IRunState, action: TTestAction) =>
  advanceRun(RUN_SCRIPT, state, { now: 1_000, ...action } as TRunAction)

const tickUntil = (
  state: IRunState,
  done: (state: IRunState) => boolean,
  autoApprove = false
) => {
  let next = state
  for (let i = 0; i < 2_000 && !done(next); i++)
    next = run(next, { type: 'tick', autoApprove })
  return next
}

const SANDBOX_PLAN = 'run-sandbox-plan'
const BLOCKING_APPLY = 'run-acme_ingress-apply'
const RETRYING_APPLY = 'run-acme_worker-apply'
const LAST_STEP = 'run-action-smoke_test-post-deploy-component'

describe('advanceRun', () => {
  it('holds a step without logs for its ticks', () => {
    const start = initRun(RUN_SCRIPT, 0)
    const held = run(start, { type: 'tick' })
    expect(held.steps['run-runner-account'].status).toBe('in-progress')

    const next = tickUntil(
      start,
      (s) => s.steps['run-runner-account'].status === 'success'
    )
    expect(next.steps['run-generate-stack'].status).toBe('in-progress')
    expect(next.logs['run-runner-account']).toHaveLength(0)
  })

  it('pauses on the sandbox plan for approval', () => {
    const state = tickUntil(
      initRun(RUN_SCRIPT, 0),
      (s) => s.phase !== 'running'
    )

    expect(state.phase).toBe('awaiting')
    expect(state.steps[SANDBOX_PLAN].status).toBe('approval-awaiting')
    expect(state.steps['run-sandbox-apply'].status).toBe('pending')
    expect(run(state, { type: 'tick' })).toBe(state)
  })

  it('continues after approval and pauses again on the api plan', () => {
    const paused = tickUntil(
      initRun(RUN_SCRIPT, 0),
      (s) => s.phase !== 'running'
    )
    const approved = run(paused, { type: 'approve' })

    expect(approved.steps[SANDBOX_PLAN].status).toBe('success')
    expect(approved.steps['run-sandbox-apply'].status).toBe('in-progress')

    const second = tickUntil(approved, (s) => s.phase !== 'running')
    expect(second.steps['run-acme_api-plan'].status).toBe('approval-awaiting')
  })

  const blocked = () =>
    tickUntil(initRun(RUN_SCRIPT, 0), (s) => s.phase === 'blocked', true)

  it('blocks on a step that needs a manual retry or skip', () => {
    const state = blocked()

    expect(workflowStatusOf(state.phase)).toBe('failed-pending-retry')
    expect(state.steps[BLOCKING_APPLY].status).toBe('failed-pending-retry')
    expect(state.attempts[BLOCKING_APPLY]).toHaveLength(2)
    expect(run(state, { type: 'tick', autoApprove: true })).toBe(state)

    const step = toWorkflowSteps(RUN_SCRIPT, state).find(
      (item) => item.id === BLOCKING_APPLY
    )
    expect(step?.skippable).toBe(true)
    expect(step?.retryable).toBe(true)
  })

  it('continues past a manually skipped step', () => {
    const skipped = run(blocked(), { type: 'skip' })

    expect(skipped.steps[BLOCKING_APPLY].status).toBe('user-skipped')
    expect(skipped.steps[LAST_STEP].status).toBe('in-progress')

    const done = tickUntil(skipped, (s) => s.phase === 'done', true)
    expect(workflowStatusOf(done.phase)).toBe('success')
    expect(done.steps[LAST_STEP].status).toBe('success')
  })

  it('succeeds on a manual retry', () => {
    const retried = run(blocked(), { type: 'retry' })
    expect(retried.steps[BLOCKING_APPLY].attempt).toBe(4)

    const done = tickUntil(retried, (s) => s.phase === 'done', true)
    expect(done.steps[BLOCKING_APPLY].status).toBe('success')
    expect(done.attempts[BLOCKING_APPLY]).toHaveLength(3)
  })

  it('retries a failing step until it succeeds', () => {
    const failing = tickUntil(
      initRun(RUN_SCRIPT, 0),
      (s) => s.steps[RETRYING_APPLY].status === 'failed-pending-retry',
      true
    )
    expect(failing.steps[RETRYING_APPLY].attempt).toBe(1)

    const done = tickUntil(
      failing,
      (s) => s.steps[RETRYING_APPLY].status === 'success',
      true
    )
    expect(done.steps[RETRYING_APPLY].attempt).toBe(3)
    expect(done.attempts[RETRYING_APPLY].map((a) => a.status)).toEqual([
      'error',
      'error',
    ])
    expect(done.logs[RETRYING_APPLY].map((log) => log.body)).toContain(
      'release upgraded'
    )
  })

  it('stops the run when a plan is denied', () => {
    const paused = tickUntil(
      initRun(RUN_SCRIPT, 0),
      (s) => s.phase !== 'running'
    )
    const denied = run(paused, { type: 'deny' })

    expect(denied.phase).toBe('denied')
    expect(denied.steps[SANDBOX_PLAN].status).toBe('approval-denied')
    expect(denied.steps[BLOCKING_APPLY].status).toBe('not-attempted')
    expect(run(denied, { type: 'tick' })).toBe(denied)
  })
})

describe('toWorkflowSteps', () => {
  it('marks only completed approval steps as responded', () => {
    const paused = tickUntil(
      initRun(RUN_SCRIPT, 0),
      (s) => s.phase !== 'running'
    )
    const awaiting = toWorkflowSteps(RUN_SCRIPT, paused).find(
      (step) => step.id === SANDBOX_PLAN
    )
    expect(awaiting?.approval?.response).toBeUndefined()

    const approved = toWorkflowSteps(
      RUN_SCRIPT,
      run(paused, { type: 'approve' })
    ).find((step) => step.id === SANDBOX_PLAN)
    expect(approved?.approval?.response).toBeTruthy()
    expect(approved?.finished).toBe(true)
  })

  it('leaves the target type off steps that have not started', () => {
    const steps = toWorkflowSteps(RUN_SCRIPT, initRun(RUN_SCRIPT, 0))
    const pending = steps.find((step) => step.id === 'run-runner-healthy')
    expect(pending?.step_target_type).toBeUndefined()

    const started = toWorkflowSteps(
      RUN_SCRIPT,
      tickUntil(
        initRun(RUN_SCRIPT, 0),
        (s) => s.steps['run-runner-healthy'].status === 'in-progress'
      )
    ).find((step) => step.id === 'run-runner-healthy')
    expect(started?.step_target_type).toBe('runners')
    expect(started?.status?.status_human_description).toBe(
      'Waiting for the runner to report healthy'
    )
  })
})

describe('visibleLogs', () => {
  it('includes only started steps that write logs', () => {
    const paused = tickUntil(
      initRun(RUN_SCRIPT, 0),
      (s) => s.phase !== 'running'
    )
    expect(Object.keys(visibleLogs(RUN_SCRIPT, paused))).toEqual([SANDBOX_PLAN])
  })
})
