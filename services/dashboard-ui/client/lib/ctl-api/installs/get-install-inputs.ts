import { api } from '@/lib/api'
import type { TInstallInputs } from '@/types'
import { buildQueryParams } from '@/utils/build-query-params'

export const getInstallInputs = async ({
  installId,
  orgId,
  limit,
  offset,
}: {
  installId: string
  orgId: string
  limit?: number
  offset?: number
}) =>
  api<TInstallInputs[]>({
    orgId,
    path: `installs/${installId}/inputs${buildQueryParams({ limit, offset })}`,
    paginated: true,
  })
