import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { TOTELLog, TWorkflowStep } from '@/types'
import { RUN_SCRIPT, type IScriptStep } from './run-script'
import {
  advanceRun,
  initRun,
  type IRunAttempt,
  toWorkflowSteps,
  visibleLogs,
  workflowStatusOf,
  type TRunAction,
} from './run-simulation'

export interface IUseSimulatedRun {
  tickMs?: number
  autoApprove?: boolean
  script?: IScriptStep[]
}

const GENERATE_TICKS = 3
const EAGER_TICKS = 5
const EAGER_STEPS = 5

export interface ISimulatedRun {
  steps: TWorkflowStep[]
  generating: boolean
  logs: Record<string, TOTELLog[]>
  attempts: Record<string, IRunAttempt[]>
  status: string
  isFinished: boolean
  approve: () => void
  deny: () => void
  retry: () => void
  skip: () => void
  restart: () => void
}

export const useSimulatedRun = ({
  tickMs = 800,
  autoApprove = false,
  script = RUN_SCRIPT,
}: IUseSimulatedRun = {}): ISimulatedRun => {
  const [state, setState] = useState(() => initRun(script, Date.now()))
  const [generated, setGenerated] = useState(0)
  const isFinished = state.phase === 'done' || state.phase === 'denied'
  const revealed =
    generated < GENERATE_TICKS
      ? 0
      : generated < GENERATE_TICKS + EAGER_TICKS
        ? EAGER_STEPS
        : script.length
  const autoApproveRef = useRef(autoApprove)
  autoApproveRef.current = autoApprove

  const dispatch = useCallback(
    (action: TRunAction) =>
      setState((current) => advanceRun(script, current, action)),
    [script]
  )

  useEffect(() => {
    if (isFinished) return
    const id = setInterval(() => setGenerated((count) => count + 1), tickMs)
    return () => clearInterval(id)
  }, [isFinished, tickMs])

  useEffect(() => {
    if (generated < GENERATE_TICKS) return
    if (generated === GENERATE_TICKS) setState(initRun(script, Date.now()))
    else
      dispatch({
        type: 'tick',
        now: Date.now(),
        autoApprove: autoApproveRef.current,
      })
  }, [dispatch, generated, script])

  const allSteps = useMemo(
    () => toWorkflowSteps(script, state),
    [script, state]
  )
  const steps = useMemo(() => allSteps.slice(0, revealed), [allSteps, revealed])
  const logs = useMemo(() => visibleLogs(script, state), [script, state])

  return {
    steps,
    generating: revealed < script.length,
    logs,
    attempts: state.attempts,
    status: workflowStatusOf(state.phase),
    isFinished,
    approve: () => dispatch({ type: 'approve', now: Date.now() }),
    deny: () => dispatch({ type: 'deny', now: Date.now() }),
    retry: () => dispatch({ type: 'retry', now: Date.now() }),
    skip: () => dispatch({ type: 'skip', now: Date.now() }),
    restart: () => {
      setGenerated(0)
      setState(initRun(script, Date.now()))
    },
  }
}
