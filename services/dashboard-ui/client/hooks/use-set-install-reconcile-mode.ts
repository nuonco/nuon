import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  INSTALL_RECONCILE_QUERY_KEY,
  invalidateReconcile,
} from '@/hooks/use-install-reconcile'
import { useInstall } from '@/hooks/use-install'
import { useOrg } from '@/hooks/use-org'
import { setInstallReconcileMode } from '@/lib'
import type {
  TAPIError,
  TInstallReconcile,
  TSetInstallReconcileModeBody,
} from '@/types'

export const useSetInstallReconcileMode = () => {
  const { org } = useOrg()
  const { install } = useInstall()
  const queryClient = useQueryClient()

  return useMutation<
    TInstallReconcile,
    TAPIError,
    TSetInstallReconcileModeBody
  >({
    mutationFn: (body) =>
      setInstallReconcileMode({
        orgId: org.id,
        installId: install.id,
        body,
      }),
    onSuccess: (updated) => {
      queryClient.setQueryData(
        [INSTALL_RECONCILE_QUERY_KEY, org?.id, install?.id],
        updated
      )
      invalidateReconcile(queryClient, org.id, install.id)
      void queryClient.invalidateQueries({
        queryKey: ['install', org.id, install.id],
      })
    },
  })
}
