import { api } from '@/lib/api'
import type { TBuild, TPaginationParams } from '@/types'
import { buildQueryParams } from '@/utils/build-query-params'

export async function getInstallComponentBuilds({
  installId,
  componentId,
  orgId,
  limit,
  offset,
}: {
  installId: string
  componentId: string
  orgId: string
} & TPaginationParams) {
  return api<TBuild[]>({
    orgId,
    path: `installs/${installId}/components/${componentId}/builds${buildQueryParams({ limit, offset })}`,
    paginated: true,
  })
}
