import { api } from '@/lib/api'
import type { TAccountAccess, TSetAccountAccessRequest } from '@/types'

export const setAccountAccess = ({
  accountId,
  body,
  etag,
  orgId,
}: {
  accountId: string
  body: TSetAccountAccessRequest
  etag: string
  orgId: string
}) =>
  api<TAccountAccess>({
    withHeaders: true,
    body,
    headers: { 'If-Match': etag },
    method: 'PUT',
    orgId,
    path: `accounts/${accountId}/access`,
  })
