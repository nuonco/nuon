import { useQuery } from '@tanstack/react-query'
import { useInstall } from '@/hooks/use-install'
import { useOrg } from '@/hooks/use-org'
import { getInstallReconcile } from '@/lib'
import type { TAPIError, TInstallReconcile } from '@/types'

export const INSTALL_RECONCILE_QUERY_KEY = 'install-reconcile'

export const useInstallReconcile = () => {
  const { org } = useOrg()
  const { install } = useInstall()
  const installId = install?.id

  return useQuery<TInstallReconcile, TAPIError>({
    queryKey: [INSTALL_RECONCILE_QUERY_KEY, org?.id, installId],
    queryFn: () =>
      getInstallReconcile({ orgId: org!.id, installId: installId! }),
    enabled: !!org?.id && !!installId && !!org?.features?.reconcile,
    refetchInterval: (query) =>
      query.state.data?.latest_run?.active ||
      query.state.data?.latest_run?.restart_stage ||
      query.state.data?.draining
        ? 5000
        : 20000,
  })
}
