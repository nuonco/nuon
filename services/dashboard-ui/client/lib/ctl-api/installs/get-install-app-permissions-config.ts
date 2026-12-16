import { api } from '@/lib/api'

export type TInstallPermissionsRolePolicy = {
  id?: string
  name?: string
  managed_policy_name?: string
  contents?: string
  gcp_predefined_role?: string
  gcp_permissions?: string[]
  azure_built_in_roles?: string[]
  azure_actions?: string[]
}

export type TNamedIAMPolicy = {
  id?: string
  name?: string
  policy_name?: string
  description?: string
  contents?: string
}

export type TInstallPermissionsRoleStatus = {
  id: string
  app_config_id?: string
  name: string
  display_name: string
  description: string
  type: string
  policies: TInstallPermissionsRolePolicy[]
  named_policy_names?: string[]
  permissions_boundary: string
  created_at: string
  enabled: boolean
  arn: string
}

export type TInstallAppPermissionsConfig = {
  provision_role: TInstallPermissionsRoleStatus | null
  deprovision_role: TInstallPermissionsRoleStatus | null
  maintenance_role: TInstallPermissionsRoleStatus | null
  break_glass_roles: TInstallPermissionsRoleStatus[]
  custom_roles: TInstallPermissionsRoleStatus[]
}

export const getInstallAppPermissionsConfig = ({
  installId,
  orgId,
}: {
  installId: string
  orgId: string
}) =>
  api<TInstallAppPermissionsConfig>({
    path: `installs/${installId}/app-permissions-config`,
    orgId,
  })
