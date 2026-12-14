import { useMutation, useQueryClient } from '@tanstack/react-query'
import { INSTALL_RECONCILE_QUERY_KEY } from '@/hooks/use-install-reconcile'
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

// Request IDs survive remounts so retrying after an uncertain failure reuses
// the same ID and the server returns the run it already started.
const requestIds = new Map<string, string>()

const requestKey = (installId: string, input: TStartInstallReconcileInput) =>
  [
    installId,
    input.stage,
    input.approveAll,
    !!input.restart,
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
      let requestId = requestIds.get(key)
      if (!requestId) {
        requestId = crypto.randomUUID()
        requestIds.set(key, requestId)
      }
      return startInstallReconcile({
        orgId: org.id,
        installId: install.id,
        body: {
          stage: input.stage,
          request_id: requestId,
          expected_app_config_id: input.target.app_config_id!,
          expected_inputs_id: input.target.inputs_id,
          ...(input.approveAll ? { approval_option: 'approve-all' } : {}),
          ...(input.restart ? { restart: true } : {}),
        },
      })
    },
    onSuccess: (_result, input) => {
      requestIds.delete(requestKey(install.id, input))
      for (const key of [
        INSTALL_RECONCILE_QUERY_KEY,
        'install-workflows',
        'install-active-workflows',
        'install-deployments',
      ]) {
        void queryClient.invalidateQueries({ queryKey: [key] })
      }
    },
    onError: (error: TAPIError, input) => {
      if (
        error?.status &&
        error.status >= 400 &&
        error.status < 500 &&
        error.status !== 408
      ) {
        requestIds.delete(requestKey(install.id, input))
      }
    },
  })
}
