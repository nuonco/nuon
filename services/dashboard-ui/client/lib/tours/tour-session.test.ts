import { describe, expect, test } from 'bun:test'
import {
  applyTourEvent,
  startTourSession,
  tourSessionProps,
} from './tour-session'

const step = (stepIndex: number) => ({
  stepIndex,
  stepCount: 4,
  stepTarget: `area.item-${stepIndex}`,
})

describe('tour session', () => {
  test('counts distinct shown and skipped steps', () => {
    const session = startTourSession(1_000, false)
    applyTourEvent(session, { type: 'step_view', ...step(0) })
    applyTourEvent(session, { type: 'step_view', ...step(1) })
    applyTourEvent(session, { type: 'step_back', ...step(1) })
    applyTourEvent(session, { type: 'step_view', ...step(0) })
    applyTourEvent(session, {
      type: 'step_skip',
      reason: 'target_missing',
      ...step(2),
    })

    const props = tourSessionProps(session, 8_400)
    expect(props.stepsShown).toBe(2)
    expect(props.stepsSkipped).toBe(1)
    expect(props.durationSeconds).toBe(7)
  })

  test('reports the last viewed step', () => {
    const session = startTourSession(0, true)
    applyTourEvent(session, { type: 'step_view', ...step(0) })
    applyTourEvent(session, { type: 'step_view', ...step(2) })

    expect(tourSessionProps(session, 0)).toMatchObject({
      stepIndex: 2,
      stepCount: 4,
      stepTarget: 'area.item-2',
    })
    expect(session.isReplay).toBe(true)
  })

  test('has no current step before any view', () => {
    const props = tourSessionProps(startTourSession(0, false), 0)
    expect(props.stepIndex).toBeUndefined()
    expect(props.stepsShown).toBe(0)
  })
})
