export const MANAGED_BY_DASHBOARD = 'nuon/dashboard' as const
export const MANAGED_BY_CLI_INSTALL_CONFIG = 'nuon/cli/install-config' as const
export const MANAGED_BY_GIT_INSTALL_CONFIG = 'nuon/git/install-config' as const

export type TManagedBy =
  | typeof MANAGED_BY_DASHBOARD
  | typeof MANAGED_BY_CLI_INSTALL_CONFIG
  | typeof MANAGED_BY_GIT_INSTALL_CONFIG

export function isConfigManaged(
  install?: { metadata?: Record<string, string> } | null
): boolean {
  const managedBy = install?.metadata?.managed_by
  return (
    managedBy === MANAGED_BY_GIT_INSTALL_CONFIG ||
    managedBy === MANAGED_BY_CLI_INSTALL_CONFIG
  )
}
