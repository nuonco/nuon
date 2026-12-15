export type TTourStepRef = {
  stepIndex: number
  stepCount: number
  stepTarget?: string
}

export type TTourPlayerEvent =
  | ({ type: 'step_view' } & TTourStepRef)
  | ({ type: 'step_skip'; reason: 'target_missing' } & TTourStepRef)
  | ({ type: 'step_back' } & TTourStepRef)

export type TTourCloseMethod =
  | 'finish'
  | 'close_button'
  | 'escape'
  | 'no_steps_left'
  | 'route_change'

export type TTourSession = {
  startedAt: number
  isReplay: boolean
  shown: Set<number>
  skipped: Set<number>
  current?: TTourStepRef
}

export const startTourSession = (
  now: number,
  isReplay: boolean
): TTourSession => ({
  startedAt: now,
  isReplay,
  shown: new Set(),
  skipped: new Set(),
})

export const applyTourEvent = (
  session: TTourSession,
  event: TTourPlayerEvent
) => {
  const { type, ...step } = event
  if (type === 'step_view') {
    session.shown.add(step.stepIndex)
    session.current = step
  } else if (type === 'step_skip') {
    session.skipped.add(step.stepIndex)
  }
}

export const tourSessionProps = (session: TTourSession, now: number) => ({
  stepIndex: session.current?.stepIndex,
  stepCount: session.current?.stepCount,
  stepTarget: session.current?.stepTarget,
  stepsShown: session.shown.size,
  stepsSkipped: session.skipped.size,
  durationSeconds: Math.round((now - session.startedAt) / 1000),
})
