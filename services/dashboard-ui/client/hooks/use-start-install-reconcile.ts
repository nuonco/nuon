import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  INSTALL_RECONCILE_QUERY_KEY,
  invalidateReconcile,
} from '@/hooks/use-install-reconcile'
import { mutationRequestIds } from './mutation-request-ids'
import { useInstall } from '@/hooks/use-install'
import { useOrg } from '@/hooks/use-org'
import { startInstallReconcile } from '@/lib'
import type { TAPIError, TInstallReconcile } from '@/types'

export type TStartInstallReconcileInput = {
  stage: number
  approveAll: boolean
  restart?: boolean
  target: TInstallReconcile
}

const requestIds = mutationRequestIds()

const requestKey = (installId: string, input: TStartInstallReconcileInput) =>
  [
    installId,
    input.stage,
    input.approveAll,
    !!input.restart,
    input.target.latest_run?.workflow_id,
    input.target.app_config_id,
    input.target.inputs_id ?? '',
  ].join(':')

export const useStartInstallReconcile = () => {
  const { org } = useOrg()
  const { install } = useInstall()
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (input: TStartInstallReconcileInput) => {
      const key = requestKey(install.id, input)
      const body = {
        stage: input.stage,
        request_id: requestIds.get(key),
        expected_app_config_id: input.target.app_config_id!,
        expected_inputs_id: input.target.inputs_id,
        ...(input.approveAll ? { approval_option: 'approve-all' } : {}),
      }
      const scope = { orgId: org.id, installId: install.id }
      if (!input.restart) return startInstallReconcile({ ...scope, body })
      const run = input.target.latest_run
      if (!run?.id || !run.workflow_id) throw new Error('No active cycle')
      return startInstallReconcile({
        ...scope,
        cycleId: run.id,
        body: { ...body, expected_workflow_id: run.workflow_id },
      })
    },
    onSuccess: (_result, input) => {
      requestIds.settle(requestKey(install.id, input))
      invalidateReconcile(queryClient, org.id, install.id)
    },
    onError: (error: TAPIError, input) => {
      if (error.status === 409)
        void queryClient.invalidateQueries({
          queryKey: [INSTALL_RECONCILE_QUERY_KEY, org.id, install.id],
        })
      requestIds.settle(requestKey(install.id, input), error)
    },
  })
}
