import { api } from '@/lib/api'
import type { TAppStackTemplate } from '@/types'

export const getAppStackTemplate = ({
  appId,
  configId,
  orgId,
}: {
  appId: string
  configId: string
  orgId: string
}) =>
  api<TAppStackTemplate>({
    path: `apps/${appId}/configs/${configId}/stack-template`,
    orgId,
  })
