import { api } from '@/lib/api'
import type { TAWSMarketplaceListing } from '@/types'

export const getAppAWSMarketplaceListing = ({
  appId,
  orgId,
}: {
  appId: string
  orgId: string
}) =>
  api<TAWSMarketplaceListing>({
    path: `apps/${appId}/aws-marketplace/listing`,
    orgId,
  })
