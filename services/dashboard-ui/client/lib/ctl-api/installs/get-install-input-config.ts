import { api } from '@/lib/api'
import type { TAppInputConfig } from '@/types'

export const getInstallInputConfig = ({
  installId,
  orgId,
}: {
  installId: string
  orgId: string
}) =>
  api<TAppInputConfig>({
    orgId,
    path: `installs/${installId}/input-config`,
  })
