import { api } from '@/lib/api'
import type { TAccountAccess } from '@/types'

export const getAccountAccess = ({
  accountId,
  orgId,
}: {
  accountId: string
  orgId: string
}) =>
  api<TAccountAccess>({
    withHeaders: true,
    orgId,
    path: `accounts/${accountId}/access`,
  })
