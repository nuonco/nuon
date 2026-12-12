import { viewInstall } from '@/views/install/install-fixtures'
import type { TInstall } from '@/types'

// metadata is typed as Record<string, string> in ctl-api.types.ts, so the
// managed_by keys are not declared there. This widening type names the keys
// the mockup relies on: managed_by, previous_managed_by, and app_branch_id.
export type TManagedByInstall = Omit<TInstall, 'metadata'> & {
  app_branch_id?: string
  metadata: Record<string, string> & {
    managed_by: string
    previous_managed_by?: string
  }
}

const buildInstall = ({
  metadata,
  appBranchId,
}: {
  metadata: TManagedByInstall['metadata']
  appBranchId?: string
}) =>
  viewInstall({
    name: 'prod-acme',
    metadata,
    app_branch_id: appBranchId,
    app_branch: appBranchId ? { id: appBranchId, name: 'main' } : undefined,
  }) as unknown as TManagedByInstall

// 1. Git-managed on an App Branch.
export const gitManagedInstall = buildInstall({
  metadata: { managed_by: 'nuon/git/install-config' },
  appBranchId: 'abr_acme_main',
})

// 2. CLI-managed, no App Branch.
export const cliManagedInstall = buildInstall({
  metadata: { managed_by: 'nuon/cli/install-config' },
})

// 3. Dashboard-managed with a saved previous value.
export const dashboardPreviousInstall = buildInstall({
  metadata: {
    managed_by: 'nuon/dashboard',
    previous_managed_by: 'nuon/git/install-config',
  },
  appBranchId: 'abr_acme_main',
})

// 4. Dashboard-managed with nothing saved.
export const dashboardNoneInstall = buildInstall({
  metadata: { managed_by: 'nuon/dashboard' },
})
