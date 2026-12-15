import { api } from '@/lib/api'
import { buildQueryParams } from '@/utils/build-query-params'
import type { TAWSMarketplaceChangeSet, TPaginationParams } from '@/types'

export interface IGetAppAWSMarketplaceChangeSets extends TPaginationParams {
  appId: string
  orgId: string
}

export const getAppAWSMarketplaceChangeSets = ({
  appId,
  orgId,
  limit,
  offset,
}: IGetAppAWSMarketplaceChangeSets) =>
  api<TAWSMarketplaceChangeSet[]>({
    orgId,
    path: `apps/${appId}/aws-marketplace/change-sets${buildQueryParams({ limit, offset })}`,
    paginated: true,
  })
