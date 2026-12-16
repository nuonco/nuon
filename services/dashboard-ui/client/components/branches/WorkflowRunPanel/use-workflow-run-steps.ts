import { useEffect, useRef } from 'react'
import { useSearchParamState } from '@/hooks/use-search-param-state'
import { isActiveStepStatus } from '@/components/branches/shared/step-status'
import { scrollElementIntoView } from '@/utils/scroll'
import type { TInstallWorkflow, TInstallWorkflowStep } from '@/types'

const INTERNAL_STEP_NAMES = new Set([
  'check ignored changes',
  'setup preview',
  'preview install impact',
])

export const filterWorkflowPanelSteps = (steps: TInstallWorkflowStep[]) =>
  steps.filter(
    (step) =>
      step.owner_type !== 'components' &&
      step.execution_type !== 'hidden' &&
      !INTERNAL_STEP_NAMES.has(step.name)
  )

export const useWorkflowRunSteps = (run?: TInstallWorkflow) => {
  const [urlStepId, setUrlStepId] = useSearchParamState('step', {
    clearOnUnmount: true,
  })
  const stepDetailRef = useRef<HTMLDivElement>(null)
  const pendingScrollRef = useRef(false)

  const steps = filterWorkflowPanelSteps(run?.steps || [])
  const activeStep = steps.find((step) =>
    isActiveStepStatus(step.status?.status)
  )
  const urlStep = urlStepId
    ? (steps.find((s) => s.id === urlStepId) ?? null)
    : null
  const selectedStep = urlStep ?? activeStep ?? steps[0] ?? null
  const selectedStepId = selectedStep?.id ?? null

  useEffect(() => {
    if (pendingScrollRef.current) {
      scrollElementIntoView(stepDetailRef.current, { block: 'start' })
      pendingScrollRef.current = false
    }
  }, [selectedStepId])

  const onJumpToActive = () => {
    if (!activeStep) return
    if (selectedStepId === activeStep.id) {
      scrollElementIntoView(stepDetailRef.current, { block: 'start' })
      return
    }
    pendingScrollRef.current = true
    setUrlStepId(activeStep.id ?? null)
  }

  return {
    steps,
    activeStep,
    selectedStep,
    stepDetailRef,
    onSelectStep: (step?: TInstallWorkflowStep | null) =>
      setUrlStepId(step?.id ?? null),
    onJumpToActive,
  }
}
