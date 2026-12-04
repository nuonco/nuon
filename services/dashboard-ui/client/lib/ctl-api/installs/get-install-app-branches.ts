import { api } from '@/lib/api'
import type { TAppBranch, TPaginationParams } from '@/types'
import { buildQueryParams } from '@/utils/build-query-params'

export const getInstallAppBranches = ({
  installId,
  orgId,
  limit,
  offset,
}: {
  installId: string
  orgId: string
} & TPaginationParams) =>
  api<TAppBranch[]>({
    orgId,
    path: `installs/${installId}/app-branches${buildQueryParams({ limit, offset })}`,
    paginated: true,
  })
