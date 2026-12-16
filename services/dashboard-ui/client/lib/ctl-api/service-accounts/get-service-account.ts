import { api } from '@/lib/api'
import type { TServiceAccount } from '@/types'

export const getServiceAccount = ({
  accountId,
  orgId,
}: {
  accountId: string
  orgId: string
}) =>
  api<TServiceAccount>({
    path: `service-accounts/${accountId}`,
    orgId,
  })
