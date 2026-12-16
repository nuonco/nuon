import { useQuery, type QueryClient } from '@tanstack/react-query'
import { useInstall } from '@/hooks/use-install'
import { useOrg } from '@/hooks/use-org'
import { getInstallReconcile, getReconcileCycle } from '@/lib'
import type { TAPIError, TInstallReconcile } from '@/types'
import { isStackSetupPending } from '@/utils/install-utils'

export const INSTALL_RECONCILE_QUERY_KEY = 'install-reconcile'

export function invalidateReconcile(
  client: QueryClient,
  orgId: string,
  installId: string
) {
  for (const key of [
    INSTALL_RECONCILE_QUERY_KEY,
    'reconcile-history',
    'reconcile-cycle',
    'install-workflows',
    'install-active-workflows',
  ]) {
    void client.invalidateQueries({ queryKey: [key, orgId, installId] })
  }
  void client.invalidateQueries({
    queryKey: ['install-deployments', { orgId, installId }],
  })
}

export const useReconcileCycle = (
  orgId: string,
  installId: string,
  cycleId: string,
  visible: boolean
) =>
  useQuery({
    queryKey: ['reconcile-cycle', orgId, installId, cycleId],
    queryFn: () => getReconcileCycle(orgId, installId, cycleId),
    enabled: visible,
    refetchInterval: (query) => (query.state.data?.active ? 15000 : false),
    retry: false,
  })

export const useInstallReconcile = ({ watchStack = false } = {}) => {
  const { org } = useOrg()
  const { install } = useInstall()
  const installId = install?.id

  return useQuery<TInstallReconcile, TAPIError>({
    queryKey: [INSTALL_RECONCILE_QUERY_KEY, org?.id, installId],
    queryFn: () =>
      getInstallReconcile({ orgId: org!.id, installId: installId! }),
    enabled: !!org?.id && !!installId && !!org?.features?.reconcile,
    refetchInterval: ({ state: { data } }) => {
      const stack = data?.stack
      if (watchStack && stack?.category === 'changes-not-applied') {
        const status = stack.stack?.desired_version_status
        if (
          isStackSetupPending(stack) ||
          status === 'generating' ||
          status === 'provisioning'
        ) {
          return 2000
        }
        if (status === 'awaiting-user-run') return 5000
      }
      return data?.latest_run?.active ||
        data?.latest_run?.restart_stage ||
        data?.draining
        ? 5000
        : 20000
    },
  })
}
