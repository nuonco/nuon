import { api } from '@/lib/api'

export async function cancelWorkflow({
  orgId,
  workflowId,
}: {
  orgId: string
  workflowId: string
}) {
  return api<boolean>({
    abortTimeout: 60000,
    method: 'POST',
    orgId,
    path: `workflows/${workflowId}/cancel`,
  })
}
