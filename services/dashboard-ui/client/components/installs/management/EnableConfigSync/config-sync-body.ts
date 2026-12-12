import {
  MANAGED_BY_CLI_INSTALL_CONFIG,
  MANAGED_BY_DASHBOARD,
  MANAGED_BY_GIT_INSTALL_CONFIG,
} from '@/utils/is-config-managed'

type TConfigSyncInstall = {
  app_branch_id?: string | null
  metadata?: Record<string, string> | null
}

// managed_by is widened to string so the builders can be compared against plain object literals.
// Callers narrow it to TUpdateInstallBody before sending.
export type TConfigSyncBody = {
  metadata: {
    managed_by: string
    previous_managed_by: string
  }
}

export function buildDisableConfigSyncBody(
  install?: TConfigSyncInstall | null
): TConfigSyncBody {
  return {
    metadata: {
      managed_by: MANAGED_BY_DASHBOARD,
      previous_managed_by: install?.metadata?.managed_by ?? '',
    },
  }
}

export function buildEnableConfigSyncBody(
  install?: TConfigSyncInstall | null
): TConfigSyncBody {
  const previous = install?.metadata?.previous_managed_by
  const managedBy = previous
    ? previous
    : install?.app_branch_id
      ? MANAGED_BY_GIT_INSTALL_CONFIG
      : MANAGED_BY_CLI_INSTALL_CONFIG

  return {
    metadata: {
      managed_by: managedBy,
      previous_managed_by: '',
    },
  }
}
