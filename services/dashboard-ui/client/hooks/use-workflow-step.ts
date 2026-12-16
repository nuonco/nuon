import { useRef } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useOrg } from '@/hooks/use-org'
import { getWorkflowStep } from '@/lib'
import type { TWorkflowStep } from '@/types'

const STEP_FINISHED_POLL_GRACE_MS = 2 * 60_000

export const workflowStepQuery = (
  orgId: string,
  workflowId: string,
  workflowStepId: string
) => ({
  queryKey: ['workflow-step', orgId, workflowId, workflowStepId],
  queryFn: () => getWorkflowStep({ orgId, workflowId, workflowStepId }),
})

export function useWorkflowStep(
  workflowId: string,
  stepId: string,
  pollInterval: number | false,
  initialData?: TWorkflowStep
) {
  const { org } = useOrg()
  const finishedAtRef = useRef<number | null>(null)
  return useQuery({
    ...workflowStepQuery(org?.id, workflowId, stepId),
    initialData,
    enabled: !!org?.id && !!workflowId && !!stepId,
    refetchInterval: (query) => {
      if (!pollInterval) return false
      if (query.state.data?.finished) {
        finishedAtRef.current ??= Date.now()
        return Date.now() - finishedAtRef.current > STEP_FINISHED_POLL_GRACE_MS
          ? false
          : 30_000
      }
      finishedAtRef.current = null
      return query.state.data?.step_target_type ? pollInterval : 1_500
    },
  })
}
