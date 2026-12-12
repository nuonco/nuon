import { api } from '@/lib/api'
import type { TInstall } from '@/types'

export type TUpdateInstallBody = {
  name?: string
  install_config?: {
    approval_option: 'prompt' | 'approve-all'
  }
  metadata?: {
    managed_by:
      | 'nuon/dashboard'
      | 'nuon/cli/install-config'
      | 'nuon/git/install-config'
    // Sending an empty string deletes the key server-side.
    previous_managed_by?: string
  }
}

export async function updateInstall({
  body,
  installId,
  orgId,
}: {
  body: TUpdateInstallBody
  installId: string
  orgId: string
}) {
  return api<TInstall>({
    body,
    method: 'PATCH',
    orgId,
    path: `installs/${installId}`,
  })
}
